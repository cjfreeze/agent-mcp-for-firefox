package setup

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/cjfreeze/agent-mcp-for-firefox/firefox"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// Firefox doesn't start if the first of these is there without the second.
const (
	autoConfigFile = "defaults/pref/" + app.Name + ".js"
	configFile     = app.Name + ".cfg"
)

// differentFiles names the files of this version that are missing or different.
func differentFiles(folder string) []string {
	var names []string
	for name, contents := range firefox.Files() {
		if found, err := os.ReadFile(filepath.Join(folder, name)); err != nil || !bytes.Equal(found, contents) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// problemsIn describes the files of this version that are missing or different.
func problemsIn(folder string) []string {
	problems := differentFiles(folder)
	for i, name := range problems {
		file := filepath.Join(folder, name)
		problems[i] = file + " is different from this version"
		if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
			problems[i] = file + " is missing"
		} else if err != nil {
			problems[i] = err.Error()
		}
	}
	return problems
}

// namesOf lists the files of this version and those the record has.
func namesOf(record state.Record) []string {
	names := slices.Collect(maps.Keys(firefox.Files()))
	names = slices.AppendSeq(names, maps.Keys(record.Files))
	slices.Sort(names)
	return slices.Compact(names)
}

// compare splits the files that exist into those that are as recorded, or as
// in this version, and the rest.
func compare(folder string, names []string, recorded map[string]string, files map[string][]byte) (unchanged, changed []string) {
	for _, name := range names {
		contents, err := os.ReadFile(filepath.Join(folder, name))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		sum, isRecorded := recorded[name]
		current, isCurrent := files[name]
		if err == nil && (isRecorded && (sum == "" || sum == state.Hash(contents)) || isCurrent && bytes.Equal(contents, current)) {
			unchanged = append(unchanged, name)
		} else {
			changed = append(changed, name)
		}
	}
	return unchanged, changed
}

// foldersOf lists every folder the files need, from the outside in.
func foldersOf(files map[string][]byte) []string {
	needed := map[string]bool{}
	for name := range files {
		for folder := path.Dir(name); !needed[folder]; folder = path.Dir(folder) {
			needed[folder] = true
		}
	}
	return slices.Sorted(maps.Keys(needed))
}

// changeFiles writes all of this version's files if write is set, and removes
// the named ones. If that needs administrator rights, it runs program with them.
func changeFiles(program, folder string, write bool, remove []string) error {
	err := changeFilesHere(folder, write, remove)
	if errors.Is(err, fs.ErrPermission) && !isBlocked(err) {
		err = elevate(program, append([]string{"system-files", "--folder", folder, fmt.Sprintf("--write=%t", write)}, remove...))
	}
	if isBlocked(err) {
		return unblock()
	}
	return err
}

// exitBlocked is how SystemFiles says that administrator rights weren't enough.
const exitBlocked = 3

// SystemFiles is the only command that runs with administrator rights. It can
// change nothing but this program's own files.
func SystemFiles(args []string) error {
	flags := flag.NewFlagSet("system-files", flag.ExitOnError)
	folder := flags.String("folder", "", "Firefox's configuration `folder`")
	write := flags.Bool("write", false, "write this version's files")
	flags.Parse(args)
	err := changeFilesHere(*folder, *write, flags.Args())
	if isBlocked(err) {
		os.Exit(exitBlocked)
	}
	return err
}

func changeFilesHere(folder string, write bool, remove []string) error {
	if !filepath.IsAbs(folder) {
		return errors.New("the folder must be an absolute path")
	}
	files := firefox.Files()
	folders := foldersOf(files)
	for _, name := range remove {
		if !isOurs(name) && !slices.Contains(folders, name) {
			return fmt.Errorf("%s does not belong to this program", name)
		}
	}
	if write {
		if err := makeFolder(os.Mkdir, os.Chmod, folder); err != nil {
			return err
		}
	}
	root, err := os.OpenRoot(folder)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()

	if write {
		for _, name := range folders {
			if name == "." {
				continue
			}
			if err := makeFolder(root.Mkdir, root.Chmod, name); err != nil {
				return err
			}
		}
		names := autoConfigFirst(slices.Sorted(maps.Keys(files)))
		slices.Reverse(names)
		for _, name := range names {
			if err := root.WriteFile(name, files[name], 0o644); err != nil {
				return err
			}
			if err := root.Chmod(name, 0o644); err != nil {
				return err
			}
		}
	}
	for _, name := range autoConfigFirst(remove) {
		removeOne := root.Remove
		if name == "." {
			root.Close() // Windows doesn't remove a folder that is open.
			name, removeOne = folder, os.Remove
		}
		// ErrExist means that something else is in the folder, so it stays.
		if err := removeOne(name); err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	return nil
}

// autoConfigFirst puts autoConfigFile, if it is there, before the other names.
func autoConfigFirst(names []string) []string {
	i := slices.Index(names, autoConfigFile)
	if i < 0 {
		return names
	}
	return append([]string{autoConfigFile}, slices.Delete(slices.Clone(names), i, i+1)...)
}

func isOurs(name string) bool {
	return name == configFile || name == autoConfigFile ||
		strings.HasPrefix(name, app.Name+"/") && path.Clean(name) == name && !strings.Contains(name, `\`)
}

// makeFolder creates a folder that every user can read, whatever the umask.
func makeFolder(mkdir, chmod func(string, fs.FileMode) error, name string) error {
	err := mkdir(name, 0o755)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return chmod(name, 0o755)
}
