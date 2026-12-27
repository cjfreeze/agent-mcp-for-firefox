// Package state locates the files this program keeps.
//
// Everything Firefox needs lives inside the chosen profile, because Snap and
// Flatpak builds of Firefox can't read the rest of the home folder.
package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"agent-mcp-for-firefox/internal/app"
)

// Dir is the program's folder inside a Firefox profile.
type Dir string

func InProfile(profile string) Dir { return Dir(filepath.Join(profile, app.Name)) }

func (d Dir) Config() string  { return filepath.Join(string(d), "config") }
func (d Dir) Token() string   { return filepath.Join(string(d), "token") }
func (d Dir) LinkKey() string { return filepath.Join(string(d), "link-key") }
func (d Dir) Log() string     { return filepath.Join(string(d), "log") }

// Record is what setup chose and wrote. Uninstall removes only what is in it.
type Record struct {
	Profile string `json:"profile"`
	// Previous is set while Dir moves here from another profile.
	Previous string `json:"previous,omitempty"`
	Firefox  string `json:"firefox"`
	// Files and Folders are the ones setup created in Firefox's configuration
	// folder, relative to it. Files maps each name to its SHA-256.
	Files   map[string]string `json:"files,omitempty"`
	Folders []string          `json:"folders,omitempty"`
	// ProfileFiles are the ones setup created in Dir, also with their SHA-256.
	// It is empty for the log, which always changes.
	ProfileFiles map[string]string `json:"profile_files,omitempty"`
	// Autostart is the SHA-256 of the file that starts the service at login.
	Autostart string `json:"autostart,omitempty"`
}

func (r Record) Dir() Dir { return InProfile(r.Profile) }

var ErrNotSetUp = fmt.Errorf("not set up yet. Run: %s setup", app.Name)

func RecordPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, app.Name, "setup.json"), nil
}

func Load() (Record, error) {
	var record Record
	path, err := RecordPath()
	if err != nil {
		return record, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return record, ErrNotSetUp
	}
	if err != nil {
		return record, err
	}
	if err := json.Unmarshal(data, &record); err != nil {
		return record, fmt.Errorf("%s is damaged (%w). Delete it and run setup again", path, err)
	}
	if record.Profile == "" {
		return record, ErrNotSetUp
	}
	if record.Previous != "" {
		if _, err := os.Stat(string(InProfile(record.Previous))); err == nil {
			record.Profile = record.Previous // The move did not happen.
		}
		record.Previous = ""
	}
	return record, nil
}

func (r Record) Save() error {
	path, err := RecordPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// Forget removes the record.
func Forget() error {
	path, err := RecordPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil {
		return err
	}
	os.Remove(filepath.Dir(path)) // Fails if something else is in it.
	return nil
}
