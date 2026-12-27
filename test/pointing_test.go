package test

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

const (
	pointItem = "Point agent at this"
	shareItem = "Share this tab (read-only) and point"
)

// pointMenu opens the real menu on an element of the page, or of its first
// frame. It returns the label of the item for the agent, or nothing if it isn't
// there, and chooses the item if mustChoose is set.
func (p *page) pointMenu(frame bool, id string, mustChoose bool) string {
	p.Helper()
	p.show(p.tab)
	p.userRightClicks(frame, id)
	return p.js(tabsModule+`
		const popup = tabs.find(args[0]).ownerDocument.getElementById("contentAreaContextMenu");
		while (popup.state !== "open") await new Promise((resolve) => setTimeout(resolve, 50));
		const item = popup.querySelector("#agent-point");
		const label = item && !item.hidden ? item.label : "";
		const hidden = new Promise((resolve) => popup.addEventListener("popuphidden", resolve, { once: true }));
		if (label && args[1]) popup.activateItem(item);
		else popup.hidePopup();
		await hidden;
		return label;
	`, p.tab, mustChoose)
}

func (p *page) pointsAt(frame bool, id string) {
	p.Helper()
	if label := p.pointMenu(frame, id, true); label != pointItem {
		p.Fatalf("the menu has %q", label)
	}
}

type point struct {
	Element, Tab, Address, Description string
	SecondsAgo                         *int `json:"seconds_ago"`
}

func (b *browser) pointed(more args) (found point) {
	b.Helper()
	b.eventually("the point", func() bool {
		text := b.succeeds(b.call("pointed_element", more))
		if !strings.HasPrefix(text, "{") {
			return false
		}
		b.decode(text, &found)
		return true
	})
	return found
}

func TestPointing(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	b.succeeds(b.call("pointed_element", nil))
	p := b.page(s.url("one.test", "/controls"))
	field := p.ref(`textbox "Field"`)

	p.pointsAt(false, "plain")
	found := b.pointed(nil)
	if found.Tab != p.tab || found.Address != s.url("one.test", "/controls") || found.SecondsAgo == nil ||
		found.Description != `button "Press" focused` {
		t.Errorf("got %+v", found)
	}
	p.does("type_text", args{"element": field, "text": "new"})
	p.look()
	p.does("click", args{"element": found.Element})
	if log := p.inPage(false, "log.join()"); !strings.Contains(log, "click true plain") {
		t.Errorf("the page saw %s", log)
	}

	p.pointsAt(false, "password")
	if hidden := b.pointed(nil).Description; hidden != `textbox "Password" type=password value hidden focused` {
		t.Errorf("the description is %s", hidden)
	}
	b.userGoes(p.tab, s.url("one.test", "/plain"))
	b.eventually("the next page", func() bool { return b.addressOf(p.tab) == s.url("one.test", "/plain") })
	if text := b.succeeds(b.call("pointed_element", nil)); !strings.Contains(text, "hasn't pointed") {
		t.Errorf("after the page changed: %s", text)
	}
	b.fails(p.try("click", args{"element": found.Element}), "not in the latest snapshot")
}

func TestPointingWhileTheAgentWorks(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/controls"))
	const note = "The user pointed at something new"

	call := b.starts("wait_for", args{"tab": p.tab, "text": "never there", "seconds": 8})
	p.pointsAt(false, "plain")
	if text := b.succeeds(<-call); strings.Count(text, note) != 1 {
		t.Errorf("the running call returned %s", text)
	}
	if text := b.succeeds(b.call("list_tabs", nil)); strings.Contains(text, note) {
		t.Error("the note came twice")
	}
	b.pointed(args{"seconds": 60}) // It's new, so there is nothing to wait for.

	if text := b.succeeds(b.call("pointed_element", args{"seconds": 1})); !strings.Contains(text, "anything new in that time") {
		t.Errorf("got %s", text)
	}
	waiting := b.later("pointed_element", args{"seconds": 60})
	p.pointsAt(false, "field")
	if text := b.succeeds(<-waiting); !strings.Contains(text, `textbox \"Field\"`) || strings.Contains(text, note) {
		t.Errorf("got %s", text)
	}
}

