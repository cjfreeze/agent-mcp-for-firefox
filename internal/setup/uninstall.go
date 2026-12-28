package setup

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/config"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/service"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

func Uninstall(args []string) error {
	flags := flag.NewFlagSet(app.Name+" uninstall", flag.ExitOnError)
	yes := flags.Bool("yes", false, "don't ask for confirmation. Files that were changed since setup stay")
	all := flags.Bool("remove-changed", false, "also remove files that were changed since setup")
	flags.Parse(args)
	switch {
	case flags.NArg() > 0:
		return fmt.Errorf("uninstall doesn't know what %q means. See: %s uninstall -h", flags.Arg(0), app.Name)
	case program.IsElevated():
		return errors.New("run uninstall as yourself, not as administrator. It asks for administrator rights when it needs them")
	case !*yes && !canAsk():
		return errors.New("there is no terminal to ask questions in. Add --yes to go ahead without them")
	}
	record, err := state.Load()
	if errors.Is(err, state.ErrNotSetUp) {
		fmt.Println("Nothing to remove.")
		return nil
	}
	if err != nil {
		return err
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}
	autostart, err := autostartPath()
	if err != nil {
		return err
	}

	folder, dir := configFolder(record.Firefox), record.Dir()
	folders := slices.DeleteFunc(slices.Clone(record.Folders), func(name string) bool {
		_, err := os.Stat(filepath.Join(folder, name))
		return err != nil
	})
	slices.Sort(folders)
	slices.Reverse(folders)
	remove, changed := compare(folder, slices.Sorted(maps.Keys(record.Files)), record.Files, firefox.Files())
	removeOwn, changedOwn := compare(string(dir), slices.Sorted(maps.Keys(record.ProfileFiles)), record.ProfileFiles, nil)
	contents, err := findAutostart(autostart)
	if err != nil {
		return err
	}
	isOurs := contents != nil && record.Autostart != ""
	isFound := !isOurs && bytes.Equal(contents, autostartEntry(record.Program.Path))
	removeEntry := isOurs && state.Hash(contents) == record.Autostart
	changedAutostart := isOurs && !removeEntry
	copied, err := os.ReadFile(record.Program.Path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	isForeign := isLink(record.Program.Path) || copied != nil && (record.Program.WasThere || record.Program.Hash == "")
	isOurCopy := copied != nil && !isForeign
	removeCopy := isOurCopy && state.Hash(copied) == record.Program.Hash
	changedCopy := isOurCopy && !removeCopy

	fmt.Println("Uninstall removes what setup created:")
	onlyFolders := len(remove) == 0 && slices.ContainsFunc(folders, func(name string) bool {
		entries, err := os.ReadDir(filepath.Join(folder, name))
		return err == nil && len(entries) == 0
	})
	switch {
	case len(remove) > 0:
		fmt.Printf("  %d files in %s, which may need %s\n", len(remove), folder, needed)
	case onlyFolders:
		fmt.Printf("  the empty folders in %s, which may need %s\n", folder, needed)
	}
	if removeEntry {
		fmt.Printf("  %s\n", autostart)
	}
	if removeCopy {
		fmt.Printf("  %s\n", record.Program.Path)
	}
	printPaths(string(dir), removeOwn)
	stopsService := (isOurs || isFound) && hasAutostart()
	if !stopsService {
		if err := checkStopped(dir); err != nil {
			return err
		}
	}
	switch {
	case stopsService && isFound:
		fmt.Printf("It also turns off the service. %s stays, because setup didn't create it.\n", autostart)
	case stopsService:
		fmt.Println("It also turns off the service that starts when you log in.")
	}
	fmt.Println()
	if !*yes {
		if ok, err := confirm("Continue?"); err != nil || !ok {
			return errors.Join(err, errors.New("stopped. Nothing was changed"))
		}
	}
	if len(changed)+len(changedOwn) > 0 || changedAutostart || changedCopy {
		fmt.Println("These were changed since setup:")
		printPaths(folder, changed)
		if changedAutostart {
			fmt.Println("  " + autostart)
		}
		if changedCopy {
			fmt.Println("  " + record.Program.Path)
		}
		printPaths(string(dir), changedOwn)
		if !*all && !*yes {
			if *all, err = confirm("Remove them too?"); err != nil {
				return err
			}
		}
		if !*all {
			fmt.Println("They stay. Uninstall won't know them from now on, so delete them yourself if you don't want them.")
		}
	}
	if *all {
		remove, removeOwn, removeEntry = append(remove, changed...), append(removeOwn, changedOwn...), isOurs
		removeCopy = isOurCopy
	}
	_, err = os.Stat(filepath.Join(folder, autoConfigFile))
	keepsConfig := slices.Contains(remove, configFile) && !slices.Contains(remove, autoConfigFile) && !errors.Is(err, fs.ErrNotExist)
	if keepsConfig {
		remove = slices.DeleteFunc(remove, func(name string) bool { return name == configFile })
		fmt.Printf("%s stays, because Firefox doesn't start without it as long as %s is there.\n",
			filepath.Join(folder, configFile), filepath.Join(folder, autoConfigFile))
	}

	// This comes first, because it is the step that can be refused.
	if len(remove) > 0 || onlyFolders {
		if err := changeFiles(self, folder, false, append(remove, folders...)); err != nil {
			return err
		}
	}
	if stopsService {
		if err := stopService(dir); err != nil {
			return err
		}
		if err := checkStopped(dir); err != nil {
			return err
		}
	}
	if removeEntry {
		if err := removeAutostart(autostart); err != nil {
			return err
		}
	}
	if err := removeOwnFiles(dir, removeOwn); err != nil {
		return err
	}
	if removeCopy {
		if err := deleteProgram(record.Program.Path); err != nil {
			return err
		}
	}
	if err := state.Forget(); err != nil {
		return err
	}
	if isForeign {
		fmt.Printf("%s stays, because setup didn't create it.\n", record.Program.Path)
	} else if removeCopy || copied == nil {
		removeFolder(filepath.Dir(record.Program.Path)) // On macOS, the record was in it too.
	}
	left := len(firefox.Files()) - len(differentFiles(folder))
	if keepsConfig {
		left--
	}
	if left > 0 {
		fmt.Printf("%d files stay in %s, because setup didn't create them.\n", left, folder)
	}
	fmt.Println("\nRemoved. If Firefox is open, restart it.")
	return nil
}

// checkStopped finds a service that the user started, which only the user can stop.
func checkStopped(dir state.Dir) error {
	if _, err := service.Ask(dir); err == nil {
		return errors.New("the service is still running. Stop it, then run uninstall again")
	}
	settings, _ := config.Load(dir)
	if conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", settings.LinkPort)); err == nil {
		conn.Close()
		fmt.Printf("Something uses port %d, and uninstall couldn't check whether that is the service. If you started it yourself, stop it: press Ctrl+C where it runs, or end the process %s.\n", settings.LinkPort, app.Name)
	}
	return nil
}

func printPaths(folder string, names []string) {
	for _, name := range names {
		fmt.Println("  " + filepath.Join(folder, name))
	}
}

func removeOwnFiles(dir state.Dir, names []string) error {
	for _, name := range names {
		if err := os.Remove(filepath.Join(string(dir), name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	removeFolder(string(dir))
	return nil
}

func removeFolder(folder string) {
	if err := state.RemoveFolder(folder); err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Printf("%s stays, because it still has files in it or is a link.\n", folder)
	}
}
