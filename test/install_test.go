package test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// systemctl stands in for systemd, so that the tests leave the real one alone.
const systemctl = `#!/bin/sh
unit="$XDG_CONFIG_HOME/systemd/user/agent-mcp-for-firefox.service"
pid="$(dirname "$0")/pid"
on="$(dirname "$0")/on"
case "$*" in
  *is-enabled*) [ -f "$on" ]; exit ;;
  *" enable "*) touch "$on" ;;
  *disable*) rm -f "$on" ;;
esac
case "$*" in *restart*|*"disable --now"*)
  if [ -f "$pid" ]; then
    kill "$(cat "$pid")"
    while kill -0 "$(cat "$pid")" 2>/dev/null; do sleep 0.05; done
    rm "$pid"
  fi
esac
case "$*" in *restart*)
  sh -c "exec $(sed -n 's/^ExecStart=//p' "$unit")" >/dev/null 2>&1 &
  echo $! >"$pid"
esac
`

// sudo stands in for the real one: it makes the folder writable for one command.
const sudo = `#!/bin/sh
echo "$@" >>"$0.log"
chmod 755 /etc/firefox && "$@"
code=$?
chmod 555 /etc/firefox
exit $code
`

// computer is a home folder with one used profile, and no trace of this program.
type computer struct {
	*testing.T
	home, bin, profile string
}

func newComputer(t *testing.T) *computer {
	c := &computer{T: t, home: t.TempDir(), bin: t.TempDir()}
	check(t, emptyFolder(configFolder))
	t.Cleanup(func() {
		c.run("uninstall", "--yes", "--remove-changed")
		os.Chmod(configFolder, 0o755)
		check(t, emptyFolder(configFolder))
		check(t, install())
	})
	c.write(filepath.Join(c.bin, "systemctl"), systemctl, 0o755)
	c.profile = c.addProfile("main")
	c.write(filepath.Join(c.home, ".mozilla/firefox/profiles.ini"), "[Profile0]\nName=main\nIsRelative=1\nPath=main\n", 0o600)
	return c
}

func (c *computer) addProfile(name string) string {
	folder := filepath.Join(c.home, ".mozilla/firefox", name)
	c.write(filepath.Join(folder, "user.js"), preferences, 0o600)
	c.write(filepath.Join(folder, "compatibility.ini"), "[Compatibility]\nLastPlatformDir="+filepath.Dir(firefoxPath)+"\n", 0o600)
	return folder
}

func (c *computer) write(path, text string, mode fs.FileMode) {
	c.Helper()
	check(c, os.MkdirAll(filepath.Dir(path), 0o755))
	check(c, os.WriteFile(path, []byte(text), mode))
}

func (c *computer) command(name string, args ...string) *exec.Cmd {
	command := exec.Command(name, args...)
	command.Env = append(os.Environ(), "HOME="+c.home, "XDG_CONFIG_HOME="+filepath.Join(c.home, ".config"),
		"XDG_DATA_HOME="+filepath.Join(c.home, ".local/share"), "PATH="+c.bin+":"+os.Getenv("PATH"))
	return command
}

// copied is where setup puts the copy of the program.
func (c *computer) copied() string {
	return filepath.Join(c.home, ".local/share", app.Name, app.Name)
}

func (c *computer) run(args ...string) (string, error) {
	output, err := c.command(program, args...).CombinedOutput()
	return string(output), err
}

func (c *computer) setup(options ...string) string {
	c.Helper()
	output, err := c.run(append([]string{"setup", "--yes", "--firefox", firefoxPath}, options...)...)
	if err != nil {
		c.Fatalf("setup: %v\n%s", err, output)
	}
	return output
}

func (c *computer) refuses(reason string, args ...string) {
	c.Helper()
	before := c.files()
	output, err := c.run(args...)
	if err == nil || !strings.Contains(output, reason) {
		c.Errorf("%v: %v, want an error that contains %q\n%s", args, err, reason, output)
	}
	if after := c.files(); !maps.Equal(before, after) {
		c.Errorf("%v changed something", args)
	}
}

type status struct {
	Working bool
	Pieces  []struct {
		Name, Detail, Fix string
		Working           bool
	}
}

func (c *computer) status() status {
	c.Helper()
	output, err := c.command(program, "status", "--json").Output()
	var s status
	if jsonErr := json.Unmarshal(output, &s); jsonErr != nil {
		c.Fatalf("status: %v\n%s", jsonErr, output)
	}
	if s.Working != (err == nil) {
		c.Errorf("status says working is %t, and ends with %v", s.Working, err)
	}
	return s
}

// broken maps the pieces that don't work to their details.
func (s status) broken() map[string]string {
	broken := map[string]string{}
	for _, piece := range s.Pieces {
		if !piece.Working {
			broken[piece.Name] = piece.Detail
		}
	}
	return broken
}

func (s status) detail(name string) string {
	for _, piece := range s.Pieces {
		if piece.Name == name {
			return piece.Detail
		}
	}
	return ""
}

// files returns every file and folder that setup could touch, with its contents.
func (c *computer) files() map[string]string {
	found := map[string]string{}
	for _, root := range []string{configFolder, c.home} {
		check(c, filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil || entry.IsDir() || entry.Type()&fs.ModeSymlink != 0 {
				return err
			}
			contents, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				return nil // A running Firefox removes files too.
			}
			found[path] = string(contents)
			return err
		}))
	}
	return found
}

