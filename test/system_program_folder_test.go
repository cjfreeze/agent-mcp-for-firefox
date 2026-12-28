//go:build !linux

package test

import (
	"os"
	"path/filepath"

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
