package setup

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/config"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

func TestDefaultConfig(t *testing.T) {
	load := func(contents []byte) config.Endpoint {
		dir := state.Dir(t.TempDir())
		for path, contents := range map[string][]byte{dir.Config(): contents, dir.Token(): []byte("00112233445566778899aabbccddeeff")} {
			if err := os.WriteFile(path, contents, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		settings, err := config.Load(dir)
		if err != nil {
			t.Fatal(err)
		}
		settings.AllowedOrigins = append([]string{}, settings.AllowedOrigins...)
		return settings
	}
	if written, builtIn := load(defaultConfig), load(nil); !reflect.DeepEqual(written, builtIn) {
		t.Errorf("setup writes %+v, but the defaults are %+v", written, builtIn)
	}
}

func TestSystemFilesAreOnlyOurs(t *testing.T) {
	folder := t.TempDir()
	other := filepath.Join(folder, "other.js")
	if err := os.WriteFile(other, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"other.js", "../other.js", "/etc/hosts", "agent-mcp-for-firefox/../other.js", "defaults/pref/other.js", `agent-mcp-for-firefox/..\..\other.js`} {
		if err := SystemFiles([]string{"--folder", folder, name}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if err := SystemFiles([]string{"--folder", folder, "."}); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(other); err != nil {
		t.Error(err)
	}
}
