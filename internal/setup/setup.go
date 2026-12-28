// Package setup installs into Firefox, checks the installation and removes it.
package setup

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/config"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/link"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/service"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

//go:embed config.txt
var defaultConfig []byte

const (
	startTime   = 5 * time.Second
	connectTime = 3 * time.Second
)

func Setup(args []string) error {
	flags := flag.NewFlagSet(app.Name+" setup", flag.ExitOnError)
	firefoxOption := flags.String("firefox", "", "the program `folder` of the Firefox to use")
	profileOption := flags.String("profile", "", "the `folder` of the profile to use")
	yes := flags.Bool("yes", false, "don't ask for confirmation. Stops if files are in the way that setup didn't write")
	replace := flags.Bool("replace-changed", false, "replace files that setup didn't write, or that were changed since")
	flags.Parse(args)
	switch {
	case flags.NArg() > 0:
		return fmt.Errorf("setup doesn't know what %q means. See: %s setup -h", flags.Arg(0), app.Name)
	case program.IsElevated():
		return errors.New("run setup as yourself, not as administrator. It asks for administrator rights when it needs them")
	case !*yes && !canAsk():
		return errors.New("there is no terminal to ask questions in. Add --yes to go ahead without them")
	}

	old, err := state.Load()
	if err != nil && !errors.Is(err, state.ErrNotSetUp) {
		return err
	}
	if program.IsOlder(app.Version, old.Program.Version) {
		if *yes {
			return fmt.Errorf("version %s is installed, and this is version %s. To go back to the older version, run setup without --yes", old.Program.Version, app.Version)
		}
		fmt.Printf("Version %s is installed. This replaces it with the older version %s.\n\n", old.Program.Version, app.Version)
	}
	chosen, err := chooseFirefox(*firefoxOption, old.Firefox)
	if err != nil {
		return err
	}
	profile, err := chooseProfile(*profileOption, old.Profile, chosen)
	if err != nil {
		return err
	}
	if err := foreignAutoConfig(chosen.folder); err != nil {
		return err
	}

	record := old
	previous, next := configFolder(old.Firefox), configFolder(chosen.folder)
	if old.Firefox != "" && previous != next && !sameFolder(previous, next) {
		if unchanged, changed := compare(previous, slices.Collect(maps.Keys(old.Files)), old.Files, nil); len(unchanged)+len(changed) > 0 {
			return fmt.Errorf("the script is still in %s. To use another Firefox, run uninstall first. Nothing was changed", previous)
		}
		record.Files, record.Folders = nil, nil
	}
	record.Profile, record.Firefox = profile.folder, chosen.folder
	if record.Program.Path == "" {
		if record.Program.Path, err = programPath(); err != nil {
			return err
		}
	}
	isMoving := old.Profile != "" && old.Profile != record.Profile
	if isMoving && !isFree(string(record.Dir())) {
		return fmt.Errorf("%s exists already. Move it away first. Nothing was changed", record.Dir())
	}
	inTheWay, err := filesInTheWay(record)
	if err != nil {
		return err
	}
	fmt.Printf("%v\n%v\n\n", chosen, profile)
	if err := explain(record); err != nil {
		return err
	}
	if !*yes {
		if ok, err := confirm("Continue?"); err != nil || !ok {
			return errors.Join(err, errors.New("stopped. Nothing was changed"))
		}
	}
	if len(inTheWay) > 0 && !*replace {
		list := "Setup didn't write these, or they were changed since:\n  " + strings.Join(inTheWay, "\n  ")
		if *yes {
			return fmt.Errorf("%s\nNothing was changed. To replace them, add --replace-changed", list)
		}
		fmt.Println(list)
		if ok, err := confirm("Replace them?"); err != nil || !ok {
			return errors.Join(err, errors.New("stopped. Nothing was changed"))
		}
	}

	if isMoving { // Until the settings have moved, the record names their old place.
		record.Profile = old.Profile
	}
	if err := installProgram(&record); err != nil {
		return err
	}
	if isMoving {
		record.Profile = profile.folder
		if err := moveOwnFiles(record, old.Profile); err != nil {
			return err
		}
	}
	if err := writeOwnFiles(&record); err != nil {
		return err
	}
	changed, err := writeFirefoxFiles(&record)
	if err != nil {
		return err
	}
	if err := runService(&record); err != nil {
		return err
	}

	settings, err := config.Load(record.Dir())
	if err != nil {
		return err
	}
	fmt.Printf("\nAdd this to your agent's MCP configuration:\n\n%s\n", clientConfig(settings))
	if settings.TokenRequired {
		fmt.Printf("The token is %s\n", settings.Token)
	}
	command := program.Invoke(record.Program.Path)
	fmt.Printf("\nTo fill a secret into a page without showing it to the agent:\n\n  %s | %s fill --tab TAB --field REF\n", printSecret, command)
	if changed || !isLoaded(record.Dir()) {
		fmt.Printf("\nRestart Firefox to finish. Then check with: %s status\n", command)
	}
	return nil
}

