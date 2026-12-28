package test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const panel = `document.getElementById("agent-access-panel")`

// running starts a call that lasts until something stops it.
func (b *browser) running(s *sites) <-chan result {
	b.Helper()
	before := s.count("one.test/slow")
	call := b.later("open_tab", args{"address": s.url("one.test", "/slow")})
	b.eventually("the call to start", func() bool { return s.count("one.test/slow") > before })
	return call
}

// stopped fails the test unless the call ends within three seconds, for this
// reason. Firefox counts them, so a machine that holds it up has more time.
func (b *browser) stopped(call <-chan result, reason string) {
	b.Helper()
	for range 30 {
		select {
		case r := <-call:
			b.fails(r, reason)
			return
		default:
			b.js(`await new Promise((resolve) => setTimeout(resolve, 100))`)
		}
	}
	began := time.Now()
	select {
	case r := <-call:
		b.Fatalf("the call ended %v too late: %s", time.Since(began), r.text)
	case <-time.After(40 * time.Second):
		b.Fatal("the call didn't end")
	}
}

func (b *browser) clickButton() {
	b.Helper()
	b.js(`document.getElementById("agent-access-button").firstChild.click()`)
}

func (b *browser) openPanel() {
	b.Helper()
	b.js(`document.getElementById("agent-access-button").lastChild.click()`)
	b.eventually("the panel", func() bool { return b.js(`return `+panel+`?.closest("panel")?.state === "open"`) == "true" })
}

func (b *browser) clickToggle() {
	b.Helper()
	b.js(panel + `.querySelector("moz-toggle").click()`)
}

// The panel's menus, in order.
const siteMenu, thisTabMenu, allTabsMenu = 0, 1, 2

func (b *browser) choose(menu int, value string) {
	b.Helper()
	b.js(`
		const menu = `+panel+`.querySelectorAll("menulist")[args[0]];
		menu.value = args[1];
		menu.dispatchEvent(new CustomEvent("command", { bubbles: true }));
	`, menu, value)
}

// alert is the problem that the panel shows.
func (b *browser) alert() string {
	b.Helper()
	return b.js(`return ` + panel + `.querySelector("[role=alert]").textContent`)
}

// panelSays waits until the panel shows this problem.
func (b *browser) panelSays(problem string) {
	b.Helper()
	b.eventually("the panel to say: "+problem, func() bool { return strings.Contains(b.alert(), problem) })
}

func (b *browser) savesOff() {
	b.Helper()
	b.eventually("the file to say off", func() bool { return strings.Contains(b.read(b.dir.Config()), "enabled = off") })
}

func (b *browser) comesBack() {
	b.Helper()
	b.eventually("access to come back", func() bool { return !b.call("list_tabs", nil).isError })
}

func TestOffButton(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	call := b.running(s)
	b.clickButton()
	b.stopped(call, "turned agent access off")
	b.fails(b.call("list_tabs", nil), "turned agent access off")
	b.savesOff()

	b.stopFirefox()
	b.startFirefox()
	b.waitUntilConnected()
	b.fails(b.call("list_tabs", nil), "turned agent access off")

	// While it is off, the same button opens the panel instead.
	b.clickButton()
	b.eventually("the panel", func() bool { return b.js(`return `+panel+`?.closest("panel")?.state === "open"`) == "true" })
	b.clickToggle()
	b.comesBack()
}

func TestOffWorksWhenTheConfigCannotBeWritten(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	call := b.running(s)
	check(t, os.Mkdir(b.dir.Config()+".new", 0o700)) // in the way of the new file
	b.clickButton()
	b.stopped(call, "turned agent access off")
	for range 2 {
		b.fails(b.call("list_tabs", nil), "turned agent access off")
		b.openPanel()
		b.panelSays("It stays off until you turn it on")
		b.stopFirefox()
		b.startFirefox()
		b.waitUntilConnected()
	}
	b.openPanel()
	b.clickToggle()
	b.comesBack()
}

func (b *browser) preferences() string { return filepath.Join(b.profile, "prefs.js") }

func TestSwitchLastsWhenFirefoxIsKilled(t *testing.T) {
	b := start(t, allowAll)
	restart := func() {
		b.stopFirefox()
		b.startFirefox()
		b.waitUntilConnected()
	}
	b.clickButton()
	b.savesOff()
	b.openPanel()
	b.clickToggle()
	b.comesBack()
	restart()
	b.succeeds(b.call("list_tabs", nil))

	check(t, os.Mkdir(b.dir.Config()+".new", 0o700)) // so that only the preference can say off
	for _, moment := range []string{"after the click", "after the promise", "after off, on and off"} {
		switch moment {
		case "after the click":
			b.clickButton()
		case "after the promise":
			b.clickButton()
			b.openPanel()
			b.panelSays("It stays off until you turn it on")
		default:
			b.openPanel()
			b.js(`for (let i = 0; i < 3; i++) ` + panel + `.querySelector("moz-toggle").click()`)
		}
		restart()
		if r := b.call("list_tabs", nil); !r.isError {
			t.Fatalf("access is on again when Firefox is killed %s", moment)
		}
		b.openPanel()
		b.clickToggle()
		restart()
		b.succeeds(b.call("list_tabs", nil))
	}
}

