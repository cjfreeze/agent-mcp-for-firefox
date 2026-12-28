package test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// page is a tab with its latest snapshot.
type page struct {
	*browser
	tab     string
	outline string
}

func (b *browser) page(address string) *page {
	b.Helper()
	p := &page{browser: b, tab: b.open(address)}
	p.look()
	return p
}

func (p *page) look() {
	p.Helper()
	p.outline = p.succeeds(p.call("snapshot", args{"tab": p.tab}))
}

// ref finds the element whose line starts with this text.
func (p *page) ref(line string) string {
	p.Helper()
	match := regexp.MustCompile(`\[(e\d+)\] ` + regexp.QuoteMeta(line)).FindStringSubmatch(p.outline)
	if match == nil {
		p.Fatalf("no line %q in:\n%s", line, p.outline)
	}
	return match[1]
}

type effect struct {
	Clicked, Dialog, Address, Note, Content string
	Stuck                                   bool
}

func (p *page) does(tool string, more args) effect {
	p.Helper()
	var o effect
	p.decode(p.succeeds(p.try(tool, more)), &o)
	return o
}

func (p *page) try(tool string, more args) result {
	more["tab"] = p.tab
	return p.call(tool, more)
}

func (p *page) click(line string) effect {
	p.Helper()
	return p.does("click", args{"element": p.ref(line)})
}

// inPage evaluates an expression in the tab's page, or in its first frame.
func (p *page) inPage(frame bool, expression string) string {
	p.Helper()
	handle := p.js(`
		const { tabs } = ChromeUtils.importESModule("chrome://agent-mcp-for-firefox/content/tabs.sys.mjs");
		const { NavigableManager } = ChromeUtils.importESModule("chrome://remote/content/shared/NavigableManager.sys.mjs");
		return NavigableManager.getIdForBrowser(tabs.find(args[0]).linkedBrowser);
	`, p.tab)
	var result any
	check(p, p.user.inTab(handle, frame, "return "+expression, &result))
	text, _ := json.Marshal(result)
	return string(text)
}

// userClicks clicks an element of the page without our help.
func (p *page) userClicks(id string) {
	p.Helper()
	p.onElement(false, id, func(element map[string]string) error {
		var err error
		for _, reference := range element {
			err = p.user.command("WebDriver:ElementClick", args{"id": reference}, nil)
		}
		return err
	})
}

// userRightClicks opens Firefox's menu on an element of the page, or of its first frame.
func (p *page) userRightClicks(frame bool, id string) {
	p.Helper()
	p.onElement(frame, id, func(element map[string]string) error {
		return p.user.command("WebDriver:PerformActions", args{"actions": []args{{
			"type": "pointer", "id": "mouse", "actions": []args{
				{"type": "pointerMove", "origin": element, "x": 0, "y": 0},
				{"type": "pointerDown", "button": 2},
				{"type": "pointerUp", "button": 2},
			},
		}}}, nil)
	})
}

func (p *page) onElement(frame bool, id string, action func(element map[string]string) error) {
	p.Helper()
	p.inPage(frame, "0")
	check(p, p.user.inContent(func() error {
		var element map[string]string
		query := args{"using": "css selector", "value": "#" + id}
		if err := p.user.command("WebDriver:FindElement", query, &element); err != nil {
			return err
		}
		return action(element)
	}))
}

func TestSnapshotAndText(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/controls"))
	for _, line := range []string{
		`heading 1 "Heading"`, `button "Press"`, `checkbox "Hidden box" not checked`, `button "Shadow"`,
		`textbox "Field" value="old"`, `textbox "Password" type=password value hidden`, `textbox "Card" value hidden`,
		`spinbutton "Code" value hidden`, `spinbutton "Count" value="42"`,
		`link "Go on" to "/other"`, `link "Drawn" to "/drawn"`, `button "Disabled" disabled`,
	} {
		p.ref(line)
	}
	text := b.succeeds(b.call("read_text", args{"tab": p.tab}))
	for _, answer := range []string{p.outline, text} {
		if !strings.Contains(answer, "Some bold text") {
			t.Errorf("text is missing:\n%s", answer)
		}
		for _, hidden := range []string{"secret", "hunter2", "4111 card", "73700073"} {
			if strings.Contains(answer, hidden) {
				t.Errorf("shows %q:\n%s", hidden, answer)
			}
		}
	}
	if one := b.succeeds(b.call("read_text", args{"tab": p.tab, "element": p.ref(`heading 1`)})); one != "Heading" {
		t.Errorf("one element reads as %q", one)
	}
	p.inPage(false, `Object.assign(document.querySelector("h1"), { style: "white-space: pre-line", textContent: " Total    due \n\n  😀now " })`)
	for start, want := range map[int]string{0: "Total due\n\n😀now", 12: "😀now", 13: "now"} {
		if text := b.succeeds(b.call("read_text", args{"tab": p.tab, "element": p.ref(`heading 1`), "start": start})); text != want {
			t.Errorf("reads as %q from %d, want %q", text, start, want)
		}
	}
}

