package test

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buffer.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buffer.String()
}

// sites serves the same test pages as one.test, two.test and sub.two.test.
type sites struct {
	port     string
	mu       sync.Mutex
	requests []string
}

func startSites(t *testing.T) *sites {
	s := &sites{}
	mux := http.NewServeMux()
	for path, page := range pages {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, "<!doctype html>", strings.NewReplacer("PORT", s.port, "QUERY", r.URL.RawQuery).Replace(page))
		})
	}
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, r.URL.Query().Get("to"), http.StatusFound)
	})
	mux.HandleFunc("/slow", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	mux.HandleFunc("/frame", func(w http.ResponseWriter, r *http.Request) {
		_, source, _ := strings.Cut(r.URL.RawQuery, "src=")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><title>Frame</title><iframe src="%s"></iframe>`, html.EscapeString(source))
	})
	for path, body := range data {
		mux.HandleFunc(path, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Set-Cookie", "session=cookie-secret")
			w.Header().Set("X-Auth-Token", "header-secret")
			w.Header().Set("X-Other", "kept")
			if strings.HasSuffix(path, ".gz") {
				w.Header().Set("Content-Encoding", "gzip")
				zipped := gzip.NewWriter(w)
				defer zipped.Close()
				zipped.Write(body)
				return
			}
			w.Write(body)
		})
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.requests = append(s.requests, r.Host[:strings.Index(r.Host, ":")]+r.URL.Path)
		s.mu.Unlock()
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	address, _ := url.Parse(server.URL)
	s.port = address.Port()
	return s
}

func (s *sites) url(host, path string) string { return "http://" + host + ":" + s.port + path }

// saw reports whether a request reached the server.
func (s *sites) saw(request string) bool {
	return s.count(request) > 0
}

func (s *sites) count(request string) (n int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.requests {
		if r == request {
			n++
		}
	}
	return n
}

const unusual = "é 日本語 😀 \t."

// data is served with headers that the agent must not see.
var data = map[string][]byte{
	"/data/text":    []byte(unusual),
	"/data/text.gz": []byte(unusual),
	"/data/bytes":   {0, 255, 254, 13, 10, 128, 0},
	"/data/big":     bytes.Repeat([]byte("0123456789"), 150_000),
}

var pages = map[string]string{
	"/plain":  `<title>Plain</title><p>Hello`,
	"/other":  `<title>Other</title><p>Other`,
	"/framed": `<title>Framed</title><p>Framed`,
	"/moved":  `<title>Moved</title><script>location = "/other"</script>`,
	"/controls": `<title>Controls</title>
		<script>
			var log = [];
			const note = ({ type, isTrusted, target }) => { log.push(type + " " + isTrusted + " " + target.id); };
			for (const type of ["click", "keydown", "contextmenu"]) addEventListener(type, note);
		</script>
		<style>.cover { position: absolute; inset: 0; } [hidden] { display: none; }</style>
		<h1>Heading</h1>
		<p>Some <b>bold</b> text <span hidden>secret</span></p>
		<button id="plain">Press</button>
		<div style="position: relative; width: 200px"><button id="covered">Below</button><div class="cover" id="cover">In front</div></div>
		<div style="width: 6em"><a id="wrapped" href="#wrapped">Some long wrapped link</a></div>
		<button id="gone" onclick="this.outerHTML = this.outerHTML">Replace me</button>
		<label><input type="checkbox" id="box" style="display: none">Hidden box</label>
		<a href="/other" id="link">Go on</a>
		<svg width="60" height="20"><a href="/drawn"><text y="15">Drawn</text></a></svg>
		<a href="/other" target="_blank" id="blank">Tab</a>
		<button id="window" onclick="open('/other', '', 'width=300,height=200')">Window</button>
		<button id="ask" onclick="this.textContent = prompt('Your name?')">Ask</button>
		<button id="off" disabled>Disabled</button>
		<input id="field" aria-label="Field" value="old">
		<textarea id="area" aria-label="Area"></textarea>
		<div id="rich" contenteditable aria-label="Rich"></div>
		<input id="upper" aria-label="Upper" oninput="this.value = this.value.toUpperCase()">
		<input id="date" type="date" aria-label="Date">
		<input id="password" type="password" aria-label="Password" value="hunter2">
		<input id="card" autocomplete="cc-number" aria-label="Card" value="4111 card">
		<input type="number" autocomplete="cc-csc" aria-label="Code" value="73700073">
		<input type="number" aria-label="Count" value="42">
		<x-shadow></x-shadow>
		<script>
			document.querySelector("x-shadow").attachShadow({ mode: "closed" }).innerHTML = "<button id=inner>Shadow</button>";
		</script>
		<div style="height: 3000px"></div>
		<button id="low">Far down</button>`,
	"/login": `<title>Login</title>
		<form id="signup"><input aria-label="New name" autocomplete="username"><input type="password" aria-label="New password" autocomplete="new-password"></form>
		<form id="login" onsubmit="document.title = 'Submitted'">
			<input id="name" name="username" aria-label="Name"><input id="password" type="password" name="password" aria-label="Password">
			<input id="code" aria-label="Code"><input id="locked" aria-label="Locked" readonly><button>Log in</button>
		</form>
		<input id="upper" aria-label="Upper" oninput="this.value = this.value.toUpperCase()">
		<input id="empty" aria-label="Emptied" oninput="this.value = ''">
		<div contenteditable aria-label="Rich"></div>`,
	"/pay": `<title>Pay</title>
		<form onsubmit="document.title = 'Submitted'">
			<input id="owner" autocomplete="cc-name" aria-label="Owner"><input id="number" autocomplete="cc-number" aria-label="Number">
			<select id="month" autocomplete="cc-exp-month" aria-label="Month"><option value="">Month</option>
				<option value="1">01</option><option value="2">02</option><option value="3">03</option><option value="4">04</option></select>
			<input id="year" autocomplete="cc-exp-year" aria-label="Year"><input id="csc" autocomplete="cc-csc" aria-label="Security code">
			<button>Pay</button>
		</form>`,
	"/form": `<title>Form</title>
		<script>
			var log = [];
			const note = ({ type, isTrusted, target, key, code, keyCode }) => {
				log.push([type, isTrusted, ...(type === "keydown" ? [key, code, keyCode] : [target.id])].join(" "));
			};
			for (const type of ["keydown", "input", "change", "cancel"]) addEventListener(type, note, true);
		</script>
		<select id="one" aria-label="One"><option value="a">First</option><option value="b">Second  one</option>
			<option value="c">Same</option><option value="d">Same</option><option disabled>Closed</option></select>
		<select id="many" multiple aria-label="Many"><option>Red</option><option>Green</option><option>Blue</option></select>
		<input type="file" id="file" aria-label="File">
		<input type="file" id="hidden" hidden><button id="attach" onclick="document.getElementById('hidden').click()">Attach</button>
		<input type="file" id="several" multiple aria-label="Several">
		<input type="color" id="color" aria-label="Color">
		<input type="date" id="date" aria-label="Date"><button onclick="document.getElementById('date').showPicker()">Calendar</button>
		<form action="/other"><input id="first" aria-label="First"><input id="second" aria-label="Second"><button>Send</button></form>
		<div id="box" style="overflow: auto; width: 200px; height: 100px"><div style="height: 1000px; width: 1000px">
			<button>In the box</button></div></div>
		<div style="height: 3000px"></div><button id="low" onclick="setTimeout(() => {
			document.body.append('It is done'); this.remove(); }, 1200)">Later</button>`,
	"/drawing": `<title>Drawing</title><style>body { margin: 0 } div, iframe { position: absolute; border: 0 }</style>
		<div style="left: 0; top: 0; width: 100px; height: 100px; background: #f00"></div>
		<div role="img" aria-label="Blue" style="left: 100px; top: 1500px; width: 50px; height: 40px; background: #00f"></div>
		<div role="img" aria-label="Huge" style="left: 0; top: 2000px; width: 4000px; height: 1000px; background: #0f0"></div>
		<iframe src="http://two.test:PORT/green" style="left: 200px; top: 0; width: 100px; height: 100px"></iframe>`,
	"/green":  `<title>Green</title><body style="background: #0f0">`,
	"/number": `<title>Number</title><input id="number" autocomplete="cc-number" aria-label="Number">`,
	"/long": `<title>Long</title><script>
		for (let i = 1; i <= 3000; i++) document.write("<button>Button number " + i + "</button><p>Paragraph number " + i + "</p>");
	</script>`,
	// Tries to open /stolen through the server, in every way a page can post.
	"/attack": `<title>Attacking</title><script type="module">
		const port = new URLSearchParams(location.search).get("port");
		const body = JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call",
			params: { name: "open_tab", arguments: { address: location.origin + "/stolen" } } });
		const version = { "MCP-Protocol-Version": "2025-11-25" };
		let answers = 0;
		for (const host of ["127.0.0.1", "localhost"]) {
			for (const options of [
				{ body },
				{ body, mode: "no-cors" },
				{ body, mode: "no-cors", headers: { "Content-Type": "text/plain" } },
				{ body, headers: { "Content-Type": "application/json", ...version } },
				{ body, headers: { "Content-Type": "application/json", Authorization: "Bearer x", ...version } },
			]) {
				try {
					const response = await fetch("http://" + host + ":" + port + "/mcp", { method: "POST", ...options });
					answers += response.type !== "opaque";
				} catch {}
			}
		}
		document.title = answers ? answers + " answers" : "Nothing worked";
	</script>`,
}