func chooseFirefox(option, recorded string) (installation, error) {
	if option != "" {
		folder, err := filepath.Abs(option)
		if err != nil {
			return installation{}, err
		}
		folder = firefoxFolder(folder)
		if info, err := os.Stat(folder); err == nil && !info.IsDir() {
			folder = filepath.Dir(folder)
		}
		return openFirefox(folder)
	}
	if recorded != "" {
		if found, err := openFirefox(recorded); err == nil {
			return found, nil
		}
	}
	usable, problems := findFirefoxes(findProfiles())
	if len(usable) == 0 {
		problems = append(problems, errors.New("no usable Firefox was found. If it is in an unusual place, add --firefox and its folder"))
		return installation{}, errors.Join(problems...)
	}
	return choose("Firefox", "--firefox", usable)
}

func chooseProfile(option, recorded string, chosen installation) (profile, error) {
	if option != "" {
		folder, err := filepath.Abs(option)
		if err != nil {
			return profile{}, err
		}
		return openProfile(folder)
	}
	if recorded != "" {
		if found, err := openProfile(recorded); err == nil {
			return found, nil
		}
	}
	profiles := findProfiles()
	usedHere := slices.DeleteFunc(slices.Clone(profiles), func(p profile) bool { return !sameFolder(p.firefox, chosen.folder) })
	if len(usedHere) > 0 {
		profiles = usedHere
	}
	if len(profiles) == 0 {
		return profile{}, errors.New("no profile was found. Start this Firefox once, then run setup again")
	}
	return choose("profile", "--profile", profiles)
}

func sameFolder(a, b string) bool {
	one, err := os.Stat(a)
	if err != nil {
		return false
	}
	other, err := os.Stat(b)
	return err == nil && os.SameFile(one, other)
}

// explain says what setup writes, and why it needs the rights for it.
func explain(record state.Record) error {
	recordPath, err := state.RecordPath()
	if err != nil {
		return err
	}
	folder := configFolder(record.Firefox)
	fmt.Println("Setup writes:")
	if len(problemsIn(folder)) > 0 {
		fmt.Printf(`  %s
  %s
  %s (%d files)
      The script that Firefox runs. Firefox loads such scripts only from its own
      folders, so this step may need %s. It reaches every user
      and every Firefox that reads this folder. Each loads only one such script.
      Ours does nothing outside the profile above.
`, filepath.Join(folder, autoConfigFile), filepath.Join(folder, configFile),
			filepath.Join(folder, app.Name)+string(filepath.Separator), len(firefox.Files())-2, needed)
	}
	fmt.Printf("  %s\n      A copy of this program, which everything uses from then on.\n", record.Program.Path)
	fmt.Printf("  %s\n      Your settings, the token, a private key and a log. Existing ones are kept.\n",
		string(record.Dir())+string(filepath.Separator))
	if hasAutostart() {
		path, err := autostartPath()
		if err != nil {
			return err
		}
		fmt.Printf("  %s\n      Starts the service when you log in.\n", path)
	}
	fmt.Printf("  %s\n      What setup did, for status and uninstall.\n\n", recordPath)
	return nil
}