func emptyFolder(folder string) error {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(folder, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (c *computer) startFirefox(profile string) *browser {
	b := &browser{T: c.T, profile: profile, dir: state.InProfile(profile), port: 28417, linkPort: 28418}
	b.startFirefox()
	c.Cleanup(func() {
		if b.firefox.ProcessState == nil {
			b.stopFirefox()
		}
	})
	return b
}

func (b *browser) hasButton() bool {
	return b.js(`return !!document.getElementById("agent-access-button")`) == "true"
}

func TestInstall(t *testing.T) {
	c := newComputer(t)
	clean := c.files()
	output := c.setup("--profile", c.profile)
	if !strings.Contains(output, "Restart Firefox") {
		t.Errorf("setup doesn't ask for a restart:\n%s", output)
	}
	if got := slices.Sorted(maps.Keys(c.status().broken())); !slices.Equal(got, []string{"Access", "Connection", "Firefox restarted"}) {
		t.Errorf("before Firefox starts, status says these don't work: %v", got)
	}

	// What setup prints is all an agent needs.
	var client struct {
		MCPServers map[string]struct {
			Type, URL string
			Headers   map[string]string
		}
	}
	check(t, json.Unmarshal([]byte(output[strings.Index(output, "{"):strings.LastIndex(output, "}")+1]), &client))
	server := client.MCPServers["firefox"]
	b := c.startFirefox(c.profile)
	b.token = strings.TrimPrefix(server.Headers["Authorization"], "Bearer ")
	if server.Type != "http" || server.URL != "http://127.0.0.1:28417/mcp" || len(b.token) != 64 {
		t.Errorf("setup printed %+v", server)
	}
	b.waitUntilConnected()
	b.succeeds(b.call("list_tabs", nil))
	if broken := c.status().broken(); len(broken) > 0 {
		t.Errorf("not working: %v", broken)
	}
	if text, err := c.run("status"); err != nil || strings.Contains(text, "NOT WORKING") {
		t.Errorf("%v\n%s", err, text)
	}

	// Setup can run again, and keeps what is there.
	installed := c.files()
	if again := c.setup(); !strings.Contains(again, b.token) || strings.Contains(again, "Restart Firefox") {
		t.Errorf("the second setup printed:\n%s", again)
	}
	b.waitUntilConnected()
	for path, contents := range c.files() {
		if before, ok := installed[path]; ok && before != contents && strings.Contains(path, app.Name) && path != b.dir.Log() {
			t.Errorf("the second setup changed %s", path)
		}
	}

	// A missing or changed file is named, and setup repairs it.
	missing := filepath.Join(configFolder, app.Name, "main.sys.mjs")
	check(t, os.Remove(missing))
	if detail := c.status().broken()["Firefox files"]; !strings.Contains(detail, missing+" is missing") {
		t.Errorf("status says %q", detail)
	}
	check(t, os.Remove(b.dir.Token()))
	broken := c.status().broken()
	if !strings.Contains(broken["Token"], b.dir.Token()) || !strings.Contains(broken["Port"], "every request is refused") || broken["Connection"] != "" {
		t.Errorf("without a token, status says %v", broken)
	}
	b.write(b.dir.Token(), b.token)
	check(t, c.command(filepath.Join(c.bin, "systemctl"), "--user", "disable", app.Name+".service").Run())
	if detail := c.status().broken()["Autostart"]; !strings.Contains(detail, "is turned off") {
		t.Errorf("status says %q", detail)
	}
	c.setup()
	b.waitUntilConnected()
	if broken := c.status().broken(); len(broken) > 0 {
		t.Errorf("not working after the repair: %v", broken)
	}

	b.configure("access = sometimes")
	b.eventually("status to show the mistake", func() bool { return strings.Contains(c.status().broken()["Config"], "access must be") })

	// Another profile of the same Firefox is unaffected.
	b.stopFirefox()
	second := c.startFirefox(c.addProfile("second"))
	if second.hasButton() {
		t.Error("the script runs in another profile")
	}
	second.stopFirefox()

	if output, err := c.run("uninstall", "--yes", "--remove-changed"); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, output)
	}
	for path := range c.files() {
		if _, before := clean[path]; !before && (strings.HasPrefix(path, configFolder) || strings.Contains(path, app.Name)) {
			t.Errorf("uninstall left %s", path)
		}
	}
	if entries, err := os.ReadDir(configFolder); err != nil || len(entries) > 0 {
		t.Errorf("uninstall left %v in %s, %v", entries, configFolder, err)
	}
	if after := c.startFirefox(c.profile); after.hasButton() {
		t.Error("the script still runs")
	}
}

