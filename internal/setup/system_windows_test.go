package setup

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPrivate(t *testing.T) {
	folder := t.TempDir()
	file := filepath.Join(folder, "token")
	icacls := func(args ...string) {
		t.Helper()
		if output, err := exec.Command("icacls", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
	}
	icacls(folder, "/grant", "*S-1-1-0:(OI)(CI)R")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if isPrivate(folder) || isPrivate(file) {
		t.Error("everyone can read these")
	}
	for _, path := range []string{folder, file} {
		if err := makePrivate(path); err != nil {
			t.Fatal(err)
		}
		if !isPrivate(path) {
			t.Errorf("%s is not private", path)
		}
	}
	added := filepath.Join(folder, "log")
	if err := os.WriteFile(added, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if !isPrivate(added) {
		t.Error("a new file in a private folder is not private")
	}
	icacls(file, "/grant", "*S-1-5-32-545:R")
	if isPrivate(file) {
		t.Error("all users can read the file")
	}
}

func TestElevate(t *testing.T) {
	made := filepath.Join(t.TempDir(), "a b & 'c'")
	if err := elevate("cmd.exe", []string{"/d", "/c", "mkdir", made}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(made); err != nil {
		t.Error(err)
	}
	if err := elevate("cmd.exe", []string{"/d", "/c", "exit 3"}); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("got %v", err)
	}
}
