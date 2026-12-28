package test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

const accelerator = "meta"

var programFolder = filepath.Join(filepath.Dir(firefoxPath), "../Resources")

func configHome(home string) string { return filepath.Join(home, "Library/Application Support") }

func profilesIn(home string) string { return filepath.Join(configHome(home), "Firefox") }

func programIn(home string) string { return filepath.Join(configHome(home), app.Name, app.Name) }

func homeVariables(home string) []string { return []string{"HOME=" + home} }

// prepare lets kill end every process of this Firefox.
func (b *browser) prepare(firefox *exec.Cmd) {
	firefox.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func autostartFile(home string) string {
	return filepath.Join(home, "Library/LaunchAgents", app.Name+".plist")
}

// inTerminal runs a command in a terminal of its own.
func (c *computer) inTerminal(args ...string) *exec.Cmd {
	return c.command("script", append([]string{"-q", "/dev/null"}, args...)...)
}

// addPrograms puts stand-ins on the PATH.
func (c *computer) addPrograms() {
	c.write(filepath.Join(c.bin, "launchctl"), launchctl, 0o755)
	c.write(filepath.Join(c.bin, "open"), "#!/bin/sh\necho \"$@\" >>\"$0.log\"\n", 0o755)
}

// launchctl stands in for the real one, which always uses the user's own home
// folder. As there, a service that was told to stop may take a moment longer.
const launchctl = `#!/bin/sh
pid="$(dirname "$0")/pid"
off="$(dirname "$0")/off"
argument() { /usr/libexec/PlistBuddy -c "Print :ProgramArguments:$1" "$plist"; }
case "$1" in
bootstrap)
  plist="$3"
  [ -f "$pid" ] || [ -f "$off" ] && exit 5
  "$(argument 0)" "$(argument 1)" >/dev/null 2>&1 &
  echo $! >"$pid" ;;
bootout)
  [ -f "$pid" ] || exit 3
  (sleep 0.3; kill "$(cat "$pid")"
   while kill -0 "$(cat "$pid")"; do sleep 0.05; done
   rm "$pid") >/dev/null 2>&1 & ;;
print)
  [ -f "$pid" ] ;;
enable)
  rm -f "$off" ;;
disable)
  touch "$off" ;;
print-disabled)
  [ ! -f "$off" ] || echo '"agent-mcp-for-firefox" => disabled' ;;
esac
`

var turnOffAutostart = []string{"launchctl", "disable", "gui/0/" + app.Name}

// A locked folder gives the same error as an app that macOS protects.
func TestBlockedByMacOS(t *testing.T) {
	c := newComputer(t)
	lock := func(flag string) { check(t, exec.Command("chflags", flag, configFolder).Run()) }
	t.Cleanup(func() { lock("nouchg") })
	blocked := func(args ...string) {
		t.Helper()
		log := filepath.Join(c.bin, "open.log")
		output, err := c.run(args...)
		if err == nil || !strings.Contains(output, "App Management") {
			t.Errorf("%v: %v\n%s", args, err, output)
		}
		if opened, err := os.ReadFile(log); err != nil || !strings.HasSuffix(string(opened), "?Privacy_AppBundles\n") {
			t.Errorf("%v opened %q, %v", args, opened, err)
		}
		check(t, os.Remove(log))
	}

	lock("uchg")
	blocked("setup", "--yes", "--firefox", firefoxPath)
	lock("nouchg")
	c.setup()
	lock("uchg")
	blocked("uninstall", "--yes")
	lock("nouchg")
	c.uninstall()

	// Administrator rights don't help against this.
	check(t, os.Chmod(configFolder, 0o555))
	t.Cleanup(func() { check(t, os.Chmod(configFolder, 0o755)) })
	locking := strings.NewReplacer(`&& "$@"`, `&& chflags uchg "$4" && "$@"`, "code=$?", `code=$?; chflags nouchg "$4"`)
	c.write(filepath.Join(c.bin, "sudo"), locking.Replace(sudo), 0o755)
	blocked("setup", "--yes", "--firefox", firefoxPath)
	c.write(filepath.Join(c.bin, "sudo"), sudo, 0o755)
	c.setup()
	if got := len(filesIn(c.files(), configFolder)); got != len(firefox.Files()) {
		t.Errorf("%d files were installed", got)
	}
}

// A file has one path, however it is written.
func TestUploadPathsOnMacOS(t *testing.T) {
	s := startSites(t)
	b := start(t, "")
	folder := filepath.Join(b.TempDir(), "shared")
	check(t, os.Mkdir(folder, 0o700))
	b.write(filepath.Join(folder, "file.txt"), "text")
	const volume = "/System/Volumes/Data" // It holds what "/" shows as /Users and /private.
	folder, err := filepath.EvalSymlinks(folder)
	check(t, err)

	b.configure(allowAll + "\nfile_upload = on\nupload_folder = " + strings.ToUpper(folder))
	p := b.page(s.url("one.test", "/form"))
	field := p.ref(`file upload "File"`)
	for _, path := range []string{folder + "/file.txt", folder + "/FILE.TXT", volume + folder + "/file.txt"} {
		b.succeeds(p.try("upload_file", args{"element": field, "path": path}))
	}
	b.configure("full_access = on")
	secret, err := filepath.EvalSymlinks(b.dir.Token())
	check(t, err)
	for _, path := range []string{secret, strings.ToUpper(secret), volume + secret} {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
		b.fails(p.try("upload_file", args{"element": field, "path": path}), "There is no file")
	}
}

// macOS decides by the app's signature who may read a key without asking.
func TestCardsFromBeforeSetup(t *testing.T) {
	c := newComputer(t)
	b := c.startFirefox(c.profile)
	encrypted := b.js(keyStore + `return OSKeyStore.encrypt("text")`)
	b.stopFirefox()

	c.setup()
	b.startFirefox()
	t.Cleanup(func() { b.js(keyStore + `await OSKeyStore.cleanup()`) })
	if text := b.js(keyStore+`return OSKeyStore.decrypt(args[0], "test")`, encrypted); text != "text" {
		t.Errorf("read %q", text)
	}
}
