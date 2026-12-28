package test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

const (
	programSuffix = ".exe"
	accelerator   = "ctrl"
)

var programFolder = filepath.Dir(firefoxPath)

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

// checkAccount protects the user's own installation: there is one list of
// programs that start at login, and the tests change it.
func checkAccount() error {
	key, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	entry, _, err := key.GetStringValue(app.Name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf(`HKEY_CURRENT_USER\%s\%s is already there: %s. Use an account without this program`, runKey, app.Name, entry)
}

func configHome(home string) string { return filepath.Join(home, "Roaming") }

func profilesIn(home string) string { return filepath.Join(configHome(home), `Mozilla\Firefox`) }

func programIn(home string) string { return filepath.Join(home, "Local", app.Name, app.Name+".exe") }

func homeVariables(home string) []string {
	return []string{"APPDATA=" + configHome(home), "LOCALAPPDATA=" + filepath.Join(home, "Local")}
}

// prepare keeps the process that was started, so that kill can find the others.
func (b *browser) prepare(firefox *exec.Cmd) {
	firefox.Args = append(firefox.Args, "--wait-for-browser", "--no-deelevate")
	firefox.WaitDelay = 5 * time.Second
}

func kill(firefox *exec.Cmd) {
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(firefox.Process.Pid)).Run()
}

func checkPrivate(t *testing.T, path string) {
	t.Helper()
	output, err := exec.Command("icacls", path, "/findsid", "*S-1-1-0").CombinedOutput()
	if err != nil || strings.Contains(string(output), "SID Found") {
		t.Errorf("everyone can read %s: %v\n%s", path, err, output)
	}
}

func (c *computer) addPrograms() {}

// Windows doesn't replace a file that another program has open.
func TestSettingsAreSavedOnceTheFileIsFree(t *testing.T) {
	b := start(t, allowAll)
	file, err := os.Open(b.dir.Config())
	check(t, err)
	time.AfterFunc(500*time.Millisecond, func() { file.Close() })
	b.clickButton()
	b.savesOff()
}

func TestAutostart(t *testing.T) {
	c := newComputer(t)
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE|registry.SET_VALUE)
	check(t, err)
	defer key.Close()
	defer key.DeleteValue(app.Name)
	c.setup()
	entry, _, err := key.GetStringValue(app.Name)
	if err != nil || entry != `"`+c.copied()+`" serve` {
		t.Errorf("Windows starts %q, %v", entry, err)
	}
	first := c.serviceProcess()
	c.setup()
	if second := c.serviceProcess(); first == "" || second == "" || second == first {
		t.Errorf("the second setup didn't restart the service: %q, then %q", first, second)
	}
	c.uninstall()
	if entry, _, err := key.GetStringValue(app.Name); err != registry.ErrNotExist {
		t.Errorf("after uninstall, Windows starts %q, %v", entry, err)
	}
	if left := c.serviceProcess(); left != "" {
		t.Errorf("the service still runs: %s", left)
	}

	check(t, key.SetStringValue(app.Name, entry))
	c.setup()
	if output := c.uninstall(); !strings.Contains(output, "turns off the service. ") || !strings.Contains(output, app.Name+" stays") {
		t.Errorf("uninstall printed:\n%s", output)
	}
	if kept, _, err := key.GetStringValue(app.Name); kept != entry {
		t.Errorf("uninstall left %q, %v", kept, err)
	}
	if left := c.serviceProcess(); left != "" {
		t.Errorf("the service still runs: %s", left)
	}
	check(t, key.SetStringValue(app.Name, "mine.exe"))
	c.refuses(app.Name, "setup", "--yes", "--firefox", firefoxPath)
	if kept, _, err := key.GetStringValue(app.Name); kept != "mine.exe" {
		t.Errorf("setup changed another program's entry to %q, %v", kept, err)
	}
}

// Windows neither replaces nor deletes a program that is running.
func TestCopyThatIsRunning(t *testing.T) {
	c := newComputer(t)
	cached := filepath.Join(c.home, "cache.exe")
	contents, err := os.ReadFile(program)
	check(t, err)
	runCached := func(args ...string) string {
		t.Helper()
		output, err := c.command(cached, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, output)
		}
		return string(output)
	}
	c.write(cached, string(contents), 0o755)
	if output := runCached("setup", "--yes", "--firefox", firefoxPath); !strings.Contains(output, "$env:SITE_PASSWORD | & '"+c.copied()+"' fill --tab TAB") {
		t.Errorf("setup printed:\n%s", output)
	}
	first := c.serviceProcess()

	// Bytes at the end change the hash, and nothing else.
	changed := string(contents) + "more"
	c.soon(func() error { return os.WriteFile(cached, []byte(changed), 0o755) })
	runCached("setup", "--yes")
	c.kept(c.copied(), changed)
	if second := c.serviceProcess(); second == "" || second == first {
		t.Errorf("setup didn't restart the service: %q, then %q", first, second)
	}
	c.soon(func() error { return os.Remove(cached) })

	// This program runs the copy, and ends with its exit code.
	if detail := c.status().detail("Program"); detail != app.Version+", "+c.copied() {
		t.Errorf("status says %q", detail)
	}
	if output := c.uninstall(); !strings.Contains(output, c.copied()+" was moved to ") {
		t.Errorf("uninstall printed:\n%s", output)
	}
	if _, err := os.Stat(filepath.Dir(c.copied())); err == nil {
		t.Error("uninstall left the copy")
	}
}

// soon repeats what fails as long as a virus scanner reads the program that just ended.
func (c *computer) soon(do func() error) {
	c.Helper()
	err := do()
	for range 100 {
		if err == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
		err = do()
	}
	c.Fatal(err)
}

// serviceProcess returns the id of the running service, or "".
func (c *computer) serviceProcess() string {
	c.Helper()
	output, err := exec.Command("tasklist", "/NH", "/FO", "CSV", "/FI", "IMAGENAME eq "+filepath.Base(program)).Output()
	check(c, err)
	fields := strings.Split(string(output), `","`)
	if len(fields) < 2 {
		return ""
	}
	return fields[1]
}
