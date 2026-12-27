package test

import (
	"strings"
	"testing"
)

// chooseAccess picks an item of a tab's "Agent access" menu, and returns what
// the menu showed: the checked item, and those that could be chosen.
func (b *browser) chooseAccess(tab, label string) string {
	b.Helper()
	return b.js(tabsModule+`
		const opened = (popup) => new Promise((resolve) => popup.addEventListener("popupshown", resolve, { once: true }));
		const tab = tabs.find(args[0]);
		const window = tab.documentGlobal;
		const popup = window.document.getElementById("tabContextMenu");
		const { x, y, width, height } = tab.getBoundingClientRect();
		const shown = opened(popup);
		window.synthesizeMouseEvent("contextmenu", x + width / 2, y + height / 2, { button: 2, clickCount: 1 });
		await shown;
		const menu = popup.querySelector("#agent-access-menu");
		const submenuShown = opened(menu.menupopup);
		menu.openMenu(true);
		await submenuShown;
		const items = [...menu.menupopup.children];
		const labels = (list) => list.map((item) => item.label).join(", ");
		const found = labels(items.filter((item) => item.hasAttribute("checked"))) + " of " + labels(items.filter((item) => !item.disabled));
		const hidden = new Promise((resolve) => popup.addEventListener("popuphidden", ({ target }) => target === popup && resolve()));
		const item = items.find((item) => item.label === args[1]);
		if (item) menu.menupopup.activateItem(item);
		else popup.hidePopup();
		await hidden;
		return found;
	`, tab, label)
}

// menuShows compares what a tab's menu shows.
func (b *browser) menuShows(tab, want string) {
	b.Helper()
	if got := b.chooseAccess(tab, ""); got != want {
		b.Errorf("the menu shows %q, want %q", got, want)
	}
}

// mark is how the tab bar shows a tab: agent, shared or nothing.
func (b *browser) mark(tab string) string {
	b.Helper()
	return b.js(tabsModule+`return tabs.find(args[0]).getAttribute("agent-access") ?? ""`, tab)
}

func (b *browser) lists(tab string) bool {
	b.Helper()
	return strings.Contains(b.succeeds(b.call("list_tabs", nil)), `"`+tab+`"`)
}

const everyLevel = "Off, Read only, Full"

func TestTabAccess(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := &page{browser: b, tab: b.humanOpens(s.url("one.test", "/controls"))}
	other := b.humanOpens(s.url("one.test", "/plain"))

	b.menuShows(p.tab, "Off of "+everyLevel)
	b.chooseAccess(p.tab, "Read only")
	if !b.lists(p.tab) || b.lists(other) || b.mark(p.tab) != "shared" || b.mark(other) != "" {
		t.Error("the choice isn't for exactly one tab")
	}
	p.look()
	press := args{"element": p.ref(`button "Press"`)}
	b.fails(p.try("click", press), "only read")

	b.menuShows(p.tab, "Read only of "+everyLevel)
	b.chooseAccess(p.tab, "Full")
	p.does("click", press)

	call := b.later("navigate", args{"tab": p.tab, "address": s.url("one.test", "/slow")})
	b.eventually("the call to start", func() bool { return s.saw("one.test/slow") })
	b.chooseAccess(p.tab, "Off")
	b.stopped(call, "no access")
	if b.lists(p.tab) || b.mark(p.tab) != "" {
		t.Error("the tab is still shared")
	}
}

func TestAccessToSeveralTabs(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	first := b.humanOpens(s.url("one.test", "/plain"))
	second := b.humanOpens(s.url("one.test", "/other"))
	b.chooseAccess(first, "Full")
	b.js(tabsModule+`gBrowser.selectedTabs = args.map((id) => tabs.find(id))`, first, second)
	b.menuShows(first, " of "+everyLevel)
	b.chooseAccess(second, "Read only")
	b.menuShows(first, "Read only of "+everyLevel)
	if !b.lists(first) || !b.lists(second) {
		t.Error("the choice isn't for both tabs")
	}
}

