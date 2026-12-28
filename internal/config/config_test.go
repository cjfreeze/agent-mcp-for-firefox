package config

import (
	"os"
	"strings"
	"testing"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

const token = "0123456789abcdef0123456789abcdef"

func load(t *testing.T, config, token string) (Endpoint, error) {
	t.Helper()
	dir := state.InProfile(t.TempDir())
	write(t, dir, config, token)
	return Load(dir)
}

func write(t *testing.T, dir state.Dir, config, token string) {
	t.Helper()
	for path, text := range map[string]string{dir.Config(): config, dir.Token(): token} {
		os.Mkdir(string(dir), 0o700)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDefaults(t *testing.T) {
	e, err := load(t, "", token+"\n")
	if err != nil || e.AddrPort().String() != "127.0.0.1:28417" || e.LinkPort != 28418 || !e.TokenRequired || e.Token != token {
		t.Errorf("got %+v, %v", e, err)
	}
}

func TestSettings(t *testing.T) {
	e, err := load(t, "# note\r\naddress = ::1\r\n port=1\nlink_port = 2\ntoken_required = off\n"+
		"allowed_origins = https://a.example https://b.example\nhuman_tabs = full\n[port.example]\nport = x\n", "")
	if err != nil || e.AddrPort().String() != "[::1]:1" || e.LinkPort != 2 || e.TokenRequired || len(e.AllowedOrigins) != 2 {
		t.Errorf("got %+v, %v", e, err)
	}
}

func TestMistakesAreNamed(t *testing.T) {
	for config, want := range map[string]string{
		"address = localhost":       "line 1: address must be an IP address",
		"\nport = 0":                "line 2: port must be a number",
		"port = 70000":              "port must be a number",
		"port = 28418":              "must differ",
		"token_required = false":    "token_required must be on or off",
		"port = 1\nport = 2":        "line 2: port is set twice",
		"address = 127.0.0.1 # why": "must be an IP address",
	} {
		if _, err := load(t, config, token); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", config, err)
		}
	}
	if _, err := load(t, "", "short"); err == nil {
		t.Error("accepted a short token")
	}
}
