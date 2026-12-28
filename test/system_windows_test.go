package test

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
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

// keepFromRemoval makes a file impossible to remove until the test ends.
func keepFromRemoval(t *testing.T, path string) {
	name, err := syscall.UTF16PtrFromString(path)
	check(t, err)
	file, err := syscall.CreateFile(name, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	check(t, err)
	t.Cleanup(func() { syscall.CloseHandle(file) })
}

// unreachable returns a folder on a share that doesn't exist.
func unreachable(*testing.T) string { return `\\localhost\no-such-share\profile` }

// The profile can be on a server that also has a drive letter.
func TestUploadFromProfileOnShare(t *testing.T) {
	folder := t.TempDir()
	share := `\\localhost\` + strings.Replace(folder, ":", "$", 1)
	if _, err := os.Stat(share); err != nil {
		if os.Getenv("GITHUB_ACTIONS") != "" {
			t.Fatal(err) // It works there, so a skip would hide a problem.
		}
		t.Skipf("this account can't open its own drive as a share: %v", err)
	}
	drive := "Z:"
	for _, err := os.Stat(drive + `\`); err == nil; _, err = os.Stat(drive + `\`) {
		drive = string(drive[0]-1) + ":"
	}
	if output, err := exec.Command("net", "use", drive, share[:len(`\\localhost\C$`)], "/persistent:no").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	t.Cleanup(func() { exec.Command("net", "use", drive, "/delete", "/yes").Run() })

	s := startSites(t)
	b := start(t, "full_access = on")
	b.write(filepath.Join(folder, "secret.txt"), "secret")
	mapped := drive + folder[2:] + `\secret.txt`
	p := b.page(s.url("one.test", "/form"))
	upload := args{"element": p.ref(`file upload "File"`), "path": mapped}
	b.succeeds(p.try("upload_file", upload))
	b.cacheIn(share)
	b.fails(p.try("upload_file", upload), "There is no file")
}

// Windows doesn't replace a file that another program has open.
func TestSettingsAreSavedOnceTheFileIsFree(t *testing.T) {
	b := start(t, allowAll)
	file, err := os.Open(b.dir.Config())
	check(t, err)
	b.clickButton()
	b.eventually("Firefox to write the new file", func() bool { _, err := os.Stat(b.dir.Config() + ".new"); return err == nil })
	time.Sleep(200 * time.Millisecond)
	file.Close()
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
	check(t, key.SetDWordValue(app.Name, 1)) // Not a string.
	c.refuses("can't read ", "setup", "--yes", "--firefox", firefoxPath)
	if kept, _, err := key.GetIntegerValue(app.Name); kept != 1 {
		t.Errorf("setup changed another program's entry to %d, %v", kept, err)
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
	other := filepath.Join(t.TempDir(), filepath.Base(c.copied()))
	c.write(other, "mine", 0o644)
	t.Setenv("TMP", filepath.Dir(other))
	output := c.uninstall()
	moved, err := filepath.Glob(filepath.Join(c.home, "Local", app.Name+"-removed-*", filepath.Base(c.copied())))
	if err != nil || len(moved) != 1 || !strings.Contains(output, "moved to "+filepath.Dir(moved[0])+". ") {
		t.Fatalf("uninstall moved the program to %v, %v, and printed:\n%s", moved, err, output)
	}
	c.kept(moved[0], changed)
	c.kept(other, "mine")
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