func TestLongPages(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/long"))
	first := p.ref(`button "Button number 1"`)
	p.outline = b.succeeds(b.call("snapshot", args{"tab": p.tab, "part": 2}))
	b.fails(b.call("snapshot", args{"tab": p.tab, "part": 99}), "no part 99")
	p.does("click", args{"element": first})
	p.ref(`button "Button number 1`)

	all := ""
	for start := 0; ; {
		text := b.succeeds(b.call("read_text", args{"tab": p.tab, "start": start}))
		more := regexp.MustCompile(`\n\(Characters \d+ to (\d+) of \d+\. .*\)$`).FindStringSubmatch(text)
		if more == nil {
			all += text
			break
		}
		all += strings.TrimSuffix(text, more[0])
		check(t, json.Unmarshal([]byte(more[1]), &start))
	}
	if strings.Count(all, "Paragraph number") != 3000 || !strings.Contains(all, "\nParagraph number 1500\n") {
		t.Error("the parts don't add up to the whole text")
	}
}

func TestInputInBackgroundTabs(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	b.humanOpens(s.url("one.test", "/plain"))
	for name, path := range map[string]string{"page": "/controls", "frame": "/frame?src=" + s.url("two.test", "/controls")} {
		t.Run(name, func(t *testing.T) {
			p := b.page(s.url("one.test", path))
			inFrame := name == "frame"
			if o := p.click(`button "Press"`); o.Clicked != `button "Press"` {
				t.Errorf("clicked %q", o.Clicked)
			}
			p.click(`button "Far down"`)
			p.click(`button "Shadow"`)
			if log := p.inPage(inFrame, "log"); log != `["click true plain","click true low","click true "]` {
				t.Errorf("the page saw %s", log)
			}
			p.click(`checkbox "Hidden box"`)
			if checked := p.inPage(inFrame, `document.getElementById("box").checked`); checked != "true" {
				t.Error("the label did not check the box")
			}
			if o := p.does("type_text", args{"element": p.ref(`textbox "Field"`), "text": "new"}); !o.Stuck {
				t.Errorf("not typed: %+v", o)
			}
			if value := p.inPage(inFrame, `document.getElementById("field").value`); value != `"new"` {
				t.Errorf("the field holds %s", value)
			}
			if title := b.js(`return gBrowser.selectedTab.label`); title != "Plain" {
				t.Errorf("the user's tab changed to %s", title)
			}
		})
	}
}

func TestClickLimits(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/controls"))
	b.fails(p.try("click", args{"element": p.ref(`button "Below"`)}), `covered by <div> "In front"`)
	b.fails(p.try("click", args{"element": p.ref(`button "Disabled"`)}), "is disabled")
	if log := p.inPage(false, "log"); log != "[]" {
		t.Errorf("the page saw %s", log)
	}
	if o := p.click(`link "Some long wrapped link"`); !strings.HasSuffix(o.Address, "#wrapped") {
		t.Errorf("the wrapped link led to %s", o.Address)
	}

	p.does("click", args{"element": p.ref(`link "Go on"`), "button": "right"})
	p.does("click", args{"element": p.ref(`link "Go on"`), "modifiers": []string{accelerator}})
	if menu := b.js(`return document.getElementById("contentAreaContextMenu").state + gBrowser.tabs.length`); menu != "closed2" {
		t.Errorf("Firefox reacted to the click: %s", menu)
	}

	replaced := p.ref(`button "Replace me"`)
	p.does("click", args{"element": replaced})
	b.fails(p.try("click", args{"element": replaced}), "Take a new snapshot")
	old := p.ref(`button "Press"`)
	p.look()
	b.fails(p.try("click", args{"element": old}), "not in the latest snapshot")
	link := p.ref(`link "Go on"`)
	if o := p.does("click", args{"element": link}); o.Address != s.url("one.test", "/other") {
		t.Errorf("the link led to %s", o.Address)
	}
	b.fails(p.try("click", args{"element": link}), "Take a new snapshot")
}

