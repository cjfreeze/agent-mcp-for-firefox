//go:build !windows

package program

import (
	"os"
	"strings"
	"syscall"
)

// run replaces this program with another one. It returns only if that fails.
func run(path string, args []string) error {
	return syscall.Exec(path, append([]string{path}, args...), os.Environ())
}

// IsElevated reports whether the user ran this program with sudo.
func IsElevated() bool { return os.Geteuid() == 0 && os.Getenv("SUDO_USER") != "" }

// Invoke is what to type in a shell to run the program at path.
func Invoke(path string) string { return Quote(path) }

// Quote prepares text for a shell.
func Quote(text string) string {
	safe := func(r rune) bool {
		return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=", r)
	}
	if strings.IndexFunc(text, func(r rune) bool { return !safe(r) }) < 0 {
		return text
	}
	return "'" + strings.ReplaceAll(text, "'", `'\''`) + "'"
}
