package test

import (
	"bytes"
	"image/png"
	"math"
	"strings"
	"testing"
)

// show brings a tab to the front, as the user does.
func (b *browser) show(tab string) {
	b.Helper()
	b.js(tabsModule+`const tab = tabs.find(args[0]); tab.documentGlobal.gBrowser.selectedTab = tab`, tab)
}

func (b *browser) isWorking(tab string) bool {
	b.Helper()
	return b.js(tabsModule+`return tabs.find(args[0]).hasAttribute("agent-working")`, tab) == "true"
}

// starts makes a call in the background, and waits until it works in the tab.
func (b *browser) starts(tool string, with args) <-chan result {
	b.Helper()
	tab := with["tab"].(string)
	b.eventually("earlier marks to go", func() bool { return !b.isWorking(tab) })
	call := b.later(tool, with)
	b.eventually(tool+" to start", func() bool { return b.isWorking(tab) })
	return call
}

// mark is the place of the outline in the page's part of the window, or nil.
func (p *page) mark() []float64 {
	p.Helper()
	var place []float64
	p.decode(p.js(tabsModule+`
		const browser = tabs.find(args[0]).linkedBrowser;
		const box = browser.parentNode.querySelector(".agent-outline > div")?.getBoundingClientRect();
		const page = browser.getBoundingClientRect();
		return box ? [box.x - page.x, box.y - page.y, box.width, box.height] : null;
	`, p.tab), &place)
	return place
}

// isOutlined waits until the outline is around an element of the page, or of its first frame.
func (p *page) isOutlined(frame bool, id string) {
	p.Helper()
	p.eventually("the outline around "+id, func() bool {
		var want []float64
		p.decode(p.inPage(frame, `(() => {
			const { x, y, width, height } = document.getElementById("`+id+`").getBoundingClientRect();
			return [x, y, width, height];
		})()`), &want)
		if frame {
			var corner []float64
			p.decode(p.inPage(false, `(() => {
				const { x, y } = document.querySelector("iframe").getBoundingClientRect();
				return [x + 2, y + 2]; // the border
			})()`), &corner)
			want[0], want[1] = want[0]+corner[0], want[1]+corner[1]
		}
		got := p.mark()
		for i := range got {
			if math.Abs(got[i]-want[i]) > 1 {
				return false
			}
		}
		return got != nil
	})
}

// watch makes the page look for every trace that something drawn on it could leave.
const watch = `(() => {
	window.seen = [];
	const note = (what) => () => seen.push(what);
	for (const name in window) {
		if (name.startsWith("on")) addEventListener(name.slice(2), note(name), true);
	}
	new MutationObserver(note("mutation")).observe(document, { subtree: true, childList: true, attributes: true });
	const resize = new ResizeObserver(note("resize"));
	for (const element of document.querySelectorAll("*")) resize.observe(element);
})()`

const traces = `(() => {
	const field = document.getElementById("field").getBoundingClientRect();
	const top = document.elementsFromPoint(field.x + 1, field.y + 1).map((element) => element.localName);
	const places = [...document.querySelectorAll("*")].map((element) => Object.values(element.getBoundingClientRect().toJSON()));
	const { length } = document.getAnimations();
	return [seen, top, places, length, document.documentElement.outerHTML, document.styleSheets.length];
})()`

func TestActivity(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/controls"))
	field := p.ref(`textbox "Field"`)
	waiting := args{"tab": p.tab, "element": field, "gone": true, "seconds": 5}

	ends := func(call <-chan result) {
		t.Helper()
		if answer := b.succeeds(<-call); !strings.HasPrefix(answer, `{"met":false`) {
			t.Errorf("the wait ended with %s", answer)
		}
	}
	screenshot := func() []byte {
		t.Helper()
		r := b.call("screenshot", args{"tab": p.tab})
		b.succeeds(r)
		_, err := png.DecodeConfig(bytes.NewReader(r.image))
		check(t, err)
		return r.image
	}

	call := b.starts("wait_for", waiting) // in a background tab
	b.show(p.tab)
	ends(call)
	b.eventually("the mark to go", func() bool { return !b.isWorking(p.tab) && p.mark() == nil })

	p.inPage(false, watch)
	p.inPage(false, `new Promise((resolve) => setTimeout(resolve, 500))`)
	before := p.inPage(false, traces)
	plain := screenshot()
	call = b.later("wait_for", waiting)
	p.isOutlined(false, "field")
	if after := p.inPage(false, traces); after != before {
		t.Errorf("the page can tell:\n%s\n%s", before, after)
	}
	if !bytes.Equal(screenshot(), plain) {
		t.Error("the outline is in the screenshot")
	}
	if under := b.js(tabsModule+`
		const browser = tabs.find(args[0]).linkedBrowser;
		const { x, y } = browser.parentNode.querySelector(".agent-outline > div").getBoundingClientRect();
		return document.elementFromPoint(x + 1, y + 1) === browser;
	`, p.tab); under != "true" {
		t.Error("the outline takes the user's clicks")
	}
	p.inPage(false, `scrollTo(0, 40)`)
	p.isOutlined(false, "field")

	b.configure(allowAll + "\nshow_activity = off")
	b.eventually("the setting to work", func() bool { return !b.isWorking(p.tab) && p.mark() == nil })
	ends(call)
	p.does("click", args{"element": field})
	if b.isWorking(p.tab) || p.mark() != nil {
		t.Error("the activity is shown although the setting is off")
	}
}

func TestOutlineOfActions(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/frame?src="+s.url("two.test", "/controls")))
	b.show(p.tab)
	flashes := func() bool {
		return b.js(tabsModule+`
			return !!tabs.find(args[0]).linkedBrowser.parentNode.querySelector(".agent-outline > [used]");
		`, p.tab) == "true"
	}
	p.succeeds(p.try("read_text", args{"element": p.ref(`button "Press"`)}))
	p.isOutlined(true, "plain")
	if flashes() {
		t.Error("reading flashes")
	}
	p.click(`button "Press"`)
	p.isOutlined(true, "plain")
	if !flashes() {
		t.Error("a click doesn't flash")
	}
	p.does("type_text", args{"element": p.ref(`textbox "Field"`), "text": "new"})
	p.isOutlined(true, "field")
	p.does("press_key", args{"key": "Tab"})
	p.isOutlined(true, "area")
	p.click(`link "Go on"`)
	b.eventually("the outline to go with its page", func() bool { return p.mark() == nil })
}
