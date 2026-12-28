package config

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

func TestFileThatIsLockedForAMoment(t *testing.T) {
	dir := state.InProfile(t.TempDir())
	write(t, dir, "port = 1\n", token)
	for _, path := range []string{dir.Config(), dir.Token()} {
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			t.Fatal(err)
		}
		lock, err := windows.CreateFile(name, windows.GENERIC_READ, 0, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		time.AfterFunc(3*readInterval, func() { windows.CloseHandle(lock) })
		if e, err := Load(dir); err != nil || e.Port != 1 || e.Token != token {
			t.Errorf("%s: got %+v, %v", path, e, err)
		}
	}
}
