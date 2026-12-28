//go:build !linux

package test

import (
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

// Here Firefox loads the script from its own folder, next to its own files.
var configFolder = programFolder

func configFiles() (map[string]string, error) {
	found := map[string]string{}
	for _, name := range []string{app.Name, app.Name + ".cfg", "defaults"} {
		if err := addFiles(found, filepath.Join(configFolder, name)); err != nil {
			return nil, err
		}
	}
	delete(found, filepath.Join(configFolder, "defaults/pref/channel-prefs.js")) // Firefox's own.
	return found, nil
}

// Uninstall knows one folder, so the script must leave the old one first.
func TestSetupWithAnotherFirefox(t *testing.T) {
	c := newComputer(t)
	c.setup()
	other := c.addFirefox("other", "Firefox", "162.0")
	c.refuses("run uninstall first", "setup", "--yes", "--firefox", other)

	// Once the old Firefox is gone, what the new one has already isn't setup's own.
	check(t, removeConfigFiles())
	check(t, exec.Command(program, "system-files", "--folder", other, "--write=true").Run())
	before := filesIn(c.files(), other)
	c.setup("--firefox", other)
	c.uninstall()
	if after := filesIn(c.files(), other); len(before) == 0 || !maps.Equal(before, after) {
		t.Errorf("of %d files, uninstall left %d", len(before), len(after))
	}
}

func configFolders() ([]string, error) { return pathsIn(configFolder, app.Name) }

func removeConfigFiles() error {
	files, err := configFiles()
	if err != nil {
		return err
	}
	for path := range files {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return os.RemoveAll(filepath.Join(configFolder, app.Name))
}
