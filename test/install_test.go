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
	"testing"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

const autoConfigFile = "defaults/pref/" + app.Name + ".js"

// computer is a home folder with one used profile, and no trace of this program.
type computer struct {
	*testing.T
	home, bin, profile string
}

func newComputer(t *testing.T) *computer {
	c := &computer{T: t, home: t.TempDir(), bin: t.TempDir()}
	check(t, removeConfigFiles())
	t.Cleanup(func() {
		c.run("uninstall", "--yes", "--remove-changed")
		check(t, removeConfigFiles())
		check(t, install())
	})
	c.addPrograms()
	c.profile = c.addProfile("main")
	c.write(filepath.Join(profilesIn(c.home), "profiles.ini"), "[Profile0]\nName=main\nIsRelative=1\nPath=main\n", 0o600)
	return c
}

func (c *computer) addProfile(name string) string {
	folder := filepath.Join(profilesIn(c.home), name)
	c.write(filepath.Join(folder, "user.js"), preferences, 0o600)
	c.write(filepath.Join(folder, "compatibility.ini"), "[Compatibility]\nLastPlatformDir="+programFolder+"\n", 0o600)
	return folder
}

// addFirefox makes a folder that looks like Firefox's program folder.
func (c *computer) addFirefox(folder, name, version string) string {
	folder = filepath.Join(c.home, folder)
	c.write(filepath.Join(folder, "application.ini"), "[App]\nName="+name+"\nVersion="+version+"\n", 0o644)
	return folder
}

func (c *computer) write(path, text string, mode fs.FileMode) {
	c.Helper()
	check(c, os.MkdirAll(filepath.Dir(path), 0o755))
	check(c, os.WriteFile(path, []byte(text), mode))
}

func (c *computer) command(name string, args ...string) *exec.Cmd {
	command := exec.Command(name, args...)
	command.Env = append(os.Environ(), homeVariables(c.home)...)
	command.Env = append(command.Env, "PATH="+c.bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	return command
}

// copied is where setup puts the copy of the program.
func (c *computer) copied() string { return programIn(c.home) }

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

func (c *computer) uninstall(options ...string) string {
	c.Helper()
	output, err := c.run(append([]string{"uninstall", "--yes"}, options...)...)
	if err != nil {
		c.Fatalf("uninstall: %v\n%s", err, output)
	}
	return output
}

func (c *computer) kept(path, contents string) {
	c.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != contents {
		c.Errorf("%s has %q, %v", path, got, err)
	}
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

// files returns every file that setup could touch, with its contents.
func (c *computer) files() map[string]string {
	c.Helper()
	found, err := configFiles()
	check(c, err)
	check(c, addFiles(found, c.home))
	return found
}

func addFiles(found map[string]string, root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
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
		if !strings.Contains(path, app.Name) {
			return nil // On Windows, a running Firefox keeps some of its files locked.
		}
		return err
	})
}

