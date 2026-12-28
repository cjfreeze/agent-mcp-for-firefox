//go:build !windows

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

const programSuffix = ""

// checkAccount has nothing to do: a home folder of their own keeps the tests apart.
func checkAccount() error { return nil }

func kill(firefox *exec.Cmd) { syscall.Kill(-firefox.Process.Pid, syscall.SIGKILL) }

func checkPrivate(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	check(t, err)
	want := fs.FileMode(0o600)
	if info.IsDir() {
		want = 0o700
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s has mode %v", path, got)
	}
}

// unreachable returns a folder that nobody can look into.
func unreachable(t *testing.T) string {
	parent := t.TempDir()
	folder := filepath.Join(parent, "profile")
	check(t, os.Mkdir(folder, 0o700))
	check(t, os.Chmod(parent, 0))
	t.Cleanup(func() { check(t, os.Chmod(parent, 0o700)) })
	return folder
}

// sudo stands in for the real one: it makes the folder writable for one command.
const sudo = `#!/bin/sh
echo "$@" >>"$0.log"
chmod 755 "$4" && "$@"
code=$?
chmod 555 "$4"
exit $code
`

func TestSetupAsks(t *testing.T) {
	c := newComputer(t)
	second := c.addProfile("second")
	c.write(filepath.Join(profilesIn(c.home), "profiles.ini"),
		"[Profile0]\nName=main\nIsRelative=1\nPath=main\n[Profile1]\nName=second\nIsRelative=1\nPath=second\n", 0o600)
	answer := func(command, answers string) string {
		terminal := c.inTerminal(append([]string{program}, strings.Fields(command)...)...)
		input, writer, err := os.Pipe()
		check(t, err)
		defer input.Close()
		defer writer.Close() // Not earlier: on macOS, script passes on the end of its input before the input.
		writer.WriteString(answers)
		terminal.Stdin = input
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

func TestOnlyOwnAutostartIsRemoved(t *testing.T) {
	c := newComputer(t)
	c.setup()
	path := autostartFile(c.home)
	entry, err := os.ReadFile(path)
	check(t, err)
	c.uninstall()
	if _, err := os.Stat(path); err == nil {
		t.Error("uninstall left its own autostart file")
	}
	c.write(path, string(entry), 0o644)
	c.setup()
	c.setup()
	if output := c.uninstall(); !strings.Contains(output, "turns off the service. "+path+" stays") {
		t.Errorf("uninstall printed:\n%s", output)
	}
	c.kept(path, string(entry))
	if _, err := os.Stat(filepath.Join(c.bin, "pid")); err == nil {
		t.Error("the service still runs")
	}
}

func TestUnreadableAutostartFileStays(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read every file")
	}
	c := newComputer(t)
	path := autostartFile(c.home)
	c.write(path, "mine", 0o200)
	output, err := c.run("setup", "--yes", "--firefox", firefoxPath)
	if err == nil || !strings.Contains(output, "can't read "+path) {
		t.Errorf("setup: %v\n%s", err, output)
	}
	check(t, os.Chmod(path, 0o600))
	c.kept(path, "mine")
	if len(filesIn(c.files(), configFolder)) > 0 {
		t.Error("setup changed something")
	}
}

func TestAutostartTurnedOff(t *testing.T) {
	c := newComputer(t)
	c.setup()
	check(t, c.command(filepath.Join(c.bin, turnOffAutostart[0]), turnOffAutostart[1:]...).Run())
	if detail := c.status().broken()["Autostart"]; !strings.Contains(detail, "is turned off") {
		t.Errorf("status says %q", detail)
	}
	c.setup()
	if detail, isBroken := c.status().broken()["Autostart"]; isBroken {
		t.Errorf("after the repair, status says %q", detail)
	}
}

// keepFromRemoval makes a file impossible to remove until the test ends.
func keepFromRemoval(t *testing.T, path string) {
	if os.Geteuid() == 0 {
		t.Skip("root can remove every file")
	}
	folder := filepath.Dir(path)
	check(t, os.Chmod(folder, 0o555))
	t.Cleanup(func() { check(t, os.Chmod(folder, 0o755)) })
}

// unquoted undoes the quotes around a path that has a space in it.
func unquoted(output string) string { return strings.ReplaceAll(output, "'", "") }

func TestOnlyTheCopyIsElevated(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("needs a user who can't write to the folder")
	}
	c := newComputer(t)
	check(t, os.Chmod(configFolder, 0o555))
	t.Cleanup(func() { check(t, os.Chmod(configFolder, 0o755)) })
	c.write(filepath.Join(c.bin, "sudo"), "#!/bin/sh\nexit 1\n", 0o755)
	output, err := c.run("setup", "--yes", "--firefox", firefoxPath)
	if err == nil || !strings.Contains(unquoted(output), "sudo "+c.copied()+" system-files --folder "+configFolder+" --write=true\n") {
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
		if !strings.HasPrefix(line, c.copied()+" system-files --folder "+configFolder+" --write=") {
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
	if err != nil || !strings.Contains(unquoted(output), c.copied()+" fill --tab TAB") || strings.Contains(output, cached) {
		t.Fatalf("setup from the cache: %v\n%s", err, output)
	}
	unit, err := os.ReadFile(autostartFile(c.home))
	check(t, err)
	if strings.Contains(string(unit), cached) || !strings.Contains(string(unit), c.copied()) {
		t.Errorf("the service starts another program:\n%s", unit)
	}
	check(t, os.Remove(cached))
	if detail := c.status().detail("Program"); detail != app.Version+", "+c.copied() {
		t.Errorf("status says %q", detail)
	}

	// Whichever version is started, the installed one answers.
	recordPath := filepath.Join(configHome(c.home), app.Name, "setup.json")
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
	recordPath := func(c *computer) string { return filepath.Join(configHome(c.home), app.Name, "setup.json") }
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
	pipe := filepath.Join(configHome(c.home), app.Name, "setup.json.new")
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
	programs := filepath.Dir(programIn(""))
	for _, linked := range []string{"", filepath.Dir(programs), programs, filepath.Join(configHome(""), app.Name), filepath.Join(profilesIn(""), "main", app.Name)} {
		t.Run(linked, func(t *testing.T) {
			c := newComputer(t)
			link, target := filepath.Join(c.home, linked), filepath.Join(t.TempDir(), "target")
			check(t, os.MkdirAll(link, 0o700))
			check(t, os.Rename(link, target))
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
		real, err := filepath.EvalSymlinks(shared) // On macOS, the folder for temporary files is behind a link.
		check(t, err)
		c.refuses("other users can change "+real, setup...)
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

func TestFillCommandHidesTyping(t *testing.T) {
	s := startSites(t)
	b := start(t, allowAll)
	p := b.page(s.url("localhost", "/login"))
	c := &computer{T: t, home: b.home}
	terminal := c.inTerminal(program, "fill", "--tab", p.tab, "--field", p.ref(`textbox "Code"`))
	var output lockedBuffer
	terminal.Stdout = &output
	input, err := terminal.StdinPipe()
	check(t, err)
	check(t, terminal.Start())
	b.eventually("the question", func() bool { return strings.Contains(output.String(), "Value") })
	input.Write([]byte(typed + "\n"))
	check(t, terminal.Wait())
	if !strings.Contains(output.String(), "Filled.") || p.valueOf("code") != typed {
		t.Errorf("the terminal showed %q", output.String())
	}
	b.keepsSecrets(output.String())
}