// filesInTheWay lists files that setup would overwrite or remove although it
// didn't write them as they are.
func filesInTheWay(record state.Record) ([]string, error) {
	folder := configFolder(record.Firefox)
	_, paths := compare(folder, namesOf(record), record.Files, firefox.Files())
	for i, name := range paths {
		paths[i] = filepath.Join(folder, name)
	}
	if isInTheWay, err := isProgramInTheWay(record); err != nil {
		return nil, err
	} else if isInTheWay {
		paths = append(paths, record.Program.Path)
	}
	if !hasAutostart() {
		return paths, nil
	}
	path, err := autostartPath()
	if err != nil {
		return nil, err
	}
	contents, err := findAutostart(path)
	if err != nil {
		return nil, err
	}
	if contents != nil && state.Hash(contents) != record.Autostart && !bytes.Equal(contents, autostartEntry(record.Program.Path)) {
		paths = append(paths, path)
	}
	return paths, nil
}

// findAutostart reads the entry that starts the service, or returns nil if there is none.
func findAutostart(path string) ([]byte, error) {
	contents, err := readAutostart(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("can't read %s: %w", path, err)
	}
	return contents, nil
}

// isFree reports whether nothing is at a path, or only an empty folder.
func isFree(path string) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return errors.Is(err, fs.ErrNotExist)
	}
	entries, err := os.ReadDir(path)
	return info.IsDir() && err == nil && len(entries) == 0
}