func TestSetupRefuses(t *testing.T) {
	c := newComputer(t)
	c.refuses("no terminal", "setup")
	c.refuses("no terminal", "uninstall")
	setup := func(folder string) []string { return []string{"setup", "--yes", "--firefox", folder} }

	foreign := filepath.Join(configFolder, "defaults/pref/other.js")
	c.write(foreign, `pref("general.config.filename", "other.cfg");`, 0o644)
	c.refuses(foreign, setup(firefoxPath)...)
	check(t, os.Remove(foreign))

	fake := func(folder, name, version string) string {
		folder = filepath.Join(c.home, folder)
		c.write(filepath.Join(folder, "application.ini"), "[App]\nName="+name+"\nVersion="+version+"\n", 0o644)
		return folder
	}
	other := fake("other", "Firefox", "162.0")
	foreign = filepath.Join(other, "defaults/pref/other.js")
	c.write(foreign, `pref("general.config.filename", "other.cfg");`, 0o644)
	c.refuses(foreign, setup(other)...)

	// Another Firefox would load our script instead of its own.
	third := c.addProfile("third")
	c.write(filepath.Join(third, "compatibility.ini"), "[Compatibility]\nLastPlatformDir="+other+"\n", 0o600)
	profiles := filepath.Join(c.home, ".mozilla/firefox/profiles.ini")
	before, err := os.ReadFile(profiles)
	check(t, err)
	c.write(profiles, string(before)+"\n[Profile1]\nName=third\nIsRelative=1\nPath=third\n", 0o600)
	c.refuses(foreign, setup(firefoxPath)...)
	c.write(profiles, string(before), 0o600)

	c.refuses("too old", setup(fake("old", "Firefox", "115.47.0"))...)
	c.refuses("Flatpak", setup(fake("flatpak/firefox", "Firefox", "162.0"))...)
	c.refuses("not the program folder", setup(fake("fork", "Forkfox", "162.0"))...)
	c.refuses("not a profile", append(setup(firefoxPath), "--profile", c.home)...)

	second := c.addProfile("second")
	c.write(filepath.Join(c.home, ".mozilla/firefox/profiles.ini"),
		"[Profile0]\nName=main\nIsRelative=1\nPath=main\n[Profile1]\nName=second\nIsRelative=0\nPath="+second+"\n", 0o600)
	c.refuses(second, setup(firefoxPath)...)
}

// Packages link to their settings in /etc/firefox, which the user may have removed.
func TestSetupFollowsLinks(t *testing.T) {
	c := newComputer(t)
	target := filepath.Join(c.home, "settings.js")
	link := filepath.Join(configFolder, "defaults/pref/link.js")
	check(t, os.MkdirAll(filepath.Dir(link), 0o755))
	check(t, os.Symlink(target, link))
	c.setup()
	c.write(target, `pref("general.config.filename", "other.cfg");`, 0o644)
	c.refuses(link, "setup", "--yes", "--firefox", firefoxPath)
}

func TestSetupAsks(t *testing.T) {
	c := newComputer(t)
	second := c.addProfile("second")
	c.write(filepath.Join(c.home, ".mozilla/firefox/profiles.ini"),
		"[Profile0]\nName=main\nIsRelative=1\nPath=main\n[Profile1]\nName=second\nIsRelative=1\nPath=second\n", 0o600)
	answer := func(command, answers string) string {
		terminal := c.command("script", "-qec", program+" "+command, "/dev/null")
		terminal.Stdin = strings.NewReader(answers)
		output, _ := terminal.CombinedOutput()
		return string(output)
	}
	clean := c.files()
	if output := answer("setup --firefox "+firefoxPath, "2\nn\n"); !strings.Contains(output, "Nothing was changed") {
		t.Errorf("after a no, setup printed:\n%s", output)
	}
	if !maps.Equal(clean, c.files()) {
		t.Error("setup changed something after a no")
	}
	output := answer("setup --firefox "+firefoxPath, "2\ny\n")
	if _, err := os.Stat(state.InProfile(second).Token()); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}

	// Choosing another profile takes the settings and the token along.
	token, err := os.ReadFile(state.InProfile(second).Token())
	check(t, err)
	if output := c.setup("--profile", c.profile); !strings.Contains(output, strings.TrimSpace(string(token))) {
		t.Errorf("the token changed:\n%s", output)
	}
	if _, err := os.Stat(string(state.InProfile(second))); err == nil {
		t.Error("the old profile still has the program's folder")
	}

	before := c.files()
	preview, _, isAsked := strings.Cut(answer("uninstall", "n\n"), "Continue?")
	if !isAsked || !strings.Contains(preview, "turns off the service") || !maps.Equal(before, c.files()) {
		t.Errorf("before asking, uninstall printed:\n%s", preview)
	}

	// Changed files need their own confirmation.
	changed := filepath.Join(configFolder, app.Name+".cfg")
	c.write(changed, "// mine", 0o644)
	if output := answer("uninstall", "y\nn\n"); !strings.Contains(output, changed) {
		t.Errorf("uninstall printed:\n%s", output)
	}
	if left := slices.Collect(maps.Keys(filesIn(c.files(), configFolder))); !slices.Equal(left, []string{changed}) {
		t.Errorf("uninstall left %v", left)
	}
}

