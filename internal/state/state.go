// Package state locates the files this program keeps.
//
// Everything Firefox needs lives inside the chosen profile, because Snap and
// Flatpak builds of Firefox can't read the rest of the home folder.
package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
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
	// Program is the lasting copy of this program.
	Program Program `json:"program,omitzero"`
	// NextProgram is set while another copy takes the place of Program.
	NextProgram Program `json:"next_program,omitzero"`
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

// Hash returns the SHA-256 that the record keeps of a file.
func Hash(contents []byte) string {
	sum := sha256.Sum256(contents)
	return hex.EncodeToString(sum[:])
}

type Program struct {
	Path    string `json:"path"`
	Version string `json:"version"`
	Hash    string `json:"sha256"`
	// WasThere is true if setup found the same program there, so it is the user's.
	WasThere bool `json:"was_there,omitempty"`
}

func (r Record) Dir() Dir { return InProfile(r.Profile) }

var ErrNotSetUp = errors.New("not set up yet. Run this program's setup command first")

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
	if record.NextProgram.Hash != "" {
		if contents, err := os.ReadFile(record.NextProgram.Path); err == nil && Hash(contents) == record.NextProgram.Hash {
			record.Program = record.NextProgram
		}
		record.NextProgram = Program{}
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
	RemoveFolder(filepath.Dir(path)) // Fails if something else is in it.
	return nil
}

// RemoveFolder removes an empty folder, but not a link to one.
func RemoveFolder(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", path)
	}
	return os.Remove(path)
}