func TestPopups(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	b.humanOpens(s.url("one.test", "/plain"))
	p := b.page(s.url("one.test", "/controls"))
	p.click(`link "Tab"`)
	p.click(`button "Window"`)
	b.eventually("the agent to have both", func() bool {
		return strings.Count(b.succeeds(b.call("list_tabs", nil)), `"title": "Other"`) == 2
	})
	b.eventually("the window to close", func() bool {
		return b.js(`return [...Services.wm.getEnumerator("navigator:browser")].length`) == "1"
	})
	if title := b.js(`return gBrowser.selectedTab.label`); title != "Plain" {
		t.Errorf("the user's tab changed to %s", title)
	}
}

func TestPopupsObeyNever(t *testing.T) {
	s := startSites(t)
	b := start(t, "access = allow\n[two.test]\naccess = never")
	p := b.page(s.url("one.test", "/controls"))
	p.inPage(false, `document.getElementById("window").setAttribute("onclick", "open('`+s.url("two.test", "/other")+`', '', 'width=300')")`)
	p.click(`button "Window"`)
	p.inPage(false, `document.getElementById("blank").href = "`+s.url("two.test", "/framed")+`"`)
	p.click(`link "Tab"`)
	p.click(`button "Press"`)
	if s.saw("two.test/other") || s.saw("two.test/framed") {
		t.Error("a pop-up reached a site that is never allowed")
	}
}

func TestDialogs(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/controls"))
	b.fails(p.try("handle_dialog", args{"action": "accept"}), "no open dialog")
	if o := p.click(`button "Ask"`); !strings.Contains(o.Dialog, `(prompt): "Your name?"`) {
		t.Errorf("the dialog was not reported: %+v", o)
	}
	b.fails(p.try("snapshot", args{}), "handle_dialog")
	p.does("handle_dialog", args{"action": "accept", "text": "José"})
	p.look()
	p.ref(`button "José"`)

	p.inPage(false, `void addEventListener("beforeunload", (event) => event.preventDefault())`)
	// Marionette would answer this dialog itself.
	check(t, b.user.command("WebDriver:DeleteSession", args{}, nil))
	if o := p.click(`link "Go on"`); !strings.Contains(o.Dialog, "leave page") {
		t.Errorf("the dialog was not reported: %+v", o)
	}
	if o := p.does("handle_dialog", args{"action": "accept"}); o.Address != s.url("one.test", "/other") {
		t.Errorf("ended at %s", o.Address)
	}
}