// Setup and uninstall leave alone what setup didn't write.
func TestOnlyOwnFilesAreRemoved(t *testing.T) {
	uninstall := func(c *computer) string {
		c.Helper()
		output, err := c.run("uninstall", "--yes")
		if err != nil {
			c.Fatalf("uninstall: %v\n%s", err, output)
		}
		return output
	}
	kept := func(c *computer, path, contents string) {
		c.Helper()
		if got, err := os.ReadFile(path); err != nil || string(got) != contents {
			c.Errorf("%s has %q, %v", path, got, err)
		}
	}

	t.Run("edited settings", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		dir := state.InProfile(c.profile)
		c.write(dir.Config(), "access = never", 0o600)
		if output := uninstall(c); !strings.Contains(output, dir.Config()) {
			t.Errorf("uninstall printed:\n%s", output)
		}
		kept(c, dir.Config(), "access = never")
		if _, err := os.Stat(dir.Token()); err == nil {
			t.Error("the token is still there")
		}
	})
	t.Run("edited Firefox file", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		path := filepath.Join(configFolder, app.Name, "page/actor.sys.mjs")
		c.write(path, "// mine", 0o644)
		uninstall(c)
		if left := filesIn(c.files(), configFolder); !maps.Equal(left, map[string]string{path: "// mine"}) {
			t.Errorf("uninstall left %v", slices.Collect(maps.Keys(left)))
		}
		if _, err := os.Stat(string(state.InProfile(c.profile))); err == nil {
			t.Error("uninstall left the program's folder in the profile")
		}
	})
	t.Run("empty folders", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		for path := range filesIn(c.files(), configFolder) {
			check(t, os.Remove(path))
		}
		if output := uninstall(c); !strings.Contains(output, "the empty folders in "+configFolder) {
			t.Errorf("uninstall printed:\n%s", output)
		}
		if entries, err := os.ReadDir(configFolder); err != nil || len(entries) > 0 {
			t.Errorf("uninstall left %v, %v", entries, err)
		}
	})
	t.Run("edited Firefox file and empty folders", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		edited := filepath.Join(configFolder, app.Name, "page/type.sys.mjs")
		for path := range filesIn(c.files(), configFolder) {
			check(t, os.Remove(path))
		}
		c.write(edited, "// mine", 0o644)
		uninstall(c)
		kept(c, edited, "// mine")
		for _, folder := range []string{app.Name + "/tools", "defaults"} {
			if _, err := os.Stat(filepath.Join(configFolder, folder)); err == nil {
				t.Errorf("uninstall left the empty folder %s", folder)
			}
		}
	})
	t.Run("settings from before", func(t *testing.T) {
		c := newComputer(t)
		dir := state.InProfile(c.profile)
		c.write(dir.Config(), "access = never", 0o600)
		c.write(dir.Token(), token, 0o600)
		c.setup()
		uninstall(c)
		kept(c, dir.Config(), "access = never")
		kept(c, dir.Token(), token)
	})
	t.Run("Firefox files from before", func(t *testing.T) {
		c := newComputer(t)
		check(t, install())
		missing := filepath.Join(configFolder, app.Name, "main.sys.mjs")
		check(t, os.Remove(missing))
		before := filesIn(c.files(), configFolder)
		c.setup()
		if output := uninstall(c); !strings.Contains(output, configFolder) {
			t.Errorf("uninstall printed:\n%s", output)
		}
		if !maps.Equal(before, filesIn(c.files(), configFolder)) {
			t.Error("uninstall didn't leave the Firefox files as they were")
		}
	})
	t.Run("service file from before", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		path := filepath.Join(c.home, ".config/systemd/user", app.Name+".service")
		unit, err := os.ReadFile(path)
		check(t, err)
		uninstall(c)
		if _, err := os.Stat(path); err == nil {
			t.Error("uninstall left its own service file")
		}
		c.write(path, string(unit), 0o644)
		c.setup()
		c.setup()
		if output := uninstall(c); !strings.Contains(output, "turns off "+path+", which stays") {
			t.Errorf("uninstall printed:\n%s", output)
		}
		kept(c, path, string(unit))
		if _, err := os.Stat(filepath.Join(c.bin, "pid")); err == nil {
			t.Error("the service still runs")
		}
	})
	t.Run("other files in the folder", func(t *testing.T) {
		c := newComputer(t)
		path := state.InProfile(c.profile).Config() + ".new"
		c.write(path, "# mine", 0o600)
		c.setup()
		uninstall(c)
		kept(c, path, "# mine")
	})
	t.Run("different Firefox file", func(t *testing.T) {
		c := newComputer(t)
		path := filepath.Join(configFolder, app.Name+".cfg")
		c.write(path, "// mine", 0o644)
		c.refuses(path, "setup", "--yes", "--firefox", firefoxPath)
		c.setup("--replace-changed")
		c.write(path, "// mine", 0o644)
		c.refuses(path, "setup", "--yes")
	})
}

func TestInterruptedMove(t *testing.T) {
	c := newComputer(t)
	c.setup()
	first, second := state.InProfile(c.profile), state.InProfile(c.addProfile("second"))
	path := filepath.Join(c.home, ".config", app.Name, "setup.json")
	move := []string{"setup", "--yes", "--firefox", firefoxPath, "--profile", filepath.Dir(string(second))}

	check(t, os.Mkdir(path+".new", 0o700))
	c.refuses("setup.json", move...)
	check(t, os.Remove(path+".new"))
	c.write(second.Config(), "access = never", 0o600)
	c.refuses(string(second), move...)
	check(t, os.RemoveAll(string(second)))
	c.write(string(second), "a file", 0o600)
	c.refuses(string(second), move...)
	check(t, os.Remove(string(second)))

	// The record of a move that stopped before or after the folder was renamed.
	record, err := os.ReadFile(path)
	check(t, err)
	var moving state.Record
	check(t, json.Unmarshal(record, &moving))
	moving.Profile, moving.Previous = filepath.Dir(string(second)), c.profile
	record, err = json.Marshal(moving)
	check(t, err)
	c.write(path, string(record), 0o600)
	if detail := c.status().detail("Config"); detail != first.Config() {
		t.Errorf("before the rename, status looks at %s", detail)
	}
	check(t, os.Rename(string(first), string(second)))
	if detail := c.status().detail("Config"); detail != second.Config() {
		t.Errorf("after the rename, status looks at %s", detail)
	}
	if output, err := c.run("uninstall", "--yes"); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, output)
	}
	if _, err := os.Stat(string(second)); err == nil {
		t.Error("uninstall left the settings")
	}
}

func TestMoveToAnEmptyFolder(t *testing.T) {
	c := newComputer(t)
	c.setup()
	second := c.addProfile("second")
	folder := state.InProfile(second)
	check(t, os.Mkdir(string(folder), 0o755))
	c.setup("--profile", second)
	if detail := c.status().detail("Config"); detail != folder.Config() {
		t.Errorf("status looks at %s", detail)
	}
	if info, err := os.Stat(string(folder)); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the folder is %v, %v", info, err)
	}
}

