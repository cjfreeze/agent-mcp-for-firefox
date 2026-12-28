package service

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/link"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

const token = "0123456789abcdef0123456789abcdef"

var linkKey = bytes.Repeat([]byte{7}, 32)

type fixture struct {
	*testing.T
	dir            state.Dir
	port, linkPort int
	service        *Service
	stopped        chan error
}

func start(t *testing.T, extra ...string) *fixture {
	t.Helper()
	port, linkPort := freePorts(t)
	f := &fixture{T: t, dir: state.InProfile(t.TempDir()), port: port, linkPort: linkPort, stopped: make(chan error, 1)}
	os.Mkdir(string(f.dir), 0o700)
	f.write(f.dir.Token(), token)
	f.write(f.dir.LinkKey(), hex.EncodeToString(linkKey))
	f.configure(extra...)
	f.service = New(f.dir)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { f.stopped <- f.service.Run(ctx) }()
	f.eventually("the service to listen", func() bool { return f.service.state().Listening != "" || len(f.stopped) > 0 })
	return f
}

func (f *fixture) write(path, text string) {
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		f.Fatal(err)
	}
}

// configure writes the config file. Later settings replace the usual ones.
func (f *fixture) configure(extra ...string) {
	settings := map[string]string{"port": fmt.Sprint(f.port), "link_port": fmt.Sprint(f.linkPort)}
	for _, line := range extra {
		key, value, _ := strings.Cut(line, "=")
		settings[key] = value
	}
	text := ""
	for key, value := range settings {
		text += key + " = " + value + "\n"
	}
	f.write(f.dir.Config(), text+"\n[example.com]\naccess = never\n")
}

