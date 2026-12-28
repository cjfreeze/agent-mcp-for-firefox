package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

// The oldest Firefox the tests run on.
const oldestVersion = 153

type installation struct{ folder, version string }

func (i installation) String() string { return fmt.Sprintf("Firefox %s in %s", i.version, i.folder) }

const useMozillas = "which is not supported. Mozilla's own packages work: https://www.mozilla.org/firefox/"

// unusable maps part of a folder's path to why Firefox can't get our files there.
var unusable = map[string]string{
	"/flatpak/":          "a Flatpak, " + useMozillas,
	"/WindowsApps/":      "a Microsoft Store app, " + useMozillas,
	"/AppTranslocation/": "a temporary copy that macOS made. Move Firefox to the Applications folder and start it from there",
}

// openFirefox checks that a folder holds a Firefox this program works with.
func openFirefox(folder string) (installation, error) {
	for part, reason := range unusable {
		if strings.Contains(filepath.ToSlash(folder), part) {
			return installation{}, fmt.Errorf("the Firefox in %s is %s", folder, reason)
		}
	}
	info := readINI(filepath.Join(folder, "application.ini"))["App"]
	found := installation{folder, info["Version"]}
	if info["Name"] != "Firefox" {
		return found, fmt.Errorf("%s is not the program folder of a Firefox", folder)
	}
	major, _, _ := strings.Cut(found.version, ".")
	if number, _ := strconv.Atoi(major); number < oldestVersion {
		return found, fmt.Errorf("%v is too old. Version %d or newer is needed", found, oldestVersion)
	}
	return found, nil
}

// installedFolders lists every Firefox that can be found, usable or not.
func installedFolders(profiles []profile) []string {
	folders := firefoxFolders()
	for _, profile := range profiles {
		folders = append(folders, profile.firefox)
	}
	seen := map[string]bool{}
	return slices.DeleteFunc(folders, func(folder string) bool {
		real, err := filepath.EvalSymlinks(folder)
		if err != nil || seen[real] || readINI(filepath.Join(folder, "application.ini")) == nil {
			return true
		}
		seen[real] = true
		return false
	})
}

// findFirefoxes returns the usable ones, and why others aren't.
func findFirefoxes(profiles []profile) (usable []installation, problems []error) {
	for _, folder := range installedFolders(profiles) {
		if found, err := openFirefox(folder); err == nil {
			usable = append(usable, found)
		} else {
			problems = append(problems, err)
		}
	}
	return usable, problems
}

// profile is a Firefox profile. firefox is the folder of the Firefox that used it last.
type profile struct{ name, folder, firefox string }

func (p profile) String() string { return fmt.Sprintf("profile %q in %s", p.name, p.folder) }

func openProfile(folder string) (profile, error) {
	used := readINI(filepath.Join(folder, "compatibility.ini"))["Compatibility"]
	if used == nil {
		return profile{}, fmt.Errorf("%s is not a profile that a Firefox has used", folder)
	}
	return profile{filepath.Base(folder), folder, stableFolder(used["LastPlatformDir"])}, nil
}

func findProfiles() []profile {
	var profiles []profile
	for _, root := range profileRoots() {
		for section, values := range readINI(filepath.Join(root, "profiles.ini")) {
			if !strings.HasPrefix(section, "Profile") {
				continue
			}
			folder := filepath.FromSlash(values["Path"])
			if values["IsRelative"] == "1" {
				folder = filepath.Join(root, folder)
			}
			if found, err := openProfile(folder); err == nil {
				found.name = values["Name"]
				profiles = append(profiles, found)
			}
		}
	}
	slices.SortFunc(profiles, func(a, b profile) int { return strings.Compare(a.folder, b.folder) })
	return profiles
}

// foreignAutoConfig finds another AutoConfig setup, which ours would break. It
// looks at every Firefox that would load our files.
func foreignAutoConfig(chosen string) error {
	shared := configFolder(chosen)
	ours := filepath.Join(shared, autoConfigFile)
	patterns := []string{filepath.Join(shared, "defaults/pref/*.js")}
	for _, folder := range append(installedFolders(findProfiles()), chosen) {
		if configFolder(folder) == shared {
			patterns = append(patterns,
				filepath.Join(folder, "defaults/pref/*.js"),
				filepath.Join(folder, "browser/defaults/preferences/*.js"))
		}
	}
	for _, pattern := range patterns {
		matches, err := filepath.Glob(pattern)
		if err != nil {
			return err
		}
		for _, path := range matches {
			text, err := os.ReadFile(path)
			if errors.Is(err, fs.ErrNotExist) {
				continue // A link to a file that is gone, such as one in /etc/firefox.
			}
			if err != nil {
				return err
			}
			if path != ours && strings.Contains(string(text), "general.config.") {
				return fmt.Errorf("there is already a configuration script, set in %s. "+
					"A Firefox loads only one, and %s would replace it. Nothing was changed", path, app.DisplayName)
			}
		}
	}
	return nil
}

// readINI returns the values of each section, or nil if there is no such file.
func readINI(path string) map[string]map[string]string {
	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer file.Close()
	sections := map[string]map[string]string{}
	section := ""
	for lines := bufio.NewScanner(file); lines.Scan(); {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			section = strings.Trim(line, "[]")
			sections[section] = map[string]string{}
		} else if key, value, ok := strings.Cut(line, "="); ok && section != "" {
			sections[section][key] = value
		}
	}
	return sections
}