func TestTyping(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/controls"))
	const words = "é 日本語 👩‍🚀 end"
	for field, text := range map[string]string{"Field": words + "\t \x01", "Area": words + "\t  a\n\nb\n", "Rich": words} {
		ref := p.ref(`textbox "` + field + `"`)
		if o := p.does("type_text", args{"element": ref, "text": text}); !o.Stuck {
			t.Errorf("%s didn't take the text: %+v", field, o)
		}
		if read := b.succeeds(b.call("read_text", args{"tab": p.tab, "element": ref})); read != text {
			t.Errorf("%s reads as %q", field, read)
		}
		if o := p.does("type_text", args{"element": ref, "text": "!", "append": true}); !o.Stuck {
			t.Errorf("%s didn't take more text: %+v", field, o)
		}
		if o := p.does("type_text", args{"element": ref, "text": "", "append": true}); !o.Stuck || o.Content != "" {
			t.Errorf("%s changed when nothing was added: %+v", field, o)
		}
		if o := p.does("type_text", args{"element": ref, "text": ""}); !o.Stuck {
			t.Errorf("%s wasn't cleared: %+v", field, o)
		}
	}
	if o := p.does("type_text", args{"element": p.ref(`textbox "Rich"`), "text": "a\tb"}); o.Stuck || !strings.Contains(o.Note, "Only spaces") {
		t.Errorf("a changed tab was not reported: %+v", o)
	}
	if o := p.does("type_text", args{"element": p.ref(`textbox "Upper"`), "text": "abc"}); o.Stuck || o.Content != `"ABC"` {
		t.Errorf("a changed value was not reported: %+v", o)
	}
	p.inPage(false, `document.getElementById("upper").setAttribute("oninput", "this.outerHTML = this.outerHTML")`)
	if o := p.does("type_text", args{"element": p.ref(`textbox "Upper"`), "text": "5"}); o.Stuck || !strings.Contains(o.Note, "replaced") {
		t.Errorf("a replaced field was not reported: %+v", o)
	}
	if answer := b.succeeds(p.try("type_text", args{"element": p.ref(`textbox "Password"`), "text": "x", "append": true})); strings.Contains(answer, "hunter2") {
		t.Errorf("shows the password: %s", answer)
	}
	b.fails(p.try("type_text", args{"element": p.ref(`textbox "Field"`), "text": "a\nb"}), "only one line")
	b.fails(p.try("type_text", args{"element": p.ref(`textbox "Area"`), "text": "a\r\nb"}), "carriage returns")
	b.fails(p.try("type_text", args{"element": p.ref(`button "Press"`), "text": "x"}), "not a text field")

	area := p.ref(`textbox "Area"`)
	typing := b.later("type_text", args{"tab": p.tab, "element": area, "text": strings.Repeat("word ", 50_000)})
	b.eventually("the typing to start", func() bool { return p.inPage(false, `area.value.startsWith("word word")`) == "true" })
	b.configure(allowAll + "\nenabled = off")
	b.stopped(typing, "turned agent access off")
	before := p.inPage(false, "area.value.length")
	time.Sleep(200 * time.Millisecond)
	if after := p.inPage(false, "area.value.length"); after != before {
		t.Errorf("typing went on after access was turned off: %s, then %s characters", before, after)
	}
	b.configure(allowAll)

	date := p.ref(`textbox "Date"`)
	if o := p.does("type_text", args{"element": date, "text": "2026-01-31"}); !o.Stuck || !strings.Contains(o.Note, "without key events") {
		t.Errorf("the date didn't stick: %+v", o)
	}
	b.fails(p.try("type_text", args{"element": date, "text": "2026-02-01", "append": true}), "only a whole value")
	if value := p.inPage(false, `document.getElementById("date").value`); value != `"2026-01-31"` {
		t.Errorf("the date is now %s", value)
	}
}

func TestClickRightAfterShowing(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\nhuman_tabs = full")
	for range 3 {
		p := &page{browser: b, tab: b.humanOpens(s.url("one.test", "/controls"))}
		p.look()
		p.click(`button "Press"`)
		if log := p.inPage(false, "log"); log != `["click true plain"]` {
			t.Errorf("the page saw %s", log)
		}
	}
}

func TestFramesNeedTheirOwnPermission(t *testing.T) {
	s := startSites(t)
	b := start(t, "[one.test]\naccess = allow")
	p := b.page(s.url("one.test", "/frame?src="+s.url("two.test", "/plain")))
	if !strings.Contains(p.outline, "(Not read: a frame from two.test, which the user hasn't allowed yet.") || strings.Contains(p.outline, "Hello") {
		t.Errorf("wrong outline:\n%s", p.outline)
	}
	reading := b.later("read_text", args{"tab": p.tab, "element": p.ref("frame")})
	b.answer("Allow once")
	if text := b.succeeds(<-reading); !strings.Contains(text, "Hello") {
		t.Errorf("the frame reads as %q", text)
	}
}