func (f *fixture) eventually(what string, done func() bool) {
	f.Helper()
	for range 400 {
		if done() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	f.Fatalf("waited too long for %s; state %+v", what, f.service.state())
}

// freePorts returns two ports that differ. The system may offer the same one twice.
func freePorts(t *testing.T) (int, int) {
	first := freePort(t)
	for {
		if second := freePort(t); second != first {
			return first, second
		}
	}
}

func freePort(t *testing.T) int {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

type reply struct {
	status int
	header http.Header
	text   string
	Result struct {
		Content           []struct{ Text string }
		IsError           bool
		ResultType        string
		ProtocolVersion   string
		SupportedVersions []string
		Tools             []struct{ Name string }
	}
	Error struct{ Code int }
}

// post sends a tools/list request in the current protocol unless edit changes it.
func (f *fixture) post(body string, edit func(*http.Request)) reply {
	f.Helper()
	request, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/mcp", f.port), strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("MCP-Protocol-Version", currentVersion)
	request.Header.Set("Mcp-Method", "tools/list")
	if edit != nil {
		edit(request)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return reply{text: err.Error()}
	}
	defer response.Body.Close()
	text, _ := io.ReadAll(response.Body)
	r := reply{status: response.StatusCode, header: response.Header, text: string(text)}
	json.Unmarshal(text, &r)
	return r
}

func body(method, params string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":%q,"params":{%s"_meta":{"io.modelcontextprotocol/protocolVersion":%q,"io.modelcontextprotocol/clientCapabilities":{}}}}`,
		method, params, currentVersion)
}

func set(name, value string) func(*http.Request) {
	return func(r *http.Request) {
		if name == "Host" {
			r.Host = value
		} else {
			r.Header.Set(name, value)
		}
	}
}

func asCall(r *http.Request) {
	r.Header.Set("Mcp-Method", "tools/call")
	r.Header.Set("Mcp-Name", "list_tabs")
}

var list, call = body("tools/list", ""), body("tools/call", `"name":"list_tabs",`)

func TestWhoMayConnect(t *testing.T) {
	for _, required := range []string{"on", "off"} {
		f := start(t, "token_required="+required)
		unauthorized := http.StatusUnauthorized
		if required == "off" {
			unauthorized = http.StatusOK
		}
		for _, test := range []struct {
			name   string
			edit   func(*http.Request)
			status int
		}{
			{"right token", nil, 200},
			{"no token", func(r *http.Request) { r.Header.Del("Authorization") }, unauthorized},
			{"wrong token", set("Authorization", "Bearer "+strings.Repeat("0", 32)), unauthorized},
			{"foreign origin", set("Origin", "https://example.com"), 403},
			{"null origin", set("Origin", "null"), 403},
			{"localhost", set("Host", fmt.Sprintf("localhost:%d", f.port)), 200},
			{"foreign host", set("Host", fmt.Sprintf("example.com:%d", f.port)), 403},
			{"another address", set("Host", fmt.Sprintf("192.0.2.1:%d", f.port)), 403},
			{"wildcard host", set("Host", fmt.Sprintf("0.0.0.0:%d", f.port)), 403},
			{"another port", set("Host", "127.0.0.1:1"), 403},
			{"no port", set("Host", "127.0.0.1"), 403},
			{"form post", set("Content-Type", "text/plain"), 415},
			{"GET", func(r *http.Request) { r.Method = "GET"; r.Body, r.ContentLength = nil, 0 }, 405},
			{"other path", func(r *http.Request) { r.URL.Path = "/" }, 404},
		} {
			if got := f.post(list, test.edit); got.status != test.status {
				t.Errorf("token %s, %s: got %d, want %d: %s", required, test.name, got.status, test.status, got.text)
			}
		}
	}
}

func TestAllowedOrigin(t *testing.T) {
	f := start(t, "allowed_origins=https://one.example https://two.example")
	if got := f.post(list, set("Origin", "https://two.example")); got.status != 200 {
		t.Errorf("allowed origin: %d", got.status)
	}
	if got := f.post(list, set("Origin", "https://two.example.org")); got.status != 403 {
		t.Errorf("similar origin: %d", got.status)
	}
}

func TestMalformedRequests(t *testing.T) {
	f := start(t)
	for _, test := range []struct {
		body         string
		status, code int
	}{
		{"", 400, codeParse},
		{"{", 400, codeParse},
		{strings.Repeat("[", 100_000), 400, codeParse},
		{"[" + list + "]", 400, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":null,"method":"tools/list"}`, 400, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":1.5,"method":"tools/list"}`, 400, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":[]}`, 400, codeInvalidRequest},
		{`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`, 400, codeInvalidParams},
		{`"` + strings.Repeat("x", maxBody) + `"`, 413, 0},
	} {
		if got := f.post(test.body, nil); got.status != test.status || got.Error.Code != test.code {
			t.Errorf("%.60q: got %d %d: %s", test.body, got.status, got.Error.Code, got.text)
		}
	}
	if got := f.post(list, set("X-Large", strings.Repeat("x", 64<<10))); got.status != 431 {
		t.Errorf("large headers: %d", got.status)
	}
}

func TestCurrentProtocol(t *testing.T) {
	f := start(t)
	if got := f.post(list, nil); len(got.Result.Tools) == 0 || got.Result.ResultType != "complete" {
		t.Errorf("tools/list: %s", got.text)
	}
	if got := f.post(body("server/discover", ""), set("Mcp-Method", "server/discover")); len(got.Result.SupportedVersions) != 3 {
		t.Errorf("server/discover: %s", got.text)
	}
	for name, test := range map[string]struct {
		body         string
		edit         func(*http.Request)
		status, code int
	}{
		"missing version header": {list, func(r *http.Request) { r.Header.Del("MCP-Protocol-Version") }, 400, codeHeaderMismatch},
		"missing method header":  {list, func(r *http.Request) { r.Header.Del("Mcp-Method") }, 400, codeHeaderMismatch},
		"wrong name header":      {call, func(r *http.Request) { asCall(r); r.Header.Set("Mcp-Name", "click") }, 400, codeHeaderMismatch},
		"unknown version": {strings.Replace(list, currentVersion, "2099-01-01", 1),
			set("MCP-Protocol-Version", "2099-01-01"), 400, codeUnsupported},
		"unknown method": {body("ping", ""), set("Mcp-Method", "ping"), 404, codeUnknownMethod},
		"unknown tool": {body("tools/call", `"name":"fill",`),
			func(r *http.Request) { asCall(r); r.Header.Set("Mcp-Name", "=?base64?ZmlsbA==?=") }, 200, codeInvalidParams},
	} {
		if got := f.post(test.body, test.edit); got.status != test.status || got.Error.Code != test.code {
			t.Errorf("%s: got %d %d: %s", name, got.status, got.Error.Code, got.text)
		}
	}
}