// pathsIn lists what a folder has, as far as the names start with prefix.
func pathsIn(folder, prefix string) ([]string, error) {
	var paths []string
	entries, err := os.ReadDir(folder)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), prefix) {
			paths = append(paths, filepath.Join(folder, entry.Name()))
		}
	}
	return paths, err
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

	if output := c.uninstall("--remove-changed"); strings.Contains(output, " stays") {
		t.Errorf("uninstall printed:\n%s", output)
	}
	for path := range c.files() {
		if strings.Contains(path, app.Name+"-removed-") {
			continue // Windows doesn't delete a running program.
		}
		if _, before := clean[path]; !before && (strings.HasPrefix(path, configFolder) || strings.Contains(path, app.Name)) {
			t.Errorf("uninstall left %s", path)
		}
	}
	if left, err := configFolders(); err != nil || len(left) > 0 {
		t.Errorf("uninstall left %v, %v", left, err)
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

	other := c.addFirefox("other", "Firefox", "162.0")
	foreign = filepath.Join(other, "defaults/pref/other.js")
	c.write(foreign, `pref("general.config.filename", "other.cfg");`, 0o644)
	c.refuses(foreign, setup(other)...)

	c.refuses("too old", setup(c.addFirefox("old", "Firefox", "115.47.0"))...)
	c.refuses("Flatpak", setup(c.addFirefox("flatpak/firefox", "Firefox", "162.0"))...)
	c.refuses("a temporary copy", setup(c.addFirefox("AppTranslocation/firefox", "Firefox", "162.0"))...)
	c.refuses("not the program folder", setup(c.addFirefox("fork", "Forkfox", "162.0"))...)
	c.refuses("not a profile", append(setup(firefoxPath), "--profile", c.home)...)

	second := c.addProfile("second")
	c.write(filepath.Join(profilesIn(c.home), "profiles.ini"),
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

// Setup and uninstall leave alone what setup didn't write.
func TestOnlyOwnFilesAreRemoved(t *testing.T) {
	t.Run("edited settings", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		dir := state.InProfile(c.profile)
		c.write(dir.Config(), "access = never", 0o600)
		if output := c.uninstall(); !strings.Contains(output, dir.Config()) {
			t.Errorf("uninstall printed:\n%s", output)
		}
		c.kept(dir.Config(), "access = never")
		if _, err := os.Stat(dir.Token()); err == nil {
			t.Error("the token is still there")
		}
	})
	t.Run("edited Firefox file", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		path := filepath.Join(configFolder, app.Name, "page/actor.sys.mjs")
		c.write(path, "// mine", 0o644)
		c.uninstall()
		if left := filesIn(c.files(), configFolder); !maps.Equal(left, map[string]string{path: "// mine"}) {
			t.Errorf("uninstall left %v", slices.Collect(maps.Keys(left)))
		}
		if _, err := os.Stat(string(state.InProfile(c.profile))); err == nil {
			t.Error("uninstall left the program's folder in the profile")
		}
	})
	t.Run("edited AutoConfig file", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		path, needed := filepath.Join(configFolder, autoConfigFile), filepath.Join(configFolder, app.Name+".cfg")
		edited := string(firefox.Files()[autoConfigFile]) + "// mine\n"
		c.write(path, edited, 0o644)
		if output := c.uninstall(); !strings.Contains(output, needed+" stays") || strings.Contains(output, "didn't create") {
			t.Errorf("uninstall printed:\n%s", output)
		}
		want := map[string]string{path: edited, needed: string(firefox.Files()[app.Name+".cfg"])}
		if left := filesIn(c.files(), configFolder); !maps.Equal(left, want) {
			t.Errorf("uninstall left %v", slices.Collect(maps.Keys(left)))
		}
		if c.startFirefox(c.profile).hasButton() {
			t.Error("the script still runs")
		}
	})
	t.Run("empty folders", func(t *testing.T) {
		c := newComputer(t)
		c.setup()
		for path := range filesIn(c.files(), configFolder) {
			check(t, os.Remove(path))
		}
		if output := c.uninstall(); !strings.Contains(output, "the empty folders in "+configFolder) {
			t.Errorf("uninstall printed:\n%s", output)
		}
		if folders, err := configFolders(); err != nil || len(folders) > 0 {
			t.Errorf("uninstall left %v, %v", folders, err)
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
		c.uninstall()
		c.kept(edited, "// mine")
		if _, err := os.Stat(filepath.Join(configFolder, app.Name, "tools")); err == nil {
			t.Error("uninstall left an empty folder")
		}
	})
	t.Run("settings from before", func(t *testing.T) {
		c := newComputer(t)
		dir := state.InProfile(c.profile)
		c.write(dir.Config(), "access = never", 0o600)
		c.write(dir.Token(), token, 0o600)
		c.setup()
		c.uninstall()
		c.kept(dir.Config(), "access = never")
		c.kept(dir.Token(), token)
	})
	t.Run("Firefox files from before", func(t *testing.T) {
		c := newComputer(t)
		check(t, install())
		missing := filepath.Join(configFolder, app.Name, "main.sys.mjs")
		check(t, os.Remove(missing))
		before := filesIn(c.files(), configFolder)
		c.setup()
		if output := c.uninstall(); !strings.Contains(output, configFolder) {
			t.Errorf("uninstall printed:\n%s", output)
		}
		if !maps.Equal(before, filesIn(c.files(), configFolder)) {
			t.Error("uninstall didn't leave the Firefox files as they were")
		}
	})
	t.Run("other files in the folder", func(t *testing.T) {
		c := newComputer(t)
		path := state.InProfile(c.profile).Config() + ".new"
		c.write(path, "# mine", 0o600)
		c.setup()
		c.uninstall()
		c.kept(path, "# mine")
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

// Firefox doesn't start if the AutoConfig file is there without the .cfg.
func TestInterruptedFiles(t *testing.T) {
	change := func(folder string, args ...string) {
		t.Helper()
		if output, err := exec.Command(program, append([]string{"system-files", "--folder", folder}, args...)...).CombinedOutput(); err == nil {
			t.Fatalf("%v didn't fail:\n%s", args, output)
		}
	}
	for range 5 {
		folder := t.TempDir()
		check(t, os.MkdirAll(filepath.Join(folder, app.Name+".cfg", "in the way"), 0o755))
		change(folder, "--write=true")
		if _, err := os.Stat(filepath.Join(folder, autoConfigFile)); err == nil {
			t.Fatal("the AutoConfig file is there without the .cfg")
		}
	}

	folder := t.TempDir()
	check(t, exec.Command(program, "system-files", "--folder", folder, "--write=true").Run())
	keepFromRemoval(t, filepath.Join(folder, autoConfigFile))
	change(folder, app.Name+".cfg", autoConfigFile)
	if _, err := os.Stat(filepath.Join(folder, app.Name+".cfg")); err != nil {
		t.Errorf("the .cfg is gone, but not the AutoConfig file: %v", err)
	}
}

func TestInterruptedMove(t *testing.T) {
	c := newComputer(t)
	c.setup()
	first, second := state.InProfile(c.profile), state.InProfile(c.addProfile("second"))
	path := filepath.Join(configHome(c.home), app.Name, "setup.json")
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
	c.uninstall()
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
	checkPrivate(t, string(folder))
}

func TestDamagedRecord(t *testing.T) {
	c := newComputer(t)
	path := filepath.Join(configHome(c.home), app.Name, "setup.json")
	c.write(path, "{", 0o600)
	if detail := c.status().broken()["Setup"]; !strings.Contains(detail, path) {
		t.Errorf("status says %q", detail)
	}
	c.refuses(path, "setup", "--yes", "--firefox", firefoxPath)
	check(t, os.Remove(path))
	c.setup()
}

func filesIn(files map[string]string, folder string) map[string]string {
	maps.DeleteFunc(files, func(path, _ string) bool { return !strings.HasPrefix(path, folder+string(filepath.Separator)) })
	return files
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
