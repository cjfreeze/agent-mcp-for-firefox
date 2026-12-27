package test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"
)

var (
	red   = color.RGBA{255, 0, 0, 255}
	green = color.RGBA{0, 255, 0, 255}
	blue  = color.RGBA{0, 0, 255, 255}
	gray  = color.RGBA{128, 128, 128, 255}
)

type picture struct {
	image.Image
	note string
}

func (p *page) picture(r result) picture {
	p.Helper()
	p.succeeds(r)
	decoded, err := png.Decode(bytes.NewReader(r.image))
	check(p, err)
	return picture{decoded, r.text}
}

func (p picture) at(x, y int) color.RGBA { return color.RGBAModel.Convert(p.At(x, y)).(color.RGBA) }

func (p picture) has(wanted color.RGBA) bool {
	for y := range p.Bounds().Dy() {
		for x := range p.Bounds().Dx() {
			if p.at(x, y) == wanted {
				return true
			}
		}
	}
	return false
}

// withFrame opens a page of two.test with a frame, in a tab that the user sees.
func (b *browser) withFrame(s *sites, host, path, style, around string) *page {
	b.Helper()
	p := b.page(s.url("two.test", "/plain"))
	frame := fmt.Sprintf(`<iframe id="frame" src="%s" style="position: absolute; left: 0; top: 0; width: 100px; height: 100px; border: 0; %s"></iframe>`, s.url(host, path), style)
	p.inPage(false, "void (document.body.innerHTML = `"+around+frame+"`)")
	b.eventually("the frame", func() bool {
		return p.inPage(true, "location.pathname + document.readyState") == quote(path+"complete")
	})
	b.js(tabsModule+`
		gBrowser.selectedTab = tabs.find(args[0]);
		await new Promise((resolve) => setTimeout(resolve, 500)); // Showing a tab resizes its page.
	`, p.tab)
	return p
}

func TestScreenshot(t *testing.T) {
	s := startSites(t)
	b := start(t, "[one.test]\naccess = allow")
	b.humanOpens(s.url("one.test", "/plain"))
	p := b.page(s.url("one.test", "/drawing"))
	draw := func(more args) picture { t.Helper(); return p.picture(p.try("screenshot", more)) }

	if shot := draw(args{}); shot.at(50, 50) != red || shot.at(250, 50) != gray || !strings.Contains(shot.note, "Covered in gray: a frame from two.test, which the user hasn't allowed yet.") {
		t.Errorf("got %v and %v, %q", shot.at(50, 50), shot.at(250, 50), shot.note)
	}
	if shot := draw(args{"element": p.ref(`img "Blue"`)}); shot.Bounds().Dx() != 50 || shot.at(2, 2) != blue || shot.at(48, 38) != blue || shot.note != "" {
		t.Errorf("got %v, %v, %q", shot.at(2, 2), shot.Bounds(), shot.note)
	}
	if shot := draw(args{"element": p.ref(`img "Huge"`)}); shot.Bounds().Dx() != 2000 || shot.at(1990, 490) != green || !strings.Contains(shot.note, "50%") {
		t.Errorf("got %v, %v, %q", shot.at(1990, 490), shot.Bounds(), shot.note)
	}
	b.configure("access = allow")
	b.eventually("the frame", func() bool { return draw(args{}).at(250, 50) == green })
}

// one.test gets a process of its own. sub.two.test shares the one of the page.
var closedFrames = []string{"one.test", "sub.two.test"}

func TestScreenshotsLeaveOutClosedFrames(t *testing.T) {
	const filter = `<svg width="0" height="0"><filter id="shift" x="0" y="0" width="500" height="500" filterUnits="userSpaceOnUse"
		primitiveUnits="userSpaceOnUse"><feOffset dx="200"/></filter></svg>`
	s := startSites(t)
	b := start(t, "[two.test]\naccess = allow")
	for _, host := range closedFrames {
		for name, place := range map[string][2]string{
			"plain":      {},
			"filter":     {"opacity: 1 !important; filter: url(#shift)", filter},
			"transition": {"transition: all 100s; will-change: opacity", ""},
			"copy":       {"", `<div style="position: absolute; left: 200px; width: 100px; height: 100px; background: -moz-element(#frame)"></div>`},
		} {
			p := b.withFrame(s, host, "/green", place[0], place[1])
			if shot := p.picture(p.try("screenshot", args{})); shot.has(green) || shot.at(50, 50) != gray {
				t.Errorf("%s, %s: the frame is in the picture", host, name)
			}
		}

		p := b.withFrame(s, host, "/green", "", "")
		p.inPage(false, `void (() => {
			const { port1, port2 } = new MessageChannel();
			const { style } = document.getElementById("frame");
			port1.onmessage = () => { style.left = style.left === "0px" ? "200px" : "0px"; port2.postMessage(0); };
			port2.postMessage(0);
		})()`)
		pictures := 0
		for range 20 {
			r := p.try("screenshot", args{})
			if r.isError {
				b.fails(r, "kept changing")
				continue
			}
			pictures++
			if p.picture(r).has(green) {
				t.Errorf("%s: a frame that moves is in the picture", host)
			}
		}
		if pictures == 0 {
			t.Errorf("%s: no picture of a page that moves", host)
		}
	}
}

// Neither the user nor the page should notice that frames are left out.
func TestScreenshotsDisturbNothing(t *testing.T) {
	s := startSites(t)
	b := start(t, "[two.test]\naccess = allow")
	for _, host := range closedFrames {
		p := b.withFrame(s, host, "/controls", "transition: opacity 2s", "")
		p.inPage(true, `void (() => {
			document.getElementById("field").focus({ preventScroll: true });
			window.seen = [];
			for (const type of ["blur", "focus", "resize", "scroll", "visibilitychange", "pagehide"]) {
				addEventListener(type, () => seen.push(type), true);
			}
		})()`)
		p.inPage(false, `void (() => {
			const style = getComputedStyle(document.getElementById("frame"));
			window.seen = [];
			window.blank = 0;
			for (const type of ["transitionrun", "transitioncancel"]) addEventListener(type, () => seen.push(type));
			new MutationObserver(() => seen.push("mutation")).observe(document, { subtree: true, attributes: true, childList: true });
			(function look() { blank += style.opacity !== "1"; requestAnimationFrame(look); })();
		})()`)
		for range 50 {
			b.succeeds(p.try("screenshot", args{}))
		}
		if page, frame := p.inPage(false, "seen"), p.inPage(true, "seen"); page != "[]" || frame != "[]" {
			t.Errorf("%s: the page saw %s, the frame %s", host, page, frame)
		}
		// A slow computer may paint once in between.
		if blank := p.inPage(false, "blank"); blank != "0" && blank != "1" {
			t.Errorf("%s: the frame was painted blank %s times", host, blank)
		}
	}
}
