package test

import (
	"os"
	"strings"
	"testing"
)

const watchOne = tabsModule + `
	const { pages } = ChromeUtils.importESModule("chrome://agent-mcp-for-firefox/content/pages.sys.mjs");
	const { closedFrame, siteOf } = ChromeUtils.importESModule("chrome://agent-mcp-for-firefox/content/permissions.sys.mjs");
	const [id, address] = args;
	const tab = tabs.find(id);
	const { linkedBrowser: { browsingContext: page, messageManager } } = tab;
	const add = "{ const { document } = content; document.body.appendChild(document.createElement('iframe')).src = '" + address + "'; }";
	const lines = [];
	for (let i = 0; i < 3; i++) {
		const others = new Set(page.children);
		const began = Date.now();
		const onRequest = (subject) => {
			const channel = subject.QueryInterface(Ci.nsIHttpChannel);
			lines.push(i + " " + (Date.now() - began) + " ms: request for " + channel.URI.spec + ", status " + channel.status.toString(16));
		};
		Services.obs.addObserver(onRequest, "http-on-modify-request");
		Services.obs.addObserver(onRequest, "http-on-stop-request");
		messageManager.loadFrameScript("data:," + encodeURIComponent(add), false);
		let last;
		for (let end = Date.now() + 8000; Date.now() < end; await new Promise((resolve) => Services.tm.dispatchToMainThread(resolve))) {
			const context = page.children.find((child) => !others.has(child));
			const frame = context?.currentWindowGlobal;
			const now = frame ? JSON.stringify({
				uri: frame.documentURI?.spec.slice(0, 60), initial: frame.isInitialDocument, uncommitted: frame.isUncommittedInitialDocument,
				loading: context.webProgress?.isLoadingDocument, site: String(siteOf(frame)), pid: frame.osPid,
				note: String(closedFrame(tab, frame, false)), global: frame.innerWindowId,
			}) : "no frame";
			if (now !== last) {
				lines.push(i + " " + (Date.now() - began) + " ms: " + now);
				last = now;
			}
		}
		Services.obs.removeObserver(onRequest, "http-on-modify-request");
		Services.obs.removeObserver(onRequest, "http-on-stop-request");
	}
	return JSON.stringify(lines);
`

func TestProbeFrames(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll+"\n[sub.two.test]\naccess = never")
	for _, address := range []string{s.url("sub.two.test", "/plain"), s.url("two.test", "/plain")} {
		p := b.page(s.url("one.test", "/other"))
		var lines []string
		b.decode(b.js(watchOne, p.tab, address), &lines)
		os.Stdout.WriteString("== " + address + "\n" + strings.Join(lines, "\n") + "\n")
	}
}