func TestOffWorksWhenThePreferenceCannotBeSaved(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	preferences := b.preferences()
	b.eventually("the folder in the way", func() bool {
		os.Remove(preferences) // Firefox may write it again at any time.
		return os.MkdirAll(filepath.Join(preferences, "in the way"), 0o700) == nil
	})
	blocker := b.dir.Config() + ".new"
	check(t, os.Mkdir(blocker, 0o700))
	call := b.running(s)
	b.clickButton()
	b.stopped(call, "turned agent access off")
	b.openPanel()
	b.panelSays("may be on again")
	b.clickToggle()
	b.panelSays("The change was not saved")
	b.comesBack()
	if b.js(`return document.getElementById("agent-access-button").hasAttribute("on")`) != "true" {
		t.Error("the button still shows that access is off")
	}

	// The open panel says it too.
	call = b.running(s)
	b.clickToggle()
	b.stopped(call, "turned agent access off")
	b.panelSays("may be on again")
	b.choose(allTabsMenu, "full")
	b.panelSays("may be on again after a restart. The change was not saved")
	b.configure(allowAll + "\nhuman_tabs = none")
	b.panelSays("may be on again after a restart. " + b.dir.Config() + " line")
	b.configure(allowAll)
	b.eventually("the mistake to go", func() bool { return !strings.Contains(b.alert(), "human_tabs") })
	check(t, os.Remove(blocker))
	b.clickToggle()
	b.comesBack()

	// The file alone is enough.
	call = b.running(s)
	b.clickToggle()
	b.stopped(call, "turned agent access off")
	b.savesOff()
	b.stopFirefox()
	b.startFirefox()
	b.waitUntilConnected()
	b.fails(b.call("list_tabs", nil), "turned agent access off")
}

func TestPanel(t *testing.T) {
	s := startSites(t)
	b := start(t, "")
	tab := b.humanOpens(s.url("one.test", "/plain"))
	b.openPanel()
	text := b.js(`return ` + panel + `.textContent + [...` + panel + `.querySelectorAll("label")].map((label) => label.value)`)
	if !strings.Contains(text, fmt.Sprintf("http://127.0.0.1:%d/mcp", b.port)) || !strings.Contains(text, "one.test") {
		t.Errorf("the panel doesn't show the address or the site: %s", text)
	}
	b.choose(allTabsMenu, "read-only")
	b.eventually("the tab to be listed", func() bool { return strings.Contains(b.call("list_tabs", nil).text, tab) })
	b.choose(siteMenu, "allow")
	b.eventually("the site to be allowed", func() bool { return strings.Contains(b.call("list_tabs", nil).text, "Plain") })
	b.choose(allTabsMenu, "off")
	b.eventually("the tab to disappear", func() bool { return b.call("list_tabs", nil).text == "[]" })
	b.choose(thisTabMenu, "read-only")
	if list := b.succeeds(b.call("list_tabs", nil)); !strings.Contains(list, tab) {
		t.Errorf("the shared tab isn't listed: %s", list)
	}
	if level := b.js(`return ` + panel + `.querySelectorAll("menulist")[1].value`); level != "read-only" {
		t.Errorf("the panel shows %q for this tab", level)
	}
}