// A frame from another host of the same site shares the page's process, so only our own checks keep input out.
func TestInputStaysOutOfClosedFrames(t *testing.T) {
	s := startSites(t)
	for name, place := range map[string]string{"page": "document.body", "shadow": `document.body.appendChild(
		document.createElement("div")).attachShadow({ mode: "closed" })`} {
		t.Run(name, func(t *testing.T) {
			b := start(t, "[two.test]\naccess = allow\n[sub.two.test]\naccess = ask")
			p := b.page(s.url("two.test", "/plain"))
			p.inPage(false, `(() => {
				const button = document.createElement("div");
				button.setAttribute("role", "button");
				button.ariaLabel = "Around";
				button.style.display = "inline-block";
				button.innerHTML = "<iframe title='Inner' style='display: block' src='`+s.url("sub.two.test", "/controls")+`'></iframe>";
				`+place+`.append(button);
				window.inner = button.firstChild;
			})()`)
			b.eventually("the frame", func() bool {
				p.look()
				return strings.Contains(p.outline, "a frame from sub.two.test, which the user hasn't allowed yet")
			})
			b.fails(p.try("click", args{"element": p.ref(`frame "Inner"`)}), "This is a frame")
			b.fails(p.try("click", args{"element": p.ref(`button "Around"`)}), `covered by frame "Inner"`)
			p.inPage(false, "inner.focus()")
			p.inPage(true, `document.getElementById("field").focus()`)
			pressing := b.later("press_key", args{"tab": p.tab, "key": "x"})
			b.answer("Never")
			b.fails(<-pressing, "never allow sub.two.test")
			if seen := p.inPage(true, `log + document.getElementById("field").value`); seen != `"old"` {
				t.Errorf("the frame saw %s", seen)
			}
		})
	}
}

func TestFramesThatKeepLoading(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("one.test", "/frame?src="+s.url("two.test", "/plain")))
	p.inPage(false, `(() => {
		const frame = document.querySelector("iframe");
		document.body.append("Still here");
		window.loads = 0;
		frame.onload = () => { window.loads++; frame.src = frame.src; };
		frame.onload();
	})()`)
	for range 300 {
		p.look()
		for _, text := range []string{p.outline, b.succeeds(p.try("read_text", args{}))} {
			if !strings.Contains(text, "Still here") {
				t.Fatalf("the page reads as %s", text)
			}
		}
	}
	if loads, _ := strconv.Atoi(p.inPage(false, "window.loads")); loads < 10 {
		t.Errorf("the frame loaded only %d times", loads)
	}

	empty := b.page(s.url("two.test", "/plain"))
	empty.inPage(false, "document.documentElement.remove()")
	empty.look()
	if !strings.Contains(empty.outline, "The page is empty") {
		t.Errorf("a page without elements reads as %s", empty.outline)
	}
}

// A frame that is closed to the agent doesn't count, but one that is still loading may show the text.
func TestWaitForGoneText(t *testing.T) {
	s := startSites(t)
	b := start(t, "[one.test]\naccess = allow\n[sub.two.test]\naccess = never")
	slow, plain := s.url("one.test", "/slow"), s.url("one.test", "/plain")
	asks, never := s.url("two.test", "/plain"), s.url("sub.two.test", "/plain")
	const (
		timeUp      = "The time is up."
		missing     = "The text wasn't in the parts of the page that could be read."
		stillLoads  = "Not read: a frame that is still loading"
		needsAnswer = "Not read: a frame from two.test, which the user hasn't allowed yet. To ask for it, read the frame's element"
		isBlocked   = "Not read: a frame from a site the user has blocked"
	)
	for _, test := range []struct {
		name   string
		frames []string
		next   string // what the first frame shows after a second
		met    bool
		notes  []string
	}{
		{"ask", []string{asks}, "", true, []string{needsAnswer}},
		{"never", []string{never}, "", true, []string{isBlocked}},
		{"loading", []string{slow}, "", false, []string{timeUp, missing, stillLoads}},
		{"loading and closed", []string{slow, asks}, "", false, []string{timeUp, missing, stillLoads, needsAnswer}},
		{"loading, then closed", []string{slow}, asks, true, []string{needsAnswer}},
		{"loading, then shown", []string{slow}, plain, false, []string{timeUp}},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := b.page(s.url("one.test", "/other"))
			for _, address := range test.frames {
				p.inPage(false, fmt.Sprintf(`document.body.appendChild(document.createElement("iframe")).src = %q`, address))
			}
			b.eventually("the frames", func() bool {
				text := b.succeeds(p.try("read_text", args{}))
				return strings.Count(text, "(Not read: ") == len(test.frames) &&
					strings.Contains(text, stillLoads) == slices.Contains(test.frames, slow) &&
					strings.Contains(text, isBlocked) == slices.Contains(test.frames, never)
			})
			seconds := 3
			if test.next != "" {
				seconds = 10 // The next page has to arrive in this time.
			}
			waiting := b.later("wait_for", args{"tab": p.tab, "text": "Hello", "gone": true, "seconds": seconds})
			if test.next != "" {
				time.Sleep(time.Second)
				p.inPage(false, fmt.Sprintf(`document.querySelector("iframe").src = %q`, test.next))
			}
			var got struct {
				Met  bool
				Note string
			}
			b.decode(b.succeeds(<-waiting), &got)
			if want := strings.Join(test.notes, "\n"); got.Met != test.met || got.Note != want {
				t.Errorf("met is %t with the note %q, want %t with %q", got.Met, got.Note, test.met, want)
			}
		})
	}
}

