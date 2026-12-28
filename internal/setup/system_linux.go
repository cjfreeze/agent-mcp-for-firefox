package setup

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// configFolder is where every Firefox on the system looks for our files. It
// survives updates, and also works for Snap, whose own folder is read-only.
func configFolder(string) string { return "/etc/firefox" }

// programPath is where the lasting copy of this program goes. It isn't
// ~/.local/bin, because uv and pipx keep their own link of this name there.
func programPath() (string, error) {
	data := os.Getenv("XDG_DATA_HOME")
	if !filepath.IsAbs(data) {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		data = filepath.Join(home, ".local/share")
	}
	return filepath.Join(data, app.Name, app.Name), nil
}

// firefoxFolders lists where Firefox may be installed.
func firefoxFolders() []string {
	var folders []string
	for _, name := range []string{"firefox", "firefox-esr", "firefox-beta", "firefox-devedition", "firefox-nightly"} {
		if path, err := exec.LookPath(name); err == nil {
			if path, err = filepath.EvalSymlinks(path); err == nil {
				folders = append(folders, filepath.Dir(path))
			}
		}
	}
	for _, pattern := range []string{
		"/opt/firefox*",
		"/usr/lib/firefox*",
		"/usr/lib64/firefox*",
		"/usr/local/firefox*",
		"/usr/local/lib/firefox*",
		snapFolder,
		"/var/lib/flatpak/app/org.mozilla.firefox/current/active/files/lib/firefox",
	} {
		matches, _ := filepath.Glob(pattern)
		folders = append(folders, matches...)
	}
	return folders
}

const snapFolder = "/snap/firefox/current/usr/lib/firefox"

// stableFolder undoes the revision number in a Snap's folder.
func stableFolder(folder string) string {
	if strings.HasPrefix(folder, "/snap/firefox/") {
		return snapFolder
	}
	return folder
}

// profileRoots lists the folders that may hold a profiles.ini.
func profileRoots() []string {
	home, _ := os.UserHomeDir()
	config, _ := os.UserConfigDir()
	return []string{
		filepath.Join(home, ".mozilla/firefox"),
		filepath.Join(config, "mozilla/firefox"),
		filepath.Join(home, "snap/firefox/common/.mozilla/firefox"),
	}
}

const unit = app.Name + ".service"

func autostartPath() (string, error) {
	config, err := os.UserConfigDir()
	return filepath.Join(config, "systemd/user", unit), err
}

func autostartEntry(program string) []byte {
	path := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%").Replace(program)
	return fmt.Appendf(nil, `[Unit]
Description=%s

[Service]
ExecStart="%s" serve
Restart=on-failure
RestartSec=5

[Install]
WantedBy=default.target
`, app.DisplayName, path)
}

func hasAutostart() bool { return systemctl("show", "--property=Version") == nil }

func isAutostartOn() bool { return systemctl("is-enabled", unit) == nil }

func startService(string, state.Dir) error {
	if err := systemctl("daemon-reload"); err != nil {
		return err
	}
	if err := systemctl("enable", unit); err != nil {
		return err
	}
	return systemctl("restart", unit)
}

func stopService(state.Dir) error { return systemctl("disable", "--now", unit) }

func systemctl(args ...string) error {
	output, err := exec.Command("systemctl", append([]string{"--user", "--quiet"}, args...)...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %w. %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return nil
}