func TestDamagedRecord(t *testing.T) {
	c := newComputer(t)
	path := filepath.Join(c.home, ".config", app.Name, "setup.json")
	c.write(path, "{", 0o600)
	if detail := c.status().broken()["Setup"]; !strings.Contains(detail, path) {
		t.Errorf("status says %q", detail)
	}
	c.refuses(path, "setup", "--yes", "--firefox", firefoxPath)
	check(t, os.Remove(path))
	c.setup()
}

func filesIn(files map[string]string, folder string) map[string]string {
	maps.DeleteFunc(files, func(path, _ string) bool { return !strings.HasPrefix(path, folder+"/") })
	return files
}

// The service gets a second chance if it is too busy to answer the first time.
func TestSlowServiceStart(t *testing.T) {
	c := newComputer(t)
	c.write(filepath.Join(c.bin, "systemctl"), systemctl+`
case "$*" in *restart*)
  pid=$(cat "$pid")
  tries=100
  until grep -q "0100007F:6F02 00000000:0000 0A" /proc/net/tcp; do
    tries=$((tries - 1))
    [ $tries -gt 0 ] && kill -0 "$pid" || { echo "the service doesn't listen"; exit 1; }
    sleep 0.05
  done
  kill -STOP "$pid" || exit 1
  (sleep 6; kill -CONT "$pid") >/dev/null 2>&1 &
esac
`, 0o755)
	c.setup()
}

func TestOnlyTheCopyIsElevated(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs a user who can't write to the folder")
	}
	c := newComputer(t)
	check(t, os.Chmod(configFolder, 0o555))
	c.write(filepath.Join(c.bin, "sudo"), "#!/bin/sh\nexit 1\n", 0o755)
	output, err := c.run("setup", "--yes", "--firefox", firefoxPath)
	if err == nil || !strings.Contains(output, "sudo "+c.copied()+" system-files --folder /etc/firefox --write=true\n") {
		t.Errorf("without administrator rights: %v\n%s", err, output)
	}

	c.write(filepath.Join(c.bin, "sudo"), sudo, 0o755)
	c.setup()
	if got := len(filesIn(c.files(), configFolder)); got != len(firefox.Files()) {
		t.Errorf("%d files were installed", got)
	}
	c.setup()
	if output, err := c.run("uninstall", "--yes"); err != nil {
		t.Errorf("uninstall: %v\n%s", err, output)
	}
	log, err := os.ReadFile(filepath.Join(c.bin, "sudo.log"))
	check(t, err)
	lines := strings.Split(strings.TrimSpace(string(log)), "\n")
	for _, line := range lines {
		if !strings.HasPrefix(line, c.copied()+" system-files --folder /etc/firefox --write=") {
			t.Errorf("this ran with administrator rights: %s", line)
		}
	}
	if len(lines) != 2 {
		t.Errorf("%d commands ran with administrator rights", len(lines))
	}
	if _, err := os.Stat(c.copied()); err == nil {
		t.Error("uninstall left the copy")
	}
}

// npx and uvx run the program from a cache that can disappear.
func TestCopy(t *testing.T) {
	c := newComputer(t)
	cached := filepath.Join(c.home, "cache/program")
	contents, err := os.ReadFile(program)
	check(t, err)
	c.write(cached, string(contents), 0o755)
	runCached := func(args ...string) (string, error) {
		output, err := c.command(cached, args...).CombinedOutput()
		return string(output), err
	}
	setup := []string{"setup", "--yes", "--firefox", firefoxPath}

	c.write(c.copied(), "mine", 0o755)
	c.refuses(c.copied(), setup...)
	check(t, os.Remove(c.copied()))
	output, err := runCached(setup...)
	if err != nil || !strings.Contains(output, c.copied()+" fill --tab TAB") || strings.Contains(output, cached) {
		t.Fatalf("setup from the cache: %v\n%s", err, output)
	}
	unit, err := os.ReadFile(filepath.Join(c.home, ".config/systemd/user", app.Name+".service"))
	check(t, err)
	if strings.Contains(string(unit), cached) || !strings.Contains(string(unit), c.copied()) {
		t.Errorf("the service starts another program:\n%s", unit)
	}
	check(t, os.Remove(cached))
	if detail := c.status().detail("Program"); detail != app.Version+", "+c.copied() {
		t.Errorf("status says %q", detail)
	}

	// Whichever version is started, the installed one answers.
	recordPath := filepath.Join(c.home, ".config", app.Name, "setup.json")
	record, err := os.ReadFile(recordPath)
	check(t, err)
	check(t, os.Remove(c.copied()))
	const other = "#!/bin/sh\necho \"installed: $*\"\nexit 3\n"
	c.write(c.copied(), other, 0o755)
	install := func(version string) {
		changed := strings.Replace(string(record), `"version": "`+app.Version, `"version": "`+version, 1)
		c.write(recordPath, strings.Replace(changed, state.Hash(contents), state.Hash([]byte(other)), 1), 0o600)
	}
	for _, version := range []string{"99.0.0", "0.0.1"} {
		install(version)
		for _, command := range []string{"status --json", "uninstall --yes", "fill --tab 1 --field e1", "serve"} {
			output, err := c.run(strings.Fields(command)...)
			if ended, ok := errors.AsType[*exec.ExitError](err); !ok || ended.ExitCode() != 3 {
				t.Errorf("%s ended with %v", command, err)
			}
			if want := "version " + version + " is installed and answers: " + c.copied() + "\ninstalled: " + command + "\n"; !strings.HasSuffix(output, want) {
				t.Errorf("%s printed:\n%s", command, output)
			}
		}
	}
	install("99.0.0")
	c.refuses("version 99.0.0 is installed", setup...)
	install("0.0.1")
	c.setup()
	if detail := c.status().detail("Program"); detail != app.Version+", "+c.copied() {
		t.Errorf("after the update, status says %q", detail)
	}

	// Another program took the place of the copy.
	c.write(recordPath, strings.Replace(string(record), `"sha256": "`, `"sha256": "0`, 1), 0o600)
	if detail := c.status().broken()["Program"]; !strings.Contains(detail, "was changed") {
		t.Errorf("status says %q", detail)
	}
	c.setup()

	check(t, os.Remove(c.copied()))
	if detail := c.status().broken()["Program"]; detail != c.copied()+" is missing" {
		t.Errorf("status says %q", detail)
	}
	c.setup()
	if broken := c.status().broken(); broken["Program"] != "" || broken["Autostart"] != "" {
		t.Errorf("not working after the repair: %v", broken)
	}

	// The copy can remove itself. A changed one is neither run nor removed.
	if output, err := c.command(c.copied(), "uninstall", "--yes").CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, output)
	}
	if _, err := os.Stat(filepath.Dir(c.copied())); err == nil {
		t.Error("uninstall left the copy")
	}
	c.setup()
	check(t, os.Remove(c.copied()))
	changed := "#!/bin/sh\necho changed\n"
	c.write(c.copied(), changed, 0o755)
	if output, err := c.run("uninstall", "--yes"); err != nil || !strings.Contains(output, "  "+c.copied()+"\n") {
		t.Errorf("uninstall: %v\n%s", err, output)
	}
	if left, err := os.ReadFile(c.copied()); err != nil || string(left) != changed {
		t.Errorf("uninstall left %q, %v", left, err)
	}
}