// The notes are about the frame alone, and don't name a blocked site, which a redirect may have led to.
func TestNotesOnClosedFrames(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	const readable = "human_tabs = read-only\n[one.test]\naccess = allow\n"
	frame := s.url("two.test", "/plain")
	redirect := s.url("one.test", "/redirect?to=") + frame
	for _, test := range []struct{ name, settings, frame, note string }{
		{"ask", readable, frame, "a frame from two.test, which the user hasn't allowed yet. To ask for it, read the frame's element"},
		{"off", readable + "[two.test]\naccess = allow\nhuman_tabs = off", frame, "a frame from two.test is closed by the user's settings"},
		{"never", readable + "[two.test]\naccess = never", frame, "a frame from a site the user has blocked"},
		{"redirect to never", readable + "[two.test]\naccess = never", redirect, "a frame from a site the user has blocked"},
		{"human check", readable + "[challenges.cloudflare.com]\naccess = allow", s.url("challenges.cloudflare.com", "/plain"),
			"a check for humans, which only the user can complete. If the page needs it, ask them to, then go on"},
	} {
		for owner, open := range map[string]func(string) string{"agent": b.open, "user": b.humanOpens} {
			if test.name == "off" && owner == "agent" {
				continue // The setting is only for the user's own tabs.
			}
			t.Run(test.name+" in a tab of the "+owner, func(t *testing.T) {
				b.configure(test.settings)
				p := &page{browser: b, tab: open(s.url("one.test", "/other"))}
				p.inPage(false, fmt.Sprintf(`document.body.appendChild(document.createElement("iframe")).src = %q`, test.frame))
				// A refused load is an empty document for a moment, before its error page.
				b.eventually("the frame", func() bool {
					return b.js(tabsModule+`
						const [frame] = tabs.find(args[0]).linkedBrowser.browsingContext.children;
						return Boolean(frame?.currentWindowGlobal) && !frame.currentWindowGlobal.isInitialDocument;
					`, p.tab) == "true"
				})
				p.look()
				var waited struct{ Note string }
				b.decode(b.succeeds(p.try("wait_for", args{"text": "Hello", "gone": true})), &waited)
				for tool, got := range map[string]string{
					"snapshot":  p.outline,
					"read_text": b.succeeds(p.try("read_text", args{})),
					"wait_for":  "(" + waited.Note + ")",
				} {
					if !strings.Contains(got, "(Not read: "+test.note+")") || strings.Count(got, "Not read") != 1 {
						t.Errorf("%s says %s", tool, got)
					}
					if strings.Contains(got, "two.test") != strings.Contains(test.note, "two.test") {
						t.Errorf("%s names the site: %s", tool, got)
					}
				}
			})
		}
	}
}

// watchFrames adds 20 frames, looks at them until a moment after all have settled, and returns the notes.
const watchFrames = tabsModule + `
	const { pages } = ChromeUtils.importESModule("chrome://agent-mcp-for-firefox/content/pages.sys.mjs");
	const { closedFrame, siteOf } = ChromeUtils.importESModule("chrome://agent-mcp-for-firefox/content/permissions.sys.mjs");
	const [id, address, how] = args;
	const tab = tabs.find(id);
	const { linkedBrowser: { browsingContext: page, messageManager } } = tab;
	const add = "{ const { document } = content; for (let i = 0; i < 20; i++) document.body.appendChild(document.createElement('iframe')).src = '" + address + "'; }";
	messageManager.loadFrameScript("data:," + encodeURIComponent(add), false);
	const during = new Set();
	const stopped = new Set();
	const settled = new Set();
	for (let end = Date.now() + 20000; Date.now() < end; await new Promise((resolve) => Services.tm.dispatchToMainThread(resolve))) {
		for (const context of page.children) {
			const frame = context.currentWindowGlobal;
			if (!frame) {
				continue;
			}
			// Once is enough. Repeating it in every round buries a slow page process in messages.
			if (how === "stop" && !siteOf(frame) && !stopped.has(context)) {
				stopped.add(context);
				context.stop(Ci.nsIWebNavigation.STOP_ALL);
			}
			// A refused load is an empty document for a moment, before its error page.
			if (!(how === "refuse" ? frame.isInitialDocument : pages.isPlaceholder(frame))) {
				during.add(closedFrame(tab, frame, false) ?? "none");
			}
			// Until its load starts, a frame is an empty document of the page around it.
			if (!settled.has(context) && (how === "stop" ? !siteOf(frame) && !pages.isPlaceholder(frame) : !frame.isInitialDocument)) {
				settled.add(context);
				if (settled.size === 20) {
					end = Date.now() + 100;
				}
			}
		}
	}
	const notes = page.children.map(({ currentWindowGlobal: frame }) =>
		pages.isPlaceholder(frame) ? "loading" : (closedFrame(tab, frame, false) ?? "none"));
	return JSON.stringify({ During: [...during], Settled: [...new Set(notes)], Count: settled.size });
`

