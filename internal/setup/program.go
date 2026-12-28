package setup

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// isProgramInTheWay reports whether another program is where the copy goes.
func isProgramInTheWay(record state.Record) (bool, error) {
	copied := record.Program
	if isLink(copied.Path) {
		return true, nil
	}
	found, err := os.ReadFile(copied.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil || state.Hash(found) == copied.Hash && !copied.WasThere {
		return false, err
	}
	own, err := readSelf()
	return !bytes.Equal(found, own), err
}

// installProgram copies this program to where the record says.
func installProgram(record *state.Record) error {
	contents, err := readSelf()
	if err != nil {
		return err
	}
	old, path := record.Program, record.Program.Path
	installed := state.Program{Path: path, Version: app.Version, Hash: state.Hash(contents)}
	folder := filepath.Dir(path)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return err
	}
	if err := keepOthersOut(folder); err != nil {
		return err
	}
	if found, _ := os.ReadFile(path); bytes.Equal(found, contents) && !isLink(path) {
		installed.WasThere = old.WasThere || old.Hash != installed.Hash
		record.Program = installed
		if err := os.Chmod(path, 0o755); err != nil {
			return err
		}
		return record.Save()
	}
	staged, err := os.CreateTemp(folder, app.Name+"-*.new")
	if err != nil {
		return err
	}
	defer os.Remove(staged.Name())
	_, err = staged.Write(contents)
	if err := errors.Join(err, staged.Close(), os.Chmod(staged.Name(), 0o755)); err != nil {
		return err
	}
	record.NextProgram = installed // Setup may stop before or after the rename.
	if err := record.Save(); err != nil {
		return err
	}
	if err := replaceProgram(staged.Name(), path, record.Dir()); err != nil {
		record.NextProgram = state.Program{}
		return errors.Join(err, record.Save())
	}
	record.Program, record.NextProgram = installed, state.Program{}
	return record.Save()
}

// isLink reports whether the program itself is a link, whose target could
// disappear. Setup never makes one.
func isLink(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.Mode()&fs.ModeSymlink != 0
}

func readSelf() ([]byte, error) {
	path, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}