// moveOwnFiles takes the settings along to another profile. The record names
// both profiles until that is done, so that a failure can't lose them.
func moveOwnFiles(record state.Record, previous string) error {
	record.Previous = previous
	if err := record.Save(); err != nil {
		return err
	}
	os.Remove(string(record.Dir())) // An empty folder would stop the move.
	err := os.Rename(string(state.InProfile(previous)), string(record.Dir()))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// writeOwnFiles creates what is missing in the profile. It keeps the token.
func writeOwnFiles(record *state.Record) error {
	dir := record.Dir()
	if err := os.MkdirAll(string(dir), 0o700); err != nil {
		return err
	}
	if err := makePrivate(string(dir)); err != nil {
		return err
	}
	if record.ProfileFiles == nil {
		record.ProfileFiles = map[string]string{}
	}
	write := func(path string, contents []byte) error {
		record.ProfileFiles[filepath.Base(path)] = state.Hash(contents)
		if err := record.Save(); err != nil {
			return err
		}
		return os.WriteFile(path, contents, 0o600)
	}
	if _, err := os.Stat(dir.Log()); errors.Is(err, fs.ErrNotExist) {
		record.ProfileFiles[filepath.Base(dir.Log())] = ""
	}
	if _, err := os.Stat(dir.Config()); errors.Is(err, fs.ErrNotExist) {
		if err := write(dir.Config(), defaultConfig); err != nil {
			return err
		}
	}
	if !config.HasToken(dir) {
		if err := write(dir.Token(), newSecret()); err != nil {
			return err
		}
	}
	if _, err := link.ReadKey(dir.LinkKey()); err != nil {
		if err := write(dir.LinkKey(), newSecret()); err != nil {
			return err
		}
	}
	for _, path := range []string{dir.Config(), dir.Token(), dir.LinkKey()} {
		if err := makePrivate(path); err != nil {
			return err
		}
	}
	return record.Save()
}

func newSecret() []byte {
	secret := make([]byte, 32)
	rand.Read(secret)
	return []byte(hex.EncodeToString(secret) + "\n")
}

// writeFirefoxFiles reports whether anything had to change. The record is
// saved before the files are written, so that uninstall can clean up after a
// failure. It leaves out files that were already there.
func writeFirefoxFiles(record *state.Record) (bool, error) {
	folder := configFolder(record.Firefox)
	files := firefox.Files()
	var stale []string
	for name := range record.Files {
		if _, current := files[name]; !current {
			stale = append(stale, name)
		}
	}
	missing := differentFiles(folder)
	if len(stale) == 0 && len(missing) == 0 {
		return false, nil
	}

	for _, name := range foldersOf(files) {
		if _, err := os.Stat(filepath.Join(folder, name)); errors.Is(err, fs.ErrNotExist) && !slices.Contains(record.Folders, name) {
			record.Folders = append(record.Folders, name)
		}
	}
	written := map[string]string{}
	for name, contents := range files {
		if _, isRecorded := record.Files[name]; isRecorded || slices.Contains(missing, name) {
			written[name] = state.Hash(contents)
		}
	}
	planned := maps.Clone(written)
	maps.Copy(planned, record.Files)
	record.Files = planned
	if err := record.Save(); err != nil {
		return false, err
	}
	if err := changeFiles(record.Program.Path, folder, true, stale); err != nil {
		return false, err
	}
	if problems := problemsIn(folder); len(problems) > 0 {
		return false, errors.New(strings.Join(problems, "\n"))
	}
	record.Files = written
	return true, record.Save()
}

// runService starts the service and waits until it answers, or says how to
// start it. A file that already does this is not recorded as setup's own.
func runService(record *state.Record) error {
	if !hasAutostart() {
		fmt.Printf("\nThis system has no systemd for users, so the service can't start by itself. If it runs already, stop it. Then start it with: %s serve\n", program.Invoke(record.Program.Path))
		return nil
	}
	path, err := autostartPath()
	if err != nil {
		return err
	}
	contents := autostartEntry(record.Program.Path)
	existing, err := findAutostart(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(existing, contents) {
		record.Autostart = state.Hash(contents)
		if err := record.Save(); err != nil {
			return err
		}
		if err := writeAutostart(path, contents); err != nil {
			return err
		}
	}
	if err := startService(record.Program.Path, record.Dir()); err != nil {
		return err
	}
	for deadline := time.Now().Add(startTime); ; time.Sleep(100 * time.Millisecond) {
		_, err := service.Ask(record.Dir())
		if err == nil {
			return nil
		}
		if time.Now().After(deadline) {
			reason := whyNotRunning(record.Dir(), err)
			// A port in use can also mean that our service was only slow.
			if _, err := service.Ask(record.Dir()); err == nil {
				return nil
			}
			return fmt.Errorf("the service did not start: %w", reason)
		}
	}
}

// isLoaded reports whether Firefox runs this version of the script. An open
// Firefox needs a moment to connect again after the service restarts.
func isLoaded(dir state.Dir) bool {
	for deadline := time.Now().Add(connectTime); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		status, err := service.Ask(dir)
		if err != nil || status.Firefox.Version != "" {
			return err == nil && status.Firefox.Version == app.Version
		}
	}
	return false
}

// whyNotRunning looks for a likely reason that the service can't be reached.
func whyNotRunning(dir state.Dir, err error) error {
	settings, configErr := config.Load(dir)
	if configErr != nil {
		return configErr
	}
	loopback := netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), settings.LinkPort)
	for setting, address := range map[string]netip.AddrPort{"port": settings.AddrPort(), "link_port": loopback} {
		listener, listenErr := service.Listen(address)
		if listenErr != nil {
			return service.DescribeListenError(listenErr, address, setting)
		}
		listener.Close()
	}
	return err
}

func clientConfig(settings config.Endpoint) string {
	address := settings.AddrPort()
	if address.Addr().IsUnspecified() {
		address = netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), address.Port())
	}
	server := map[string]any{"type": "http", "url": "http://" + address.String() + "/mcp"}
	if settings.TokenRequired {
		server["headers"] = map[string]string{"Authorization": "Bearer " + settings.Token}
	}
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetIndent("", "  ")
	encoder.Encode(map[string]any{"mcpServers": map[string]any{"firefox": server}})
	return text.String()
}
