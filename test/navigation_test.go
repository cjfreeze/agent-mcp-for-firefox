package test

import (
	"os"
	"strings"
	"testing"
	"time"
)

const tabsModule = `const { tabs } = ChromeUtils.importESModule("chrome://agent-mcp-for-firefox/content/tabs.sys.mjs");`

// userGoes loads an address in a tab the way the address bar does.
func (b *browser) userGoes(tab, address string) {
	b.Helper()
	b.js(tabsModule+`
		const { linkedBrowser } = tabs.find(args[0]);
		const triggeringPrincipal = Services.scriptSecurityManager.getSystemPrincipal();
		linkedBrowser.loadURI(Services.io.newURI(args[1]), { triggeringPrincipal });
	`, tab, address)
}

func (b *browser) addressOf(tab string) string {
	b.Helper()
	return b.js(tabsModule+`return tabs.find(args[0]).linkedBrowser.currentURI.spec`, tab)
}

func TestHistory(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	plain, other := s.url("one.test", "/plain"), s.url("two.test", "/other")
	tab := b.open(plain)
	b.succeeds(b.call("navigate", args{"tab": tab, "address": s.url("one.test", "/redirect?to="+other)}))
	for _, step := range []struct{ action, address string }{
		{"back", plain}, {"forward", other}, {"reload", other},
	} {
		if text := b.succeeds(b.call("navigate", args{"tab": tab, "action": step.action})); !strings.Contains(text, step.address) {
			t.Errorf("%s led to %s", step.action, text)
		}
	}
	b.fails(b.call("navigate", args{"tab": tab, "action": "forward"}), "no page to go forward to")
	b.succeeds(b.call("navigate", args{"tab": tab, "address": other + "#part"}))
	b.succeeds(b.call("navigate", args{"tab": tab, "action": "back"}))
}

func TestPageThatRedirectsItself(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	if text := b.succeeds(b.call("open_tab", args{"address": s.url("one.test", "/moved")})); !strings.Contains(text, "/other") {
		t.Errorf("ended at %s", text)
	}
}

// Firefox shows an empty document in the tab until the first page arrives.
func TestReadingDuringTheLoad(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	b.running(s)
	var tabs []struct{ ID string }
	b.decode(b.succeeds(b.call("list_tabs", nil)), &tabs)
	tab := tabs[0].ID
	// The first request leaves a moment before Firefox reports the load.
	b.eventually("Firefox to report the load", func() bool {
		return b.js(tabsModule+`return tabs.find(args[0]).linkedBrowser.browsingContext.webProgress.isLoadingDocument`, tab) == "true"
	})
	b.fails(b.call("read_text", args{"tab": tab}), "still loading")

	waiting := b.later("wait_for", args{"tab": tab, "text": "Hello"})
	time.Sleep(time.Second)
	b.userGoes(tab, s.url("one.test", "/plain"))
	if answer := b.succeeds(<-waiting); answer != `{"met":true}` {
		t.Errorf("the wait ended with %s", answer)
	}
}

func TestUserReplacesTheLoad(t *testing.T) {
	for _, name := range []string{"web page", "Firefox page"} {
		t.Run(name, func(t *testing.T) {
			s := startSites(t)
			address := "about:license"
			if name == "web page" {
				address = s.url("two.test", "/other")
			}
			b := start(t, allowAll+"\nhuman_tabs = full\n[two.test]\naccess = never")
			tab := b.humanOpens(s.url("one.test", "/plain"))
			call := b.later("navigate", args{"tab": tab, "address": s.url("one.test", "/slow")})
			b.eventually("the call to start", func() bool { return s.saw("one.test/slow") })
			b.userGoes(tab, address)
			b.stopped(call, "Another page was opened in this tab instead. Unconfirmed")
			b.eventually("the user's page", func() bool { return b.addressOf(tab) == address })
		})
	}
}

func TestUserReplacesTheLoadOfAClick(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/controls"))
	p.inPage(false, `void document.getElementById("link").setAttribute("href", "/slow")`)
	call := b.later("click", args{"tab": p.tab, "element": p.ref(`link "Go on"`)})
	b.eventually("the load to start", func() bool { return s.saw("one.test/slow") })
	b.userGoes(p.tab, s.url("one.test", "/other"))
	var o effect
	b.decode(b.succeeds(<-call), &o)
	if o.Clicked == "" || !strings.Contains(o.Note, "Another page load took the place") {
		t.Errorf("the replaced load was not reported: %+v", o)
	}
}

func TestReferencesEndWithThePage(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	// Firefox may drop a page that it keeps, such as when memory is short.
	for range 5 {
		if b.returnsToPage(s) {
			return
		}
		t.Log("Firefox loaded the page again")
	}
	t.Fatal("Firefox never showed the page that it kept")
}

// returnsToPage checks that references don't outlive a visit to another page.
// It reports whether Firefox kept the page and didn't load it again.
func (b *browser) returnsToPage(s *sites) bool {
	b.Helper()
	p := b.page(s.url("one.test", "/controls"))
	p.inPage(false, `addEventListener("pageshow", ({ persisted }) => { document.title = persisted; }), document.title = "waiting"`)
	p.click(`link "Some long wrapped link"`)
	b.succeeds(b.call("navigate", args{"tab": p.tab, "address": s.url("one.test", "/other")}))
	b.succeeds(b.call("navigate", args{"tab": p.tab, "action": "back"}))
	title := ""
	b.eventually("the page to be shown again", func() bool {
		title = p.inPage(false, "document.title")
		return title != `"waiting"`
	})
	b.fails(p.try("click", args{"element": p.ref(`button "Press"`)}), "not in the latest snapshot")
	b.fails(p.try("snapshot", args{"part": 1}), "no part 1")
	return title == `"true"`
}

func TestStoppedLoadsAreUnconfirmed(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\n[two.test]\naccess = never")
	call := b.running(s)
	b.clickButton()
	b.stopped(call, "Unconfirmed")

	b = start(t, "[two.test]\naccess = never")
	refused := b.call("open_tab", args{"address": s.url("two.test", "/plain")})
	call = b.later("open_tab", args{"address": s.url("one.test", "/plain")})
	b.question()
	b.clickButton()
	for _, r := range []result{refused, <-call} {
		if !r.isError || strings.Contains(r.text, "Unconfirmed") {
			t.Errorf("nothing was sent, but the answer is %q", r.text)
		}
	}
}

func TestCloseTabIsLogged(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	b.succeeds(b.call("close_tab", args{"tab": b.open(s.url("one.test", "/plain"))}))
	b.eventually("the log entry", func() bool {
		log, _ := os.ReadFile(b.dir.Log())
		return strings.Contains(string(log), `"tool":"close_tab","site":"one.test"`)
	})
}

func TestMovedTabKeepsItsMark(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	tab := b.open(s.url("one.test", "/plain"))
	b.js(tabsModule+`gBrowser.replaceTabWithWindow(tabs.find(args[0]))`, tab)
	b.eventually("the mark in the new window", func() bool {
		return b.js(tabsModule+`
			const tab = tabs.find(args[0]);
			return tab && tab.documentGlobal !== window && tab.getAttribute("agent-access");
		`, tab) == "agent"
	})
	b.succeeds(b.call("navigate", args{"tab": tab, "action": "reload"}))
}
