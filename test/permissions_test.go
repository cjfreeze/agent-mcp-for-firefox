package test

import (
	"fmt"
	"strings"
	"testing"
)

const allowAll = "access = allow"

type args = map[string]any

func (b *browser) open(address string) string {
	b.Helper()
	var page struct{ Tab string }
	b.decode(b.succeeds(b.call("open_tab", args{"address": address})), &page)
	return page.Tab
}

// humanOpens opens and selects a tab the way the user would, and returns its id.
func (b *browser) humanOpens(address string) string {
	b.Helper()
	return b.js(`
		const tab = gBrowser.addTrustedTab(args[0]);
		await new Promise((resolve) => gBrowser.addTabsProgressListener({
			onStateChange(browser, _progress, _request, flags) {
				if (browser === tab.linkedBrowser && browser.currentURI.spec === args[0] && flags & Ci.nsIWebProgressListener.STATE_STOP) {
					gBrowser.removeTabsProgressListener(this);
					resolve();
				}
			},
		}));
		gBrowser.selectedTab = tab;
		return ChromeUtils.importESModule("chrome://agent-mcp-for-firefox/content/tabs.sys.mjs").tabs.id(tab);
	`, address)
}

// question waits for a permission question and returns its text.
func (b *browser) question() string {
	b.Helper()
	text := ""
	b.eventually("a question", func() bool {
		text = b.js(`return gNotificationBox.currentNotification?.messageText.textContent ?? ""`)
		return text != ""
	})
	return text
}

func (b *browser) answer(label string) {
	b.Helper()
	b.question()
	b.js(`
		await new Promise((resolve) => setTimeout(resolve, 700)); // Firefox ignores faster clicks.
		const bar = gNotificationBox.currentNotification;
		[...bar.buttonContainer.children].find((button) => button.label === args[0]).click();
	`, label)
	b.eventually("the question to close", func() bool { return b.js(`return gNotificationBox.currentNotification === null`) == "true" })
}

// staysHidden checks that a tab looks to the agent like one that doesn't exist.
func (b *browser) staysHidden(what, tab string) {
	b.Helper()
	address := b.addressOf(tab)
	if b.lists(tab) {
		b.Errorf("%s is listed", what)
	}
	for tool, more := range map[string]args{
		"read_text": {}, "handle_dialog": {"action": "accept"}, "close_tab": {}, "navigate": {"action": "back"},
	} {
		more["tab"] = "t999"
		unknown := b.call(tool, more).text
		more["tab"] = tab
		if hidden := b.call(tool, more).text; strings.ReplaceAll(hidden, tab, "t999") != unknown {
			b.Errorf("%s for %s: %s", tool, what, hidden)
		}
	}
	b.fails(b.call("navigate", args{"tab": tab, "address": "http://one.test:1/"}), "There is no tab")
	if b.addressOf(tab) != address {
		b.Errorf("%s now shows %s", what, b.addressOf(tab))
	}
}

func TestHiddenTabs(t *testing.T) {
	s := startSites(t)
	for name, settings := range map[string]string{
		"default":  "",
		"full":     "access = allow\nhuman_tabs = full\n[one.test]\nhuman_tabs = off",
		"one site": "[one.test]\naccess = allow\nhuman_tabs = full",
	} {
		t.Run(name, func(t *testing.T) {
			b := start(t, settings+"\n[two.test]\naccess = never")
			if name != "one site" {
				b.staysHidden("the user's tab", b.humanOpens(s.url("one.test", "/plain")))
			}
			b.staysHidden("a forbidden site", b.humanOpens(s.url("two.test", "/plain")))
			b.staysHidden("Firefox's settings", b.humanOpens("about:preferences"))
			b.staysHidden("the settings page", b.humanOpens("chrome://agent-mcp-for-firefox/content/settings.html"))
			b.staysHidden("a private window", b.js(tabsModule+`
				window.openTrustedLinkIn(args[0], "window", { private: true });
				const find = () => tabs.all().find((tab) => tabs.isPrivate(tab) && tab.linkedBrowser.currentURI.spec === args[0]);
				while (!find()) await new Promise((resolve) => setTimeout(resolve, 100));
				return tabs.id(find());
			`, s.url("one.test", "/other")))
		})
	}
}