func TestCopyLeavesOtherFilesAlone(t *testing.T) {
	contents, err := os.ReadFile(program)
	check(t, err)
	c := newComputer(t)
	c.write(c.copied(), string(contents), 0o644)
	c.write(c.copied()+".new", "mine", 0o644)
	c.setup()
	c.setup()
	if output, err := c.command(c.copied(), "uninstall", "--yes").CombinedOutput(); err != nil || !strings.Contains(string(output), c.copied()+" stays") {
		t.Errorf("uninstall: %v\n%s", err, output)
	}
	for path, want := range map[string]string{c.copied(): string(contents), c.copied() + ".new": "mine"} {
		if left, err := os.ReadFile(path); err != nil || string(left) != want {
			t.Errorf("uninstall changed %s: %v", path, err)
		}
	}

	// Setup makes the copy next to them.
	check(t, os.Remove(c.copied()))
	c.setup()
	if output, err := c.run("uninstall", "--yes"); err != nil {
		t.Errorf("uninstall: %v\n%s", err, output)
	}
	if left := filesIn(c.files(), filepath.Dir(c.copied())); len(left) != 1 || left[c.copied()+".new"] != "mine" {
		t.Errorf("this is left: %q", slices.Collect(maps.Keys(left)))
	}
}

func TestInterruptedUpdate(t *testing.T) {
	contents, err := os.ReadFile(program)
	check(t, err)
	update, next := string(contents)+"1", string(contents)+"2" // More bytes at the end change only the hash.
	run := func(c *computer, version string) (string, error) {
		path := filepath.Join(c.home, "update")
		c.write(path, version, 0o755)
		output, err := c.command(path, "setup", "--yes").CombinedOutput()
		return string(output), err
	}
	recordPath := func(c *computer) string { return filepath.Join(c.home, ".config", app.Name, "setup.json") }
	// stopBeforeRename leaves things as an update does that stops there.
	stopBeforeRename := func(c *computer, change func(*state.Program)) {
		data, err := os.ReadFile(recordPath(c))
		check(t, err)
		var record state.Record
		check(t, json.Unmarshal(data, &record))
		record.NextProgram = state.Program{Path: c.copied(), Version: app.Version, Hash: state.Hash([]byte(update))}
		change(&record.Program)
		data, err = json.Marshal(record)
		check(t, err)
		c.write(recordPath(c), string(data), 0o600)
	}
	replaceCopy := func(c *computer, contents string) {
		check(t, os.Remove(c.copied()))
		c.write(c.copied(), contents, 0o755)
	}

	for _, stopped := range []struct {
		name string
		stop func(c *computer)
	}{
		{"before the rename", func(c *computer) {
			stopBeforeRename(c, func(*state.Program) {})
		}},
		{"after the rename", func(c *computer) {
			stopBeforeRename(c, func(*state.Program) {})
			replaceCopy(c, update)
		}},
		{"because it can't save", func(c *computer) {
			check(t, os.Mkdir(recordPath(c)+".new", 0o700))
			if output, err := run(c, update); err == nil {
				t.Errorf("setup couldn't save its record, but went on:\n%s", output)
			}
			check(t, os.Remove(recordPath(c)+".new"))
		}},
	} {
		for followedBy, versions := range map[string][]string{"uninstall": nil, "next update": {next}, "retry and next update": {update, next}} {
			t.Run(stopped.name+", then "+followedBy, func(t *testing.T) {
				c := newComputer(t)
				c.setup()
				stopped.stop(c)
				for _, version := range versions {
					if output, err := run(c, version); err != nil {
						t.Fatalf("setup: %v\n%s", err, output)
					}
				}
				if output, err := c.run("uninstall", "--yes"); err != nil {
					t.Fatalf("uninstall: %v\n%s", err, output)
				}
				if _, err := os.Stat(filepath.Dir(c.copied())); err == nil {
					t.Error("uninstall left the copy")
				}
			})
		}
	}

	for name, change := range map[string]func(*state.Program){
		"the user's program, known": func(p *state.Program) { p.WasThere = true },
		"the user's program, new":   func(p *state.Program) { *p = state.Program{Path: p.Path} },
	} {
		t.Run(name, func(t *testing.T) {
			c := newComputer(t)
			c.setup()
			stopBeforeRename(c, change)
			output, err := c.run("uninstall", "--yes", "--remove-changed")
			if err != nil || !strings.Contains(output, c.copied()+" stays, because setup didn't create it") {
				t.Errorf("uninstall: %v\n%s", err, output)
			}
			if left, _ := os.ReadFile(c.copied()); string(left) != string(contents) {
				t.Error("uninstall removed the user's program")
			}
		})
	}
}

