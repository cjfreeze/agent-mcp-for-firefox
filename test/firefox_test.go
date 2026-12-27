// Package test runs the real program against a real Firefox.
//
// Set FIREFOX to the path of a Firefox that isn't your own. The tests install
// into /etc/firefox, which must be writable and empty. Set HEADED=1 to watch.
package test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

const (
	configFolder = "/etc/firefox"
	token        = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"
	linkKey      = "ffeeddccbbaa99887766554433221100ffeeddccbbaa99887766554433221100"
)

var (
	firefoxPath = os.Getenv("FIREFOX")
	program     string
)

func TestMain(m *testing.M) {
	if firefoxPath == "" {
		fmt.Println("Skipping: FIREFOX is not set.")
		return
	}
	os.Exit(func() int {
		folder, err := os.MkdirTemp("", "")
		if err == nil {
			defer os.RemoveAll(folder)
			program = filepath.Join(folder, app.Name)
			err = install()
		}
		if err == nil {
			build := exec.Command("go", "build", "-o", program, "..")
			build.Stderr = os.Stderr
			err = build.Run()
		}
		if err != nil {
			fmt.Println(err)
			return 1
		}
		return m.Run()
	}())
}

func install() error {
	files := firefox.Files()
	err := filepath.WalkDir(configFolder, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		name, _ := filepath.Rel(configFolder, path)
		if _, ours := files[name]; !ours {
			return fmt.Errorf("%s is not from these tests. Use a machine without its own Firefox configuration", path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	for name, contents := range files {
		path := filepath.Join(configFolder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, contents, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// browser is a running Firefox with the service next to it.
type browser struct {
	*testing.T
	profile  string
	token    string
	dir      state.Dir
	port     int
	linkPort int
	settings string
	// configHome is where the program finds its own record.
	configHome string
	firefox    *exec.Cmd
	user       *marionette
	output     lockedBuffer
	// traffic holds everything agents sent and got, and what fill printed.
	traffic lockedBuffer
}

// start runs everything in a new profile. settings is added to the config file.
func start(t *testing.T, settings string) *browser {
	t.Helper()
	profile := t.TempDir()
	port, linkPort := freePorts(t)
	b := &browser{T: t, profile: profile, token: token, dir: state.InProfile(profile), port: port, linkPort: linkPort}
	check(t, os.Mkdir(string(b.dir), 0o700))
	b.write(b.dir.Token(), token)
	b.write(b.dir.LinkKey(), linkKey)
	b.configure(settings)
	b.write(filepath.Join(profile, "user.js"), preferences)

	b.configHome = t.TempDir()
	record, _ := json.Marshal(state.Record{Profile: profile})
	check(t, os.Mkdir(filepath.Join(b.configHome, app.Name), 0o700))
	b.write(filepath.Join(b.configHome, app.Name, "setup.json"), string(record))
	service := exec.Command(program, "serve")
	service.Env = append(os.Environ(), "XDG_CONFIG_HOME="+b.configHome)
	service.Stdout, service.Stderr = &b.output, &b.output
	check(t, service.Start())
	t.Cleanup(func() { service.Process.Kill(); service.Wait() })

	t.Cleanup(func() {
		b.stopFirefox()
		if t.Failed() {
			t.Logf("output:\n%s", b.output.String())
		}
	})
	b.startFirefox()
	b.waitUntilConnected()
	return b
}

const preferences = `
user_pref("marionette.port", 0);
user_pref("app.update.disabledForTesting", true);
user_pref("browser.aboutwelcome.enabled", false);
user_pref("termsofuse.bypassNotification", true);
user_pref("browser.shell.checkDefaultBrowser", false);
user_pref("browser.startup.homepage_override.mstone", "ignore");
user_pref("browser.startup.page", 0);
user_pref("datareporting.policy.dataSubmissionEnabled", false);
user_pref("network.dns.localDomains", "one.test,two.test,sub.two.test,challenges.cloudflare.com");
user_pref("network.stricttransportsecurity.preloadlist", false);
user_pref("remote.prefs.recommended", false);
`

func (b *browser) startFirefox() {
	b.Helper()
	b.firefox = exec.Command(firefoxPath, "--no-remote", "--marionette", "--profile", b.profile)
	if os.Getenv("HEADED") == "" {
		b.firefox.Args = append(b.firefox.Args, "--headless")
	}
	// Without a usable libsecret, Firefox keeps the key for cards in the profile
	// and not in the keyring of whoever runs the tests.
	libraries := b.TempDir()
	b.write(filepath.Join(libraries, "libsecret-1.so.0"), "")
	b.firefox.Env = append(os.Environ(), "MOZ_REMOTE_ALLOW_SYSTEM_ACCESS=1", "LD_LIBRARY_PATH="+libraries)
	b.firefox.Stdout, b.firefox.Stderr = &b.output, &b.output
	b.firefox.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	check(b, b.firefox.Start())
	b.eventually("Firefox to start", func() bool {
		port, err := os.ReadFile(filepath.Join(b.profile, "MarionetteActivePort"))
		if err == nil {
			b.user, err = connectMarionette(string(port))
		}
		return err == nil
	})
}

func (b *browser) waitUntilConnected() {
	b.Helper()
	b.eventually("Firefox to connect", func() bool { return !strings.Contains(b.call("list_tabs", nil).text, "not connected") })
}

func (b *browser) stopFirefox() {
	if b.firefox.Process == nil {
		return
	}
	if b.user != nil {
		b.user.conn.Close()
	}
	syscall.Kill(-b.firefox.Process.Pid, syscall.SIGKILL)
	b.firefox.Wait()
	os.Remove(filepath.Join(b.profile, "MarionetteActivePort"))
}

// configure replaces the config file, as the user could at any time.
func (b *browser) configure(settings string) {
	b.settings = settings
	update := b.dir.Config() + ".test"
	b.write(update, fmt.Sprintf("port = %d\nlink_port = %d\n%s\n", b.port, b.linkPort, settings))
	check(b, os.Rename(update, b.dir.Config())) // Nobody may read half a file.
}

func (b *browser) write(path, text string) {
	b.Helper()
	check(b, os.WriteFile(path, []byte(text), 0o600))
}

func (b *browser) read(path string) string {
	b.Helper()
	text, err := os.ReadFile(path)
	check(b, err)
	return string(text)
}

func (b *browser) decode(text string, value any) {
	b.Helper()
	if err := json.Unmarshal([]byte(text), value); err != nil {
		b.Fatalf("%v in %q", err, text)
	}
}

// js runs code in Firefox's own window and returns its JSON result.
func (b *browser) js(code string, args ...any) string {
	b.Helper()
	var result any
	check(b, b.user.run(code, &result, args...))
	if text, ok := result.(string); ok {
		return text
	}
	text, _ := json.Marshal(result)
	return string(text)
}

func (b *browser) eventually(what string, done func() bool) {
	b.Helper()
	for range 200 {
		if done() {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	b.Fatalf("waited too long for %s", what)
}

type result struct {
	text    string
	image   []byte
	isError bool
}

// call uses a tool over HTTP, as an agent does.
func (b *browser) call(tool string, args map[string]any) result {
	if args == nil {
		args = map[string]any{}
	}
	body, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": tool, "arguments": args},
	})
	request, _ := http.NewRequest("POST", fmt.Sprintf("http://127.0.0.1:%d/mcp", b.port), bytes.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("MCP-Protocol-Version", "2025-11-25")
	request.Header.Set("Authorization", "Bearer "+b.token)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return result{text: "not connected: " + err.Error(), isError: true}
	}
	defer response.Body.Close()
	text, _ := io.ReadAll(response.Body)
	b.traffic.Write(body)
	b.traffic.Write(text)
	var answer struct {
		Result struct {
			Content []struct {
				Text string
				Data []byte
			}
			IsError bool
		}
	}
	if json.Unmarshal(text, &answer) != nil || len(answer.Result.Content) == 0 {
		return result{text: string(text), isError: true}
	}
	r := result{isError: answer.Result.IsError}
	parts := []string{}
	for _, item := range answer.Result.Content {
		if item.Data != nil {
			r.image = item.Data
		} else {
			parts = append(parts, item.Text)
		}
	}
	r.text = strings.Join(parts, "\n")
	return r
}

// later makes a call in the background.
func (b *browser) later(tool string, args map[string]any) <-chan result {
	done := make(chan result, 1)
	go func() { done <- b.call(tool, args) }()
	return done
}

func (b *browser) succeeds(r result) string {
	b.Helper()
	if r.isError {
		b.Fatalf("unexpected error: %s", r.text)
	}
	return r.text
}

func (b *browser) fails(r result, reason string) {
	b.Helper()
	if !r.isError || !strings.Contains(r.text, reason) {
		b.Fatalf("got %q, want an error that contains %q", r.text, reason)
	}
}

func check(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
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
	check(t, err)
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}