func TestSiteRulesLimitSharedTabs(t *testing.T) {
	s := startSites(t)
	b := start(t, "[two.test]\naccess = never\n[sub.two.test]\naccess = allow\nhuman_tabs = read-only")
	tab := b.humanOpens(s.url("one.test", "/plain"))
	b.chooseAccess(tab, "Full")
	reading := b.later("read_text", args{"tab": tab})
	b.answer("Allow once")
	b.succeeds(<-reading)
	goes := func(address string) {
		b.userGoes(tab, address)
		b.eventually(address, func() bool { return b.addressOf(tab) == address })
	}

	goes(s.url("two.test", "/plain"))
	b.menuShows(tab, "Off of Off")
	if b.lists(tab) || b.mark(tab) != "" {
		t.Error("the tab is shared on a site that is never allowed")
	}
	b.fails(b.call("read_text", args{"tab": tab}), "There is no tab")

	goes(s.url("sub.two.test", "/plain"))
	b.menuShows(tab, "Read only of Off, Read only")
	b.succeeds(b.call("read_text", args{"tab": tab}))
	b.fails(b.call("navigate", args{"tab": tab, "action": "reload"}), "only read")
}

func TestTakingOverTheAgentsTab(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\n[two.test]\naccess = never")
	tab := b.open(s.url("one.test", "/plain"))
	b.menuShows(tab, "Full of "+everyLevel)
	b.chooseAccess(tab, "Read only")
	if b.mark(tab) != "shared" {
		t.Errorf("the tab is marked %q", b.mark(tab))
	}
	b.succeeds(b.call("read_text", args{"tab": tab}))
	b.fails(b.call("close_tab", args{"tab": tab}), "close your own tabs")
	b.userGoes(tab, s.url("two.test", "/plain"))
	b.eventually("the user's page", func() bool { return b.addressOf(tab) == s.url("two.test", "/plain") })
}

func TestSharingEndsWithTheTab(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	tab := b.humanOpens(s.url("one.test", "/plain"))
	b.chooseAccess(tab, "Full")

	b.js(tabsModule+`gBrowser.replaceTabWithWindow(tabs.find(args[0]))`, tab)
	b.eventually("the mark in the new window", func() bool {
		return b.js(tabsModule+`const tab = tabs.find(args[0]); return tab && tab.documentGlobal !== window`, tab) == "true" &&
			b.mark(tab) == "shared"
	})
	b.succeeds(b.call("read_text", args{"tab": tab}))

	b.js(tabsModule+`
		const tab = tabs.find(args[0]);
		const { documentGlobal: from } = tab;
		from.gBrowser.addTrustedTab("about:blank");
		from.gBrowser.removeTab(tab);
		while (!from.SessionStore.getClosedTabCountForWindow(from)) await new Promise((resolve) => setTimeout(resolve, 100));
		from.SessionStore.undoCloseTab(from, 0);
	`, tab)
	b.eventually("the restored tab", func() bool {
		return b.js(tabsModule+`return tabs.all().some((tab) => tab.linkedBrowser.currentURI.spec === args[0])`, s.url("one.test", "/plain")) == "true"
	})
	if list := b.succeeds(b.call("list_tabs", nil)); list != "[]" {
		t.Errorf("the restored tab is still shared: %s", list)
	}
}

func TestSharedTabsAreMarkedWithTheirDefault(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\nhuman_tabs = read-only\n[two.test]\naccess = never")
	tab := b.humanOpens(s.url("one.test", "/plain"))
	never := b.humanOpens(s.url("two.test", "/plain"))
	if b.mark(tab) != "shared" || b.mark(never) != "" {
		t.Errorf("the marks are %q and %q", b.mark(tab), b.mark(never))
	}
	b.chooseAccess(tab, "Off")
	if b.lists(tab) || b.mark(tab) != "" {
		t.Error("the tab is still shared")
	}
	b.configure(allowAll + "\n[two.test]\naccess = allow\nhuman_tabs = full")
	b.eventually("the other mark", func() bool { return b.mark(never) == "shared" })
}