func TestOlderProtocol(t *testing.T) {
	f := start(t)
	plain := func(version string) func(*http.Request) {
		return func(r *http.Request) {
			r.Header.Del("Mcp-Method")
			r.Header.Del("MCP-Protocol-Version")
			if version != "" {
				r.Header.Set("MCP-Protocol-Version", version)
			}
		}
	}
	initialize := `{"jsonrpc":"2.0","id":"a","method":"initialize","params":{"protocolVersion":%q,"capabilities":{},"clientInfo":{}}}`
	for asked, answered := range map[string]string{"2025-06-18": "2025-06-18", "2025-11-25": "2025-11-25", "2025-03-26": "2025-11-25"} {
		if got := f.post(fmt.Sprintf(initialize, asked), plain("")); got.Result.ProtocolVersion != answered {
			t.Errorf("initialize %s: %s", asked, got.text)
		}
	}
	if got := f.post(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, plain("2025-06-18")); got.status != 202 || got.text != "" {
		t.Errorf("notification: %d %q", got.status, got.text)
	}
	if got := f.post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, plain("2025-06-18")); len(got.Result.Tools) == 0 || got.Result.ResultType != "" {
		t.Errorf("tools/list: %s", got.text)
	}
	if got := f.post(`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, plain("")); got.Error.Code != codeUnsupported {
		t.Errorf("tools/list without a version: %s", got.text)
	}
}

// command sends one request as the command line does.
func (f *fixture) command(message map[string]any) (result Result) {
	f.Helper()
	conn, err := link.Dial(link.RoleCommand, uint16(f.linkPort), linkKey)
	if err != nil {
		f.Fatal(err)
	}
	defer conn.Close()
	conn.Write(message, link.MaxToFirefox)
	if err := conn.Read(&result, link.MaxFromFirefox); err != nil {
		f.Fatal(err)
	}
	return result
}

type fakeFirefox struct{ *link.Conn }

func (f *fixture) connect() fakeFirefox {
	f.Helper()
	conn, err := link.Dial(link.RoleFirefox, uint16(f.linkPort), linkKey)
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { conn.Close() })
	conn.Write(map[string]any{"type": "state", "enabled": true, "version": app.Version}, link.MaxFromFirefox)
	f.eventually("Firefox to connect", func() bool { return f.service.bridge.firefox().Enabled })
	return fakeFirefox{conn}
}

// next returns the next message of the given type.
func (f fakeFirefox) next(t *testing.T, kind string) map[string]any {
	t.Helper()
	f.SetReadDeadline(time.Now().Add(20 * time.Second))
	for {
		var message map[string]any
		if err := f.Read(&message, link.MaxToFirefox); err != nil {
			t.Fatalf("waiting for %s: %v", kind, err)
		}
		if message["type"] == kind {
			return message
		}
	}
}

func (f fakeFirefox) answer(id any, text string) {
	f.Write(map[string]any{"type": "result", "id": id, "content": []map[string]string{{"type": "text", "text": text}}}, link.MaxFromFirefox)
}

func TestCall(t *testing.T) {
	f := start(t)
	if got := f.post(call, asCall); !got.Result.IsError || !strings.Contains(got.text, "not running or not connected") {
		t.Errorf("without Firefox: %s", got.text)
	}

	firefox := f.connect()
	replies := make(chan reply, 1)
	go func() { replies <- f.post(call, asCall) }()
	message := firefox.next(t, "call")
	if message["tool"] != "list_tabs" {
		t.Errorf("got %v", message)
	}
	firefox.answer(message["id"], "<é日本語🦊>\t")
	if got := <-replies; got.Result.IsError || got.Result.Content[0].Text != "<é日本語🦊>\t" {
		t.Errorf("got %s", got.text)
	}

	go func() { replies <- f.post(call, asCall) }()
	firefox.next(t, "call")
	firefox.Close()
	if got := <-replies; !strings.Contains(got.text, "Unconfirmed") {
		t.Errorf("after losing Firefox: %s", got.text)
	}
}

func TestOldScriptIsRefused(t *testing.T) {
	f := start(t)
	firefox := f.connect()
	firefox.Write(map[string]any{"type": "state", "enabled": true, "version": "0.0.1"}, link.MaxFromFirefox)
	f.eventually("the old version", func() bool { return f.service.bridge.firefox().Version == "0.0.1" })
	if got := f.post(call, asCall); !strings.Contains(got.text, "restart Firefox") {
		t.Errorf("got %s", got.text)
	}
}

func TestSlowAnswerArrives(t *testing.T) {
	if testing.Short() {
		t.Skip("takes longer than the read limit")
	}
	t.Parallel()
	f := start(t)
	firefox := f.connect()
	replies := make(chan reply, 1)
	go func() { replies <- f.post(call, asCall) }()
	message := firefox.next(t, "call")
	time.Sleep(35 * time.Second)
	firefox.answer(message["id"], "late")
	if got := <-replies; got.Result.IsError || !strings.Contains(got.text, "late") {
		t.Errorf("got %s", got.text)
	}
}

func TestClosedRequestCancels(t *testing.T) {
	f := start(t)
	firefox := f.connect()
	ctx, cancel := context.WithCancel(context.Background())
	go f.post(call, func(r *http.Request) { asCall(r); *r = *r.WithContext(ctx) })
	message := firefox.next(t, "call")
	cancel()
	if got := firefox.next(t, "cancel"); got["id"] != message["id"] {
		t.Errorf("cancelled %v, not %v", got, message)
	}
}

func TestTooManyCalls(t *testing.T) {
	f := start(t)
	firefox := f.connect()
	for range maxCalls {
		go f.post(call, asCall)
	}
	for range maxCalls {
		firefox.next(t, "call")
	}
	if got := f.post(call, asCall); !strings.Contains(got.text, "Busy") {
		t.Errorf("got %s", got.text)
	}
}

func TestTokenChangeAppliesAtOnce(t *testing.T) {
	f := start(t)
	firefox := f.connect()
	replies := make(chan reply, 1)
	go func() { replies <- f.post(call, asCall) }()
	firefox.next(t, "call")
	f.write(f.dir.Token(), strings.Repeat("a", 32))
	firefox.next(t, "cancel")
	if got := <-replies; !got.Result.IsError {
		t.Errorf("the running call survived: %s", got.text)
	}
	if got := f.post(list, nil); got.status != 401 {
		t.Errorf("the old token still works: %d", got.status)
	}
	if got := f.post(list, set("Authorization", "Bearer "+strings.Repeat("a", 32))); got.status != 200 {
		t.Errorf("the new token doesn't work: %d", got.status)
	}
	f.configure("token_required=off")
	f.eventually("the token to be optional", func() bool { return f.post(list, set("Authorization", "")).status == 200 })
}

func TestPortChangeAppliesAtOnce(t *testing.T) {
	f := start(t)
	firefox := f.connect()
	replies := make(chan reply, 1)
	go func() { replies <- f.post(call, asCall) }()
	firefox.next(t, "call")

	old := f.port
	f.port = freePort(t)
	f.configure()
	<-replies
	for told := ""; !strings.HasSuffix(told, fmt.Sprintf(":%d", f.port)); {
		told, _ = firefox.next(t, "endpoint")["listening"].(string)
	}
	if got := f.post(list, nil); got.status != 200 {
		t.Errorf("the new port doesn't work: %s", got.text)
	}
	if conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", old)); err == nil {
		conn.Close()
		t.Error("the old port is still open")
	}
}

func TestTakenPort(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := taken.Addr().(*net.TCPAddr).Port

	f := start(t, fmt.Sprintf("port=%d", port))
	if err := <-f.stopped; err == nil || !strings.Contains(err.Error(), fmt.Sprintf("port %d", port)) || !strings.Contains(err.Error(), `"port"`) {
		t.Errorf("at startup: %v", err)
	}

	f = start(t)
	f.configure(fmt.Sprintf("port=%d", port))
	f.eventually("the error", func() bool { return strings.Contains(f.service.state().Error, fmt.Sprint(port)) })
	time.Sleep(2 * reloadTime)
	if got := f.post(list, nil); got.status != 200 {
		t.Errorf("the old port stopped working: %s", got.text)
	}
	if f.service.state().Error == "" {
		t.Error("the error disappeared")
	}
	f.configure()
	f.eventually("the error to clear", func() bool { return f.service.state().Error == "" })

	f.configure(fmt.Sprintf("port=%d", port))
	f.eventually("the error again", func() bool { return f.service.state().Error != "" })
	taken.Close()
	f.port = port
	f.eventually("the new port to open once it is free", func() bool {
		return f.post(list, nil).status == 200 && f.service.state().Error == ""
	})
}

func TestNarrowingNeverFallsBackToTheNetwork(t *testing.T) {
	f := start(t, "address=0.0.0.0")
	if warning := f.service.state().Warning; !strings.Contains(warning, "other computers") {
		t.Errorf("no warning: %q", warning)
	}
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := taken.Addr().(*net.TCPAddr).Port
	f.configure("address=127.0.0.1", fmt.Sprintf("port=%d", port))
	f.eventually("the error", func() bool { return f.service.state().Error != "" })
	if listening := f.service.state().Listening; listening != "" {
		t.Errorf("still listening on %s", listening)
	}
	taken.Close()
	f.port = port
	f.eventually("the address to open once it is free", func() bool { return f.post(list, nil).status == 200 })
}

func TestSamePortFromAllAddressesToLoopback(t *testing.T) {
	f := start(t, "address=0.0.0.0", "token_required=off")
	if warning := f.service.state().Warning; !strings.Contains(warning, "Anyone who can reach the port") {
		t.Errorf("no strong warning: %q", warning)
	}
	f.configure("address=127.0.0.1")
	f.eventually("the loopback address", func() bool {
		return strings.HasPrefix(f.service.state().Listening, "127.0.0.1:") && f.service.state().Warning == ""
	})
}

func TestUnreadableSettingsRefuseEverything(t *testing.T) {
	for _, test := range []struct {
		name  string
		spoil func(f *fixture)
		error string
	}{
		{"mistake", func(f *fixture) { f.configure("port=none") }, "port must be a number"},
		{"no settings", func(f *fixture) { os.Remove(f.dir.Config()) }, "config"},
		{"no token", func(f *fixture) { os.Remove(f.dir.Token()) }, "token"},
		{"short token", func(f *fixture) { f.write(f.dir.Token(), "short") }, "too short"},
		{"empty token", func(f *fixture) { f.write(f.dir.Token(), "") }, "too short"},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := start(t)
			firefox := f.connect()
			replies := make(chan reply, 1)
			go func() { replies <- f.post(call, asCall) }()
			firefox.next(t, "call")

			test.spoil(f)
			firefox.next(t, "cancel")
			if got := <-replies; !got.Result.IsError {
				t.Errorf("the running call survived: %s", got.text)
			}
			f.eventually("the error", func() bool { return strings.Contains(f.service.state().Error, test.error) })
			for _, header := range []string{"Bearer " + token, "Bearer ", "Bearer short", ""} {
				if got := f.post(list, set("Authorization", header)); got.status != 503 {
					t.Errorf("with %q: %d", header, got.status)
				}
			}
			if result := f.command(map[string]any{"type": "fill", "arguments": map[string]any{}}); !result.IsError || !strings.Contains(string(result.Content), "refused") {
				t.Errorf("fill: %s", result.Content)
			}

			f.write(f.dir.Token(), token)
			f.configure()
			f.eventually("the service to work again", func() bool { return f.post(list, nil).status == 200 })
			if problem := f.service.state().Error; problem != "" {
				t.Errorf("the error stayed: %s", problem)
			}
		})
	}
}

func TestStrangersCannotHoldEveryConnection(t *testing.T) {
	f := start(t)
	for _, headers := range []string{
		"Host: example.com",
		fmt.Sprintf("Host: 127.0.0.1:%d\r\nOrigin: https://example.com", f.port),
		fmt.Sprintf("Host: 127.0.0.1:%d", f.port),
	} {
		for range maxAgents {
			conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", f.port))
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			fmt.Fprintf(conn, "GET /mcp HTTP/1.1\r\n%s\r\n\r\n", headers)
			conn.SetReadDeadline(time.Now().Add(20 * time.Second))
			if _, err := io.Copy(io.Discard, conn); err != nil {
				t.Fatalf("%s: a refused connection stays open", headers)
			}
		}
	}
	if got := f.post(list, nil); got.status != 200 {
		t.Errorf("got %d: %s", got.status, got.text)
	}
}

// openSilently keeps connections open that never say anything, until the test ends.
func (f *fixture) openSilently(port, count int) {
	done := make(chan struct{})
	f.Cleanup(func() { close(done) })
	for range count {
		go func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
				if err != nil {
					// Without a pause, hundreds of attempts at once would hold up
					// the service, which runs in this process too.
					time.Sleep(100 * time.Millisecond)
					continue
				}
				conn.SetReadDeadline(time.Now().Add(5 * time.Second))
				io.Copy(io.Discard, conn)
				conn.Close()
			}
		}()
	}
	time.Sleep(time.Second)
}

func TestSilentConnectionsCannotLockOutAgents(t *testing.T) {
	most := 2 * maxHTTPNewcomers
	if runtime.GOOS != "linux" { // Others refuse or delay new connections once the service can't take more.
		most = maxHTTPNewcomers - maxAgents
	}
	for _, count := range []int{200, most} {
		f := start(t)
		f.openSilently(f.port, count)
		for range 5 {
			began := time.Now()
			got := f.post(list, func(r *http.Request) { r.Close = true })
			if took := time.Since(began); got.status != 200 || took > time.Second {
				t.Errorf("with %d silent connections, got %d after %v: %s", count, got.status, took, got.text)
			}
		}
	}
}

func TestTooManyAgents(t *testing.T) {
	f := start(t)
	http.DefaultClient.CloseIdleConnections()
	var agents []*http.Transport
	post := func(transport *http.Transport) int {
		request, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/mcp", f.port), nil)
		request.Header.Set("Authorization", "Bearer "+token)
		response, err := transport.RoundTrip(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		io.Copy(io.Discard, response.Body)
		return response.StatusCode
	}
	for range maxAgents {
		agents = append(agents, &http.Transport{})
		if status := post(agents[len(agents)-1]); status != http.StatusUnsupportedMediaType {
			t.Fatalf("got %d", status)
		}
	}
	another := &http.Transport{}
	if status := post(another); status != http.StatusServiceUnavailable {
		t.Errorf("one agent too many got %d", status)
	}
	if status := post(agents[0]); status != http.StatusUnsupportedMediaType {
		t.Errorf("an open connection got %d", status)
	}
	agents[0].CloseIdleConnections()
	f.eventually("a free place", func() bool { return post(another) == http.StatusUnsupportedMediaType })
	for _, agent := range append(agents, another) {
		agent.CloseIdleConnections()
	}
}

func TestSilentLinksCannotLockOutFirefox(t *testing.T) {
	f := start(t)
	first := f.connect()
	f.openSilently(f.linkPort, 3*maxLinkNewcomers)
	go f.post(call, asCall)
	first.next(t, "call") // An open connection stays.
	f.connect()
	for range 5 {
		f.command(map[string]any{"type": "status"})
	}
}

func TestCommand(t *testing.T) {
	f := start(t)
	firefox := f.connect()
	conn, err := link.Dial(link.RoleCommand, uint16(f.linkPort), linkKey)
	if err != nil {
		t.Fatal(err)
	}
	conn.Write(map[string]any{"type": "fill", "arguments": map[string]any{"value": "x"}}, link.MaxToFirefox)
	message := firefox.next(t, "fill")
	firefox.answer(message["id"], "Filled.")
	var result Result
	if err := conn.Read(&result, link.MaxFromFirefox); err != nil || !strings.Contains(string(result.Content), "Filled.") {
		t.Errorf("%v %s", err, result.Content)
	}

	conn, err = link.Dial(link.RoleCommand, uint16(f.linkPort), linkKey)
	if err != nil {
		t.Fatal(err)
	}
	conn.Write(map[string]any{"type": "call", "tool": "list_tabs"}, link.MaxToFirefox)
	if err := conn.Read(&result, link.MaxFromFirefox); err != io.EOF {
		t.Errorf("a command could send a tool call: %v", err)
	}
}