// A named pipe in place of the new record shows what setup saves first.
func TestRecordNamesBothPrograms(t *testing.T) {
	contents, err := os.ReadFile(program)
	check(t, err)
	newer := string(contents) + "more" // More bytes at the end change only the hash.
	c := newComputer(t)
	c.setup()
	update := filepath.Join(c.home, "update")
	c.write(update, newer, 0o755)
	pipe := filepath.Join(c.home, ".config", app.Name, "setup.json.new")
	check(t, syscall.Mkfifo(pipe, 0o600))
	saved := make(chan []byte, 1)
	go func() {
		data, _ := os.ReadFile(pipe)
		saved <- data
	}()
	if output, err := c.command(update, "setup", "--yes").CombinedOutput(); err != nil {
		t.Fatalf("setup: %v\n%s", err, output)
	}
	select {
	case data := <-saved:
		var first state.Record
		check(t, json.Unmarshal(data, &first))
		if first.Program.Hash != state.Hash(contents) || first.NextProgram.Hash != state.Hash([]byte(newer)) {
			t.Errorf("setup first saved %+v, then %+v", first.Program, first.NextProgram)
		}
	case <-time.After(5 * time.Second):
		t.Error("setup didn't save its record")
	}
}

// A program that setup finds in place of the copy is the user's, whoever made
// the one before it.
func TestReplacedCopyStays(t *testing.T) {
	contents, err := os.ReadFile(program)
	check(t, err)
	newer := string(contents) + "more" // More bytes at the end change only the hash.
	for _, isUsers := range []bool{true, false} {
		c := newComputer(t)
		if isUsers {
			c.write(c.copied(), string(contents), 0o755)
		}
		c.setup()
		check(t, os.Remove(c.copied()))
		c.write(c.copied(), newer, 0o755)
		update := filepath.Join(c.home, "update")
		c.write(update, newer, 0o755)
		for range 2 {
			if output, err := c.command(update, "setup", "--yes").CombinedOutput(); err != nil {
				t.Fatalf("setup: %v\n%s", err, output)
			}
		}
		output, err := c.run("uninstall", "--yes", "--remove-changed")
		if err != nil || !strings.Contains(output, c.copied()+" stays, because setup didn't create it") {
			t.Errorf("uninstall: %v\n%s", err, output)
		}
		if left, _ := os.ReadFile(c.copied()); string(left) != newer {
			t.Error("uninstall removed the user's program")
		}
	}
}

func TestLinkIsNoCopy(t *testing.T) {
	c := newComputer(t)
	contents, err := os.ReadFile(program)
	check(t, err)
	cached := filepath.Join(c.home, "cache/program")
	c.write(cached, string(contents), 0o755)
	check(t, os.MkdirAll(filepath.Dir(c.copied()), 0o755))
	check(t, os.Symlink(cached, c.copied()))
	c.refuses(c.copied(), "setup", "--yes", "--firefox", firefoxPath)

	c.setup("--replace-changed")
	if info, err := os.Lstat(c.copied()); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the copy is %v, %v", info, err)
	}
	check(t, os.Remove(c.copied()))
	check(t, os.Symlink(cached, c.copied()))
	output, err := c.run("uninstall", "--yes", "--remove-changed")
	if err != nil || !strings.Contains(output, c.copied()+" stays, because setup didn't create it") {
		t.Errorf("uninstall: %v\n%s", err, output)
	}
	if target, err := os.Readlink(c.copied()); err != nil || target != cached {
		t.Errorf("the link leads to %q, %v", target, err)
	}
	if left, err := os.ReadFile(cached); err != nil || string(left) != string(contents) {
		t.Errorf("the program behind the link was changed, %v", err)
	}
}

func TestFoldersBehindLinks(t *testing.T) {
	for _, linked := range []string{"", ".local", ".local/share/" + app.Name, ".config/" + app.Name, ".mozilla/firefox/main/" + app.Name} {
		t.Run(linked, func(t *testing.T) {
			c := newComputer(t)
			link, target := filepath.Join(c.home, linked), filepath.Join(t.TempDir(), "target")
			if linked == "" { // The home folder itself.
				target = c.home
				link = filepath.Join(t.TempDir(), "home")
				c.home = link
			} else {
				check(t, os.Mkdir(target, 0o700))
				check(t, os.MkdirAll(filepath.Dir(link), 0o755))
			}
			check(t, os.Symlink(target, link))
			c.setup()
			c.setup()
			if broken := c.status().broken(); broken["Program"] != "" || broken["Autostart"] != "" || broken["Port"] != "" {
				t.Errorf("not working: %v", broken)
			}
			if output, err := c.run("uninstall", "--yes"); err != nil {
				t.Errorf("uninstall: %v\n%s", err, output)
			}
			if _, err := os.Stat(c.copied()); err == nil {
				t.Error("uninstall left the copy")
			}
			if left, err := os.Readlink(link); err != nil || left != target {
				t.Errorf("the link leads to %q, %v", left, err)
			}
		})
	}
}

