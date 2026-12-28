//go:build !windows

package setup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// printSecret starts the example for the fill command.
const printSecret = `printf %s "$SITE_PASSWORD"`

func makePrivate(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return os.Chmod(path, info.Mode().Perm()&0o700)
}

func isPrivate(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().Perm()&0o077 == 0
}

// keepOthersOut refuses a folder in which other users could swap the program that
// runs with administrator rights. Many systems give each user a group of their
// own, so a folder that a group can write to is fine.
func keepOthersOut(folder string) error {
	real, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return err
	}
	for _, path := range []string{real, filepath.Dir(real), filepath.Dir(folder)} {
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		owner := int(info.Sys().(*syscall.Stat_t).Uid)
		if owner != os.Geteuid() && owner != 0 || info.Mode().Perm()&0o002 != 0 {
			return fmt.Errorf("other users can change %s, so the program can't go there. Correct its owner and permissions first", path)
		}
	}
	return nil
}

// elevate runs the program at path with administrator rights.
func elevate(path string, args []string) error {
	command := exec.Command("sudo", append([]string{path}, args...)...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := command.Run(); err != nil {
		quoted := "sudo " + program.Quote(path)
		for _, arg := range args {
			quoted += " " + program.Quote(arg)
		}
		return fmt.Errorf("this step needs administrator rights (%w). Run it yourself, then try again:\n\n  %s\n", err, quoted)
	}
	return nil
}

func replaceProgram(from, to string, _ state.Dir) error { return os.Rename(from, to) }

func deleteProgram(path string) error { return os.Remove(path) }

func readAutostart(path string) ([]byte, error) { return os.ReadFile(path) }

func writeAutostart(path string, entry []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, entry, 0o644)
}

func removeAutostart(path string) error { return os.Remove(path) }