func TestHiddenTabsAreNotCounted(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\n[two.test]\naccess = never")
	for range 3 {
		b.js(`gBrowser.addTrustedTab(args[0])`, s.url("two.test", "/plain"))
	}
	b.succeeds(b.call("list_tabs", nil))
	if first, second := b.open(s.url("one.test", "/plain")), b.open(s.url("one.test", "/plain")); first != "t1" || second != "t2" {
		t.Errorf("the agent's tabs are %s and %s", first, second)
	}
}

func TestReadOnlyTabs(t *testing.T) {
	s := startSites(t)
	b := start(t, "human_tabs = read-only\n[one.test]\naccess = allow\n[two.test]\nhuman_tabs = off")
	tab := b.humanOpens(s.url("one.test", "/plain"))
	hidden := b.humanOpens(s.url("two.test", "/plain"))
	asked := b.humanOpens(s.url("sub.two.test", "/plain"))
	list := b.succeeds(b.call("list_tabs", nil))
	if !strings.Contains(list, `"title": "Plain"`) || strings.Contains(list, `"`+hidden+`"`) {
		t.Errorf("wrong tabs: %s", list)
	}
	if !strings.Contains(list, asked) || strings.Contains(list, "sub.two.test") {
		t.Errorf("a tab that needs permission must be listed without its address: %s", list)
	}
	b.fails(b.call("navigate", args{"tab": tab, "action": "reload"}), "only read")
}

func TestPrivateWindowsAreNeverAvailable(t *testing.T) {
	s := startSites(t)
	b := start(t, "full_access = on")
	b.js(`
		const opened = window.openTrustedLinkIn(args[0], "window", { private: true });
		while (Services.wm.getMostRecentWindow("navigator:browser") === window) await new Promise((resolve) => setTimeout(resolve, 100));
	`, s.url("one.test", "/plain"))
	b.eventually("the private page", func() bool { return s.saw("one.test/plain") })
	if list := b.succeeds(b.call("list_tabs", nil)); strings.Contains(list, "one.test") {
		t.Errorf("private tab listed: %s", list)
	}
	if menu := b.js(`
		const { document } = Services.wm.getMostRecentWindow("navigator:browser");
		return document.getElementById("context_closeTab") && !document.querySelector("#agent-access-menu, #agent-point");
	`); menu != "true" {
		t.Error("a private window has our menu items")
	}
	// It is the most recent window, but the agent's tab must open elsewhere.
	b.open(s.url("two.test", "/plain"))
	if count := b.js(`return gBrowser.tabs.length`); count != "2" {
		t.Errorf("the normal window has %s tabs, want 2", count)
	}
}

func TestQuestion(t *testing.T) {
	s := startSites(t)
	b := start(t, "")
	opening := b.later("open_tab", args{"address": s.url("one.test", "/plain")})
	if text := b.question(); !strings.Contains(text, "one.test") {
		t.Errorf("the question doesn't name the site: %s", text)
	}
	if s.saw("one.test/plain") {
		t.Error("the page was requested before the user answered")
	}
	b.answer("Allow once")
	var page struct{ Tab string }
	b.decode(b.succeeds(<-opening), &page)

	// It lasts until the page leaves the site.
	tab := args{"tab": page.Tab, "address": s.url("one.test", "/other")}
	b.succeeds(b.call("navigate", tab))
	b.js(`
		const { config } = ChromeUtils.importESModule("chrome://agent-mcp-for-firefox/content/config.sys.mjs");
		const files = Cu.getGlobalForObject(config).IOUtils;
		const { move } = files;
		files.move = async (...paths) => {
			await new Promise((resolve) => setTimeout(resolve, 2000)); // As on a slow disk.
			await move.apply(files, paths);
		};
	`)
	leaving := b.later("navigate", args{"tab": page.Tab, "address": s.url("two.test", "/plain")})
	b.answer("Always allow")
	b.succeeds(<-leaving)
	returning := b.later("navigate", tab)
	b.answer("Never")
	b.fails(<-returning, "never allow one.test")

	config := b.read(b.dir.Config())
	if !strings.Contains(config, "[two.test]\naccess = allow") || !strings.Contains(config, "[one.test]\naccess = never") {
		t.Errorf("the answers are not in the config:\n%s", config)
	}
}

