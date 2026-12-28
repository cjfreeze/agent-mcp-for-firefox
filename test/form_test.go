package test

import (
	"regexp"
	"strings"
	"testing"
)

// watchUI counts what Firefox opens in front of the user from now on.
func (b *browser) watchUI() {
	b.Helper()
	b.js(`
		window.opened = [];
		window.addEventListener("popupshowing", (event) => {
			if (!/tooltip/.test(event.target.localName)) window.opened.push(event.target.id);
		}, true);
		const registrar = Components.manager.QueryInterface(Ci.nsIComponentRegistrar);
		for (const [contract, type] of [["@mozilla.org/filepicker;1", "nsIFilePicker"], ["@mozilla.org/colorpicker;1", "nsIColorPicker"]]) {
			registrar.registerFactory(Services.uuid.generateUUID(), "", contract, {
				QueryInterface: ChromeUtils.generateQI(["nsIFactory"]),
				createInstance: (iid) => ({
					QueryInterface: ChromeUtils.generateQI([type]),
					init() {},
					open(callback) { window.opened.push(type); callback.done(type === "nsIFilePicker" ? 1 : ""); },
				}).QueryInterface(iid),
			});
		}
	`)
}

func (b *browser) opened() string {
	b.Helper()
	return b.js(`await new Promise((resolve) => setTimeout(resolve, 500)); return (window.opened ?? []).join()`)
}

func TestNothingOpensInFrontOfTheUser(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\nhuman_tabs = full")
	b.watchUI()
	p := &page{browser: b, tab: b.humanOpens(s.url("one.test", "/form"))}
	p.look()
	for line, tool := range map[string]string{
		`combobox "One"`: "choose_option", `file upload "File"`: "upload_file", `button "Attach"`: "upload_file",
		`textbox "Color"`: "type_text", `button "Calendar"`: "type_text",
	} {
		if o := p.click(line); !strings.Contains(o.Note, tool) {
			t.Errorf("%s: %+v", line, o)
		}
	}
	p.does("click", args{"element": p.ref(`combobox "One"`)})
	if o := p.does("press_key", args{"key": " "}); !strings.Contains(o.Note, "choose_option") {
		t.Errorf("space: %+v", o)
	}
	p.click(`button "Attach"`)
	for _, key := range []string{"/", "'", "x"} {
		p.does("press_key", args{"key": key})
	}
	for _, key := range []string{"t", "f", "l", "w", "p", "s"} {
		p.does("press_key", args{"key": key, "modifiers": []string{accelerator}})
	}
	p.does("press_key", args{"key": "F6"})
	if opened := b.opened(); opened != "" {
		t.Errorf("Firefox opened %s", opened)
	}
	if state := b.js(`return [gBrowser.tabs.length, gFindBarInitialized && !gFindBar.hidden].join()`); state != "2,false" {
		t.Errorf("Firefox reacted: %s", state)
	}

	// The user can still open all of them.
	for id, want := range map[string]string{
		"attach": "nsIFilePicker$", "color": "(nsIColorPicker|ColorPickerPanel)$", "one": "ContentSelectDropdownPopup$",
	} {
		p.userClicks(id)
		b.eventually(want, func() bool { return regexp.MustCompile(want).MatchString(b.opened()) })
		b.js(`for (const popup of document.querySelectorAll("panel, menupopup")) popup.hidePopup()`)
	}
}

func TestPressKey(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	b.humanOpens(s.url("one.test", "/plain"))
	for name, path := range map[string]string{"page": "/form", "frame": "/frame?src=" + s.url("two.test", "/form")} {
		t.Run(name, func(t *testing.T) {
			p := b.page(s.url("one.test", path))
			inFrame := name == "frame"
			p.click(`textbox "First"`)
			p.does("press_key", args{"key": "é"})
			p.does("press_key", args{"key": "B", "modifiers": []string{"shift"}})
			p.does("press_key", args{"key": "Backspace"})
			value := `document.getElementById("first").value`
			if value := p.inPage(inFrame, value); value != `"é"` {
				t.Errorf("the field holds %s", value)
			}
			p.does("type_text", args{"element": p.ref(`textbox "First"`), "text": "a B1"})
			keys := `log.filter((line) => line.startsWith("keydown")).slice(-4).join()`
			if keys := p.inPage(inFrame, keys); keys != `"keydown true a KeyA 65,keydown true   Space 32,keydown true B KeyB 66,keydown true 1 Digit1 49"` {
				t.Errorf("the page saw %s", keys)
			}
			p.does("press_key", args{"key": "a", "modifiers": []string{accelerator}})
			p.does("press_key", args{"key": "Delete"})
			if value := p.inPage(inFrame, value); value != `""` {
				t.Errorf("the field still holds %s", value)
			}
			for _, step := range []struct {
				modifiers []string
				want      string
			}{{nil, `textbox "Second"`}, {[]string{"shift"}, `textbox "First"`}} {
				var focus struct{ Focused string }
				p.decode(p.succeeds(p.try("press_key", args{"key": "Tab", "modifiers": append([]string{}, step.modifiers...)})), &focus)
				if focus.Focused != step.want {
					t.Errorf("Tab %v led to %s", step.modifiers, focus.Focused)
				}
			}
			b.fails(p.try("press_key", args{"key": "v", "modifiers": []string{accelerator}}), "clipboard")
			b.fails(p.try("press_key", args{"key": "Enterr"}), "no key")
			p.does("press_key", args{"key": "Enter"})
			b.eventually("the form to be sent", func() bool { return p.inPage(inFrame, "document.title") == `"Other"` })
		})
	}
}