func TestSettingsPage(t *testing.T) {
	s := startSites(t)
	b := start(t, "# a comment\n"+allowAll)
	b.openPanel()
	b.js(panel + `.querySelector("toolbarbutton").click()`)
	page := `gBrowser.selectedBrowser.contentDocument`
	b.eventually("the settings page", func() bool {
		return b.js(`return `+page+`?.getElementById("listening")?.textContent.includes("/mcp") ?? false`) == "true"
	})
	set := func(selector, value string) {
		b.Helper()
		b.js(`
			const control = `+page+`.querySelector(args[0]);
			if (control.localName === "moz-toggle") {
				if (control.pressed !== (args[1] === "on")) control.click();
				return;
			}
			control.value = args[1];
			control.dispatchEvent(new Event("change"));
		`, selector, value)
	}

	set("[data-setting=human_tabs]", "full")
	b.eventually("the change", func() bool { return strings.Contains(b.read(b.dir.Config()), "human_tabs = full") })
	if !strings.Contains(b.read(b.dir.Config()), "# a comment") {
		t.Error("the comment is gone")
	}

	set("[data-setting=port]", "99999")
	b.eventually("a complaint", func() bool {
		return strings.Contains(b.js(`return `+page+`.getElementById("error").textContent`), "65535")
	})
	if strings.Contains(b.read(b.dir.Config()), "99999") {
		t.Error("a mistake was saved")
	}

	call := b.running(s)
	b.js(`
		const form = ` + page + `.getElementById("add-site");
		form.elements.host.value = "One.test";
		form.requestSubmit();
	`)
	b.eventually("the rule", func() bool { return b.js(`return `+page+`.querySelectorAll("#sites fieldset").length`) == "1" })
	set("#sites [data-setting=access]", "never")
	b.stopped(call, "never allow one.test")
	folder := t.TempDir()
	set("#sites [data-setting=upload_folder]", folder)
	set("#sites [data-setting=run_scripts]", "on")
	b.eventually("the rest of the rule", func() bool {
		return strings.Contains(b.read(b.dir.Config()), "[one.test]\naccess = never\nupload_folder = "+folder+"\nrun_scripts = on")
	})
	b.js(page + `.location.reload()`)
	b.eventually("the rule to show its other settings", func() bool {
		return b.js(`return `+page+`.querySelector("#sites details")?.open`) == "true"
	})
	b.js(page + `.querySelector("#sites button").click()`)
	b.eventually("the rule to go", func() bool { return !strings.Contains(b.read(b.dir.Config()), "one.test") })

	blocker := b.dir.Config() + ".new"
	check(t, os.Mkdir(blocker, 0o700))
	shows := func(state string, problems ...string) {
		b.Helper()
		b.eventually("the page to show "+state, func() bool {
			shown := b.js(`
				const page = ` + page + `;
				return (page.querySelector("[data-setting=enabled]").pressed ? "on " : "off ") + page.getElementById("error").textContent;
			`)
			for _, problem := range problems {
				if !strings.Contains(shown, problem) {
					return false
				}
			}
			return strings.HasPrefix(shown, state+" ")
		})
	}
	set("[data-setting=enabled]", "off")
	shows("off", "Access is off")
	set("[data-setting=enabled]", "on")
	shows("on", "The change was not saved")
	b.clickButton()
	shows("off", "Access is off", "The change was not saved")
	check(t, os.Remove(blocker))
	set("[data-setting=enabled]", "on")
	b.comesBack()

	b.js(page + `.getElementById("new-token").click()`)
	b.eventually("the old token to stop working", func() bool { return strings.Contains(b.call("list_tabs", nil).text, "token") })
	if created := b.read(b.dir.Token()); len(strings.TrimSpace(created)) != 64 {
		t.Errorf("the new token is %q", created)
	}
}

// Each change is made in the config file while a call is running.
func TestLiveChanges(t *testing.T) {
	for name, change := range map[string]struct{ settings, reason string }{
		"off":        {allowAll + "\nenabled = off", "turned agent access off"},
		"site rule":  {allowAll + "\n[one.test]\naccess = never", "never allow one.test"},
		"site asks":  {"", "withdrew permission"},
		"mistake":    {allowAll + "\nhuman_tabs = none", "human_tabs must be one of"},
		"origins":    {allowAll + "\nallowed_origins = https://example.com", "settings changed"},
		"token off":  {allowAll + "\ntoken_required = off", "settings changed"},
		"new port":   {allowAll, "settings changed"},
		"taken port": {allowAll, "settings changed"},
	} {
		t.Run(name, func(t *testing.T) {
			s := startSites(t)
			b := start(t, allowAll)
			call := b.running(s)
			old := b.port
			switch name {
			case "new port":
				b.port = freePort(t)
			case "taken port":
				fmt.Sscan(s.port, &b.port)
			}
			b.configure(change.settings)
			b.stopped(call, change.reason)

			switch name {
			case "new port":
				b.eventually("the new port to work", func() bool { return !b.call("list_tabs", nil).isError })
			case "taken port":
				b.port = old
				b.eventually("the old port to work again", func() bool { return !b.call("list_tabs", nil).isError })
				b.openPanel()
				b.panelSays(s.port)
			}
			b.configure(allowAll)
			b.eventually("everything to work again", func() bool { return !b.call("list_tabs", nil).isError })
		})
	}
}

func TestLiveChangeToTheUsersTabs(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\nhuman_tabs = full")
	tab := b.humanOpens(s.url("one.test", "/plain"))
	call := b.later("navigate", args{"tab": tab, "address": s.url("one.test", "/slow")})
	b.eventually("the call to start", func() bool { return s.saw("one.test/slow") })
	b.configure(allowAll + "\nhuman_tabs = read-only")
	b.stopped(call, "only read")
	b.fails(b.call("navigate", args{"tab": tab, "action": "reload"}), "only read")
}

func TestChangeWhileAsking(t *testing.T) {
	s := startSites(t)
	b := start(t, "")
	call := b.later("open_tab", args{"address": s.url("one.test", "/plain")})
	b.question()
	b.configure("[one.test]\naccess = allow")
	b.succeeds(<-call)
	if open := b.js(`return Boolean(gNotificationBox.currentNotification)`); open != "false" {
		t.Error("the question is still there")
	}
}

func TestLog(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	b.open(s.url("one.test", "/plain?secret"))
	log := ""
	b.eventually("a log entry", func() bool {
		text, _ := os.ReadFile(b.dir.Log())
		log = string(text)
		return strings.Contains(log, `"tool":"open_tab","site":"one.test"`)
	})
	if strings.Contains(log, "secret") {
		t.Errorf("the log says too much:\n%s", log)
	}
	checkPrivate(t, b.dir.Log())
}