func TestUnansweredQuestion(t *testing.T) {
	s := startSites(t)
	b := start(t, "")
	page := args{"address": s.url("one.test", "/plain")}

	closed := b.later("open_tab", page)
	b.question()
	b.js(`gNotificationBox.currentNotification.dismiss()`)
	b.fails(<-closed, "needs the user's permission")

	unanswered := b.later("open_tab", page)
	b.question()
	// Firefox counts the time, the last ten seconds one by one, so a machine
	// that holds it up changes nothing.
	b.js(`
		const bar = gNotificationBox.currentNotification;
		const isThere = [];
		const look = () => isThere.push(gNotificationBox.currentNotification === bar);
		setTimeout(async () => {
			look();
			for (let second = 0; second < 10; second++) {
				await new Promise((resolve) => setTimeout(resolve, 1000));
			}
			look();
			window.isThere = isThere;
		}, 55_000);
	`)
	isThere := "null"
	b.eventually("the question's time to pass", func() bool {
		isThere = b.js(`
			await new Promise((resolve) => setTimeout(resolve, 1000));
			return window.isThere ?? null;
		`)
		return isThere != "null"
	})
	if isThere != "[true,false]" {
		t.Errorf("whether the question was there after 55 and 65 seconds: %s", isThere)
	}
	b.stopped(unanswered, "needs the user's permission")
	if s.saw("one.test/plain") {
		t.Error("the page was requested without permission")
	}
}

func TestNeverSites(t *testing.T) {
	for name, settings := range map[string]string{
		"rule":        "access = allow\n[two.test]\naccess = never",
		"wildcard":    "access = allow\n[*.two.test]\naccess = never\n[sub.two.test]\naccess = allow",
		"full access": "full_access = on\n[*.two.test]\naccess = never\n[sub.two.test]\nfull_access = on",
	} {
		t.Run(name, func(t *testing.T) {
			s := startSites(t)
			b := start(t, settings)
			host := "two.test"
			if name != "rule" {
				host = "sub.two.test"
			}
			forbidden := s.url(host, "/plain")
			control := s.url("one.test", "/other")

			b.fails(b.call("open_tab", args{"address": forbidden}), "never allow "+host)
			b.fails(b.call("open_tab", args{"address": s.url("one.test", "/redirect?to=") + forbidden}), "never allow "+host)
			b.open(s.url("one.test", "/frame?src=") + s.url("one.test", "/redirect?to=") + forbidden)
			for _, object := range []string{`<object data="%s"></object>`, `<embed type="text/html" src="%s">`} {
				p := b.page(s.url("one.test", "/plain"))
				before := s.count("one.test/framed")
				p.inPage(false, "void (document.body.innerHTML = `"+fmt.Sprintf(object+object, forbidden, s.url("one.test", "/framed"))+"`)")
				b.eventually("the allowed object", func() bool { return s.count("one.test/framed") > before })
			}
			if s.saw(host + "/plain") {
				t.Error("the forbidden site saw a request")
			}

			b.open(s.url("one.test", "/redirect?to=") + control)
			b.open(s.url("one.test", "/frame?src=") + s.url("one.test", "/redirect?to=") + s.url("one.test", "/framed"))
			if !s.saw("one.test/other") || !s.saw("one.test/framed") {
				t.Error("the same redirects to an allowed site did not arrive")
			}
		})
	}
}

func TestOnlyWebPages(t *testing.T) {
	b := start(t, "full_access = on")
	for _, address := range []string{
		"about:config", "file:///etc/passwd", "data:text/html,x", "javascript:1", "view-source:http://one.test/",
		"chrome://agent-mcp-for-firefox/content/settings.html", "resource://gre/", "example.com",
	} {
		b.fails(b.call("open_tab", args{"address": address}), "must be complete and start with http")
	}
	for _, port := range []int{b.port, b.linkPort} {
		for _, host := range []string{"127.0.0.1", "localhost", "a.localhost", "[::1]", "127.1", "2130706433"} {
			b.fails(b.call("open_tab", args{"address": fmt.Sprintf("http://%s:%d/", host, port)}), "own address")
		}
	}
}

// A page the user has open must not be able to use the server.
func TestWebPagesCannotCallTheServer(t *testing.T) {
	for _, required := range []string{"on", "off"} {
		s := startSites(t)
		b := start(t, "token_required = "+required+"\n"+allowAll)
		b.humanOpens(s.url("one.test", "/attack?port=") + fmt.Sprint(b.port))
		b.eventually("every attempt to fail", func() bool { return b.js(`return gBrowser.selectedTab.label`) == "Nothing worked" })
		if s.saw("one.test/stolen") {
			t.Errorf("token %s: a web page made a call", required)
		}
	}
}