func TestTabStaysInThePage(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\nhuman_tabs = full")
	p := &page{browser: b, tab: b.humanOpens(s.url("one.test", "/login"))}
	p.look()
	b.js(`gURLBar.focus()`)
	p.does("press_key", args{"key": "F6"})
	for range 30 {
		p.does("press_key", args{"key": "Tab"})
	}
	if focused := b.js(`return document.activeElement.closest("#urlbar") !== null`); focused != "true" {
		t.Error("the user's focus moved")
	}
}

func TestChooseOption(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/form"))
	choose := func(list string, options ...string) result {
		return p.try("choose_option", args{"element": p.ref(list), "options": append([]string{}, options...)})
	}
	for want, r := range map[string]result{
		`{"selected":["Second one"]`: choose(`combobox "One"`, "Second one"),
		`{"selected":["Red","Blue"]`: choose(`listbox "Many"`, "Blue", "Red"),
	} {
		if answer := b.succeeds(r); !strings.HasPrefix(answer, want) {
			t.Errorf("got %s, want %s", answer, want)
		}
	}
	if state := p.inPage(false, `[one.value, many.selectedOptions.length, log.filter((line) => line.startsWith("change")).length].join()`); state != `"b,2,2"` {
		t.Errorf("the page has %s", state)
	}
	b.fails(choose(`combobox "One"`, "Same"), `"c", "d"`)
	p.inPage(false, `one.options[0].label = "c"`)
	b.fails(choose(`combobox "One"`, "Same"), `one: "d".`)
	p.inPage(false, `one.options[0].label = "First"`)
	b.succeeds(choose(`combobox "One"`, "d"))
	b.fails(choose(`combobox "One"`, "Closed"), "disabled")
	b.fails(choose(`combobox "One"`, "None"), "no option")
	b.fails(choose(`combobox "One"`, "First", "Same"), "exactly one")
	b.fails(choose(`button "Attach"`, "First"), "not a list")

	p.inPage(false, `one.setAttribute("onchange", "this.outerHTML = this.outerHTML")`)
	if answer := b.succeeds(choose(`combobox "One"`, "First")); strings.Contains(answer, "selected") || !strings.Contains(answer, "replaced") {
		t.Errorf("a replaced list was not reported: %s", answer)
	}

	p = b.page(s.url("one.test", "/pay"))
	if answer := b.succeeds(choose(`combobox "Month"`, "04")); !strings.Contains(answer, "(hidden)") {
		t.Errorf("shows part of a card: %s", answer)
	}
}

func TestScrollAndWait(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/form"))
	type position struct{ Down, Right int }
	scroll := func(more args) (now position) {
		p.decode(p.succeeds(p.try("scroll", more)), &now)
		return now
	}
	if now := scroll(args{"down": 300}); now.Down != 300 {
		t.Errorf("the page is at %+v", now)
	}
	if now := scroll(args{"element": p.ref(`button "In the box"`), "down": 100, "right": 50}); now != (position{100, 50}) {
		t.Errorf("the box is at %+v", now)
	}
	b.fails(p.try("scroll", args{}), "Give an element")
	scroll(args{"element": p.ref(`button "Later"`)})

	wait := func(more args) bool {
		var answer struct{ Met bool }
		p.decode(p.succeeds(p.try("wait_for", more)), &answer)
		return answer.Met
	}
	later := p.ref(`button "Later"`)
	p.inPage(false, `low.disabled = true`)
	if wait(args{"element": later, "seconds": 1}) || wait(args{"element": later, "gone": true, "seconds": 1}) {
		t.Error("wrong while the button is disabled")
	}
	p.inPage(false, `low.disabled = false`)
	if !wait(args{"element": later}) || wait(args{"text": "It is done", "seconds": 1}) {
		t.Error("wrong before the click")
	}
	p.click(`button "Later"`)
	if !wait(args{"text": "It  is done"}) || !wait(args{"element": later, "gone": true}) || !wait(args{"address": "/form"}) {
		t.Error("wrong after the click")
	}
	b.fails(p.try("wait_for", args{"text": "a", "address": "b"}), "Give one of")
	b.fails(p.try("wait_for", args{"text": "  "}), "Give one of")
	stale := b.starts("wait_for", args{"tab": p.tab, "element": p.ref(`button "Send"`), "gone": true})
	p.look()
	b.fails(<-stale, "newer snapshot")

	p.inPage(false, `[document.activeElement.blur(), scrollTo(0, 0)]`)
	if o := p.does("press_key", args{"key": "PageDown"}); !strings.Contains(o.Note, "Use scroll.") {
		t.Errorf("PageDown: %+v", o)
	}
	if o := p.does("press_key", args{"key": "F2"}); o.Note != "" {
		t.Errorf("F2: %+v", o)
	}
	waiting := b.starts("wait_for", args{"tab": p.tab, "text": "Hello"})
	b.succeeds(b.call("navigate", args{"tab": p.tab, "address": s.url("one.test", "/plain")}))
	if answer := b.succeeds(<-waiting); answer != `{"met":true}` {
		t.Errorf("the wait ended with %s", answer)
	}
}