func TestDamagedCopy(t *testing.T) {
	c := newComputer(t)
	c.setup()
	t.Cleanup(func() { os.Chmod(c.copied(), 0o755) })
	damage := func(mode fs.FileMode, want string) {
		check(t, os.Chmod(c.copied(), mode))
		s := c.status()
		if detail := s.broken()["Program"]; !strings.Contains(detail, want) {
			t.Errorf("status says %q, want %q", detail, want)
		}
		for _, piece := range s.Pieces {
			if strings.Contains(piece.Fix, "run: ") {
				t.Errorf("%s: this can't be run: %q", piece.Name, piece.Fix)
			}
		}
	}
	if os.Geteuid() != 0 { // Root can read everything.
		damage(0o000, "permission denied")
		if output, err := c.run("uninstall", "--yes"); err == nil {
			t.Fatalf("uninstall went on without reading the copy:\n%s", output)
		}
	}
	damage(0o644, " isn't executable")
	c.setup()
	if detail := c.status().broken()["Program"]; detail != "" {
		t.Errorf("after setup, status says %q", detail)
	}
}

func TestCopyCannotBeWritten(t *testing.T) {
	c := newComputer(t)
	folder := filepath.Dir(c.copied())
	setup := []string{"setup", "--yes", "--firefox", firefoxPath}
	for _, shared := range []string{folder, filepath.Dir(folder)} {
		check(t, os.MkdirAll(folder, 0o755))
		check(t, os.Chmod(shared, 0o777))
		c.refuses("other users can change "+shared, setup...)
		check(t, os.Chmod(shared, 0o755))
	}

	// Whoever can write here could make the link lead somewhere else.
	check(t, os.Remove(folder))
	check(t, os.Symlink(t.TempDir(), folder))
	check(t, os.Chmod(filepath.Dir(folder), 0o777))
	c.refuses("other users can change "+filepath.Dir(folder), setup...)
	check(t, os.Chmod(filepath.Dir(folder), 0o755))
	check(t, os.Remove(folder))
	c.setup()

	// The settings move to another profile only after that.
	if os.Geteuid() == 0 {
		t.Skip("needs a user who can't write to the folder")
	}
	contents, err := os.ReadFile(program)
	check(t, err)
	update := filepath.Join(c.home, "update")
	c.write(update, string(contents)+"more", 0o755) // More bytes at the end change only the hash.
	check(t, os.Chmod(folder, 0o555))
	t.Cleanup(func() { os.Chmod(folder, 0o755) })
	other := c.addProfile("other")
	before := c.files()
	output, err := c.command(update, "setup", "--yes", "--profile", other).CombinedOutput()
	if err == nil || !strings.Contains(string(output), "permission denied") {
		t.Errorf("setup: %v\n%s", err, output)
	}
	if !maps.Equal(before, c.files()) {
		t.Error("setup changed something")
	}
}

func TestUninstallWhileTheServiceRuns(t *testing.T) {
	c := newComputer(t)
	c.setup()
	stop := func() { check(t, c.command(filepath.Join(c.bin, "systemctl"), "disable --now").Run()) }

	// The service still runs, but the file that starts it is gone.
	unit := filepath.Join(c.home, ".config/systemd/user", app.Name+".service")
	contents, err := os.ReadFile(unit)
	check(t, err)
	check(t, os.Remove(unit))
	c.refuses("the service is still running", "uninstall", "--yes")
	c.write(unit, string(contents), 0o644)
	stop()

	// The user started another one.
	start := func() func() {
		service := c.command(c.copied(), "serve")
		check(t, service.Start())
		for tries := 0; strings.Contains(c.status().broken()["Port"], "not running"); tries++ {
			if tries == 100 {
				t.Fatal("the service doesn't start")
			}
			time.Sleep(50 * time.Millisecond)
		}
		return func() { service.Process.Kill(); service.Wait() }
	}
	kill := start()
	if output, err := c.run("uninstall", "--yes"); err == nil || !strings.Contains(output, "the service is still running") {
		t.Errorf("uninstall: %v\n%s", err, output)
	}
	kill()

	// Without systemd, nothing is removed before the user stops it.
	c.setup()
	stop()
	c.write(filepath.Join(c.bin, "systemctl"), "#!/bin/sh\nexit 1\n", 0o755)
	kill = start()
	c.refuses("the service is still running", "uninstall", "--yes")
	kill()
	if output, err := c.run("uninstall", "--yes"); err != nil || strings.Contains(output, "Something uses port") {
		t.Errorf("uninstall: %v\n%s", err, output)
	}

	// Without its key, uninstall can't ask the service.
	c.setup()
	kill = start()
	check(t, os.Remove(filepath.Join(c.profile, app.Name, "link-key")))
	if output, err := c.run("uninstall", "--yes"); err != nil || !strings.Contains(output, "Something uses port") {
		t.Errorf("uninstall: %v\n%s", err, output)
	}
	kill()
}