func TestPointingAtSomethingThatGoes(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/controls"))
	for _, more := range []args{nil, {"seconds": 60}} {
		p.pointsAt(false, "field")
		p.inPage(false, `document.getElementById("field").replaceWith(document.getElementById("field").cloneNode())`)
		if text := b.succeeds(b.call("pointed_element", more)); !strings.HasPrefix(text, "What the user pointed at is no longer") ||
			strings.Contains(text, "something new") {
			t.Errorf("got %s", text)
		}
	}
	waiting := b.later("pointed_element", args{"seconds": 60})
	select {
	case r := <-waiting:
		t.Fatalf("it didn't wait: %s", r.text)
	case <-time.After(time.Second):
	}
	p.pointsAt(false, "field")
	if text := b.succeeds(<-waiting); !strings.Contains(text, `textbox \"Field\"`) {
		t.Errorf("got %s", text)
	}
}

func TestPointingSharesTheTab(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\n[two.test]\naccess = never\n[sub.two.test]\naccess = ask\nhuman_tabs = off")
	p := &page{browser: b, tab: b.humanOpens(s.url("one.test", "/controls"))}
	if label := p.pointMenu(false, "plain", false); label != shareItem || b.lists(p.tab) {
		t.Fatalf("the menu has %q", label)
	}
	p.pointMenu(false, "plain", true)
	found := b.pointed(nil)
	b.menuShows(p.tab, "Read only of "+everyLevel)
	b.fails(p.try("click", args{"element": found.Element}), "only read")
	b.succeeds(p.try("read_text", args{"element": found.Element}))
	p.pointsAt(false, "field")
	b.chooseAccess(p.tab, "Off")
	if text := b.succeeds(b.call("list_tabs", nil)); strings.Contains(text, "pointed") {
		t.Error("the note is about a tab that isn't shared any more")
	}
	b.fails(b.call("pointed_element", nil), "There is no tab")

	for _, address := range []string{s.url("two.test", "/controls"), s.url("sub.two.test", "/controls")} {
		b.userGoes(p.tab, address)
		b.eventually(address, func() bool { return b.addressOf(p.tab) == address })
		if label := p.pointMenu(false, "plain", false); label != "" {
			t.Errorf("%s has %q", address, label)
		}
	}
}

func TestPointingIntoFrames(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\n[sub.two.test]\naccess = never")
	p := b.page(s.url("one.test", "/frame?src="+s.url("two.test", "/controls")))
	p.pointsAt(true, "plain")
	found := b.pointed(nil)
	if found.Description != `button "Press" focused` || !strings.Contains(found.Address, "one.test") {
		t.Errorf("got %+v", found)
	}
	p.does("click", args{"element": found.Element})

	never := &page{browser: b, tab: b.humanOpens(s.url("one.test", "/frame?src="+s.url("sub.two.test", "/controls")))}
	if label := never.pointMenu(true, "plain", false); label != "" {
		t.Errorf("a frame of a site that is never allowed has %q", label)
	}
	b.configure(allowAll + "\nenabled = off")
	b.eventually("the item to go", func() bool { return p.pointMenu(true, "plain", false) == "" })
}

func TestPointingAsksForTheSite(t *testing.T) {
	s := startSites(t)
	b := start(t, "")
	p := &page{browser: b, tab: b.humanOpens(s.url("one.test", "/controls"))}
	p.pointMenu(false, "wrapped", true)
	b.eventually("the tab to be shared", func() bool { return b.mark(p.tab) == "shared" })
	call := b.later("pointed_element", nil)
	b.answer("Allow once")
	if text := b.succeeds(<-call); !regexp.MustCompile(`link \\"Some long wrapped link\\" to \\"/controls#wrapped\\"`).MatchString(text) {
		t.Errorf("got %s", text)
	}
}
