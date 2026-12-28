// Package program deals with the lasting copy of this program. npx and uvx run
// it from a cache that can disappear, so setup makes a copy, and from then on
// everything uses that one.
package program

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strconv"
	"strings"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// HandOver runs the copy instead of this program. It returns if this is the
// copy, or if something is wrong with the copy.
func HandOver() {
	if IsElevated() {
		return // A program in the user's folders must not get administrator rights.
	}
	if _, err := os.Executable(); err != nil {
		return // This might be the copy.
	}
	record, err := state.Load()
	if err != nil || IsCopy(record.Program.Path) || Check(record.Program) != nil {
		return
	}
	installed := record.Program
	if installed.Version != app.Version {
		fmt.Fprintf(os.Stderr, "This is version %s, but version %s is installed and answers: %s\n", app.Version, installed.Version, installed.Path)
	}
	err = run(installed.Path, os.Args[1:])
	fmt.Fprintf(os.Stderr, "%s can't start (%v). Version %s answers instead\n", installed.Path, err, app.Version)
}

// Check says what is wrong with the copy, if anything is.
func Check(copied state.Program) error {
	contents, err := os.ReadFile(copied.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s is missing", copied.Path)
	}
	if err != nil {
		return err
	}
	if state.Hash(contents) != copied.Hash {
		return fmt.Errorf("%s was changed since setup", copied.Path)
	}
	if _, err := exec.LookPath(copied.Path); err != nil {
		return fmt.Errorf("%s isn't executable", copied.Path)
	}
	return nil
}

// IsCopy reports whether this program is the one at path.
func IsCopy(path string) bool {
	self, err := os.Executable()
	if err != nil {
		return false
	}
	one, err := os.Stat(self)
	if err != nil {
		return false
	}
	other, err := os.Stat(path)
	return err == nil && os.SameFile(one, other)
}

// Command is what to type to run this program again. Only the copy knows a
// path that lasts.
func Command() string {
	if record, err := state.Load(); err == nil && record.Program.Path != "" && IsCopy(record.Program.Path) {
		return Invoke(record.Program.Path)
	}
	return app.Name
}

// IsOlder compares versions such as 0.9.0 and 0.10.0.
func IsOlder(version, other string) bool {
	parts, others := strings.Split(version, "."), strings.Split(other, ".")
	for i := range min(len(parts), len(others)) {
		a, _ := strconv.Atoi(parts[i])
		b, _ := strconv.Atoi(others[i])
		if a != b {
			return a < b
		}
	}
	return false
}