func TestNotesWhileFramesLoad(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\n[sub.two.test]\naccess = never")
	const blank, blocked = "a frame that shows no web page", "a frame from a site the user has blocked"
	for _, test := range []struct{ how, address, settled string }{
		{"load", s.url("two.test", "/plain"), "none"},
		{"refuse", s.url("sub.two.test", "/plain"), blocked},
		{"stop", s.url("two.test", "/plain"), blank},
	} {
		t.Run(test.how, func(t *testing.T) {
			p := b.page(s.url("one.test", "/other"))
			var got struct {
				During, Settled []string
				Count           int
			}
			b.decode(b.js(watchFrames, p.tab, test.address, test.how), &got)
			// A frame is empty and readable until its load starts.
			during := slices.DeleteFunc(got.During, func(note string) bool { return test.how == "stop" && note == "none" })
			if want := []string{test.settled}; got.Count != 20 || !slices.Equal(got.Settled, want) || !slices.Equal(during, want) {
				t.Errorf("%d of 20 frames settled, had the notes %q and ended with %q, want %q", got.Count, during, got.Settled, want)
			}
			if test.how == "stop" {
				var wait struct {
					Met  bool
					Note string
				}
				b.decode(b.succeeds(p.try("wait_for", args{"text": "Hello", "gone": true})), &wait)
				if !wait.Met || !strings.Contains(wait.Note, blank) {
					t.Errorf("met is %t with the note %q", wait.Met, wait.Note)
				}
			}
		})
	}
}

func TestHumanChecks(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	const check = "a check for humans"
	p := b.page(s.url("one.test", "/frame?src="+s.url("challenges.cloudflare.com", "/controls")))
	b.eventually("the frame", func() bool { p.look(); return strings.Contains(p.outline, check) })
	if text := b.succeeds(p.try("read_text", args{})); !strings.Contains(text, check) || strings.Contains(text, "Heading") {
		t.Errorf("the page reads as %s", text)
	}
	p.inPage(false, `document.querySelector("iframe").focus()`)
	b.fails(p.try("press_key", args{"key": "Tab"}), check)
	if text := b.succeeds(p.try("wait_for", args{"text": check, "seconds": 1})); !strings.Contains(text, `"met":false`) {
		t.Errorf("our own words count as the page's: %s", text)
	}
	gone := b.succeeds(p.try("wait_for", args{"text": "Heading", "gone": true}))
	if !strings.Contains(gone, `"met":true`) || !strings.Contains(gone, "Not read: "+check) {
		t.Errorf("without the frame, the wait ended with %s", gone)
	}
	if page := b.page(s.url("challenges.cloudflare.com", "/plain")); !strings.Contains(page.outline, "Hello") {
		t.Errorf("a whole page is not a check:\n%s", page.outline)
	}
}

func TestReadOnlyTabsRefuseInput(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\nhuman_tabs = read-only")
	p := &page{browser: b, tab: b.humanOpens(s.url("one.test", "/controls"))}
	p.look()
	b.fails(p.try("click", args{"element": p.ref(`button "Press"`)}), "only read")
	b.fails(p.try("type_text", args{"element": p.ref(`textbox "Field"`), "text": "x"}), "only read")
	if log := p.inPage(false, "log"); log != "[]" {
		t.Errorf("the page saw %s", log)
	}
}
