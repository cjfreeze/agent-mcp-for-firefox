package setup

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// needed is what the step that writes into Firefox's folder needs.
const needed = "permission from macOS"

const resources = "Contents/Resources"

// configFolder is where this Firefox looks for our files.
func configFolder(firefox string) string { return firefox }

// programPath is where the lasting copy of this program goes.
func programPath() (string, error) {
	config, err := os.UserConfigDir()
	return filepath.Join(config, app.Name, app.Name), err
}

// firefoxFolders lists where Firefox may be installed.
func firefoxFolders() []string {
	home, _ := os.UserHomeDir()
	var folders []string
	for _, parent := range []string{"/Applications", filepath.Join(home, "Applications")} {
		matches, _ := filepath.Glob(filepath.Join(parent, "Firefox*.app", resources))
		folders = append(folders, matches...)
	}
	return folders
}

// firefoxFolder finds the folder with Firefox's files from any path in the app.
func firefoxFolder(path string) string {
	if bundle, _, found := strings.Cut(path+"/", ".app/"); found {
		return filepath.Join(bundle+".app", resources)
	}
	return path
}

func stableFolder(folder string) string { return folder }

// profileRoots lists the folders that may hold a profiles.ini.
func profileRoots() []string {
	config, _ := os.UserConfigDir()
	return []string{filepath.Join(config, "Firefox")}
}

// isBlocked reports whether macOS itself didn't let this terminal change an app.
// A file that needs administrator rights gives a different error.
func isBlocked(err error) bool {
	var ended *exec.ExitError
	return errors.Is(err, syscall.EPERM) || errors.As(err, &ended) && ended.ExitCode() == exitBlocked
}

const appManagement = "x-apple.systempreferences:com.apple.settings.PrivacySecurity.extension?Privacy_AppBundles"

// unblock opens the settings where the user can allow the change.
func unblock() error {
	exec.Command("open", appManagement).Run()
	return errors.New(`macOS doesn't let this terminal change other apps, such as Firefox, unless you allow it.
In System Settings > Privacy & Security > App Management, turn on your terminal app and let it restart.

Then run the same command again to continue. After that you can turn it off again`)
}

func autostartPath() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library/LaunchAgents", app.Name+".plist"), err
}

func autostartEntry(program string) []byte {
	var path bytes.Buffer
	xml.EscapeText(&path, []byte(program))
	return fmt.Appendf(nil, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>%s</string>
	<key>ProgramArguments</key>
	<array>
		<string>%s</string>
		<string>serve</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
</dict>
</plist>
`, app.Name, &path)
}

func hasAutostart() bool { return true }

// isAutostartOn reports whether nobody ran "launchctl disable" for the service.
func isAutostartOn() bool {
	services, err := launchctl("print-disabled", session())
	return err == nil && !isDisabled.MatchString(services)
}

// Older versions of macOS print "true" instead of "disabled".
var isDisabled = regexp.MustCompile(regexp.QuoteMeta(`"`+app.Name+`"`) + ` => (disabled|true)`)

func startService(_ string, dir state.Dir) error {
	if err := stopService(dir); err != nil {
		return err
	}
	path, err := autostartPath()
	if err != nil {
		return err
	}
	if _, err := launchctl("enable", serviceTarget()); err != nil {
		return err
	}
	_, err = launchctl("bootstrap", session(), path)
	return err
}

// stopService waits, because launchd can't start a service that is still ending.
func stopService(state.Dir) error {
	_, err := launchctl("bootout", serviceTarget())
	for deadline := time.Now().Add(startTime); isRunning(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			return errors.Join(errors.New("the service doesn't stop"), err)
		}
	}
	return nil
}

func isRunning() bool {
	_, err := launchctl("print", serviceTarget())
	return err == nil
}

func session() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func serviceTarget() string { return session() + "/" + app.Name }

func launchctl(args ...string) (string, error) {
	output, err := exec.Command("launchctl", args...).CombinedOutput()
	if err != nil {
		err = fmt.Errorf("launchctl %s: %w. %s", strings.Join(args, " "), err, strings.TrimSpace(string(output)))
	}
	return string(output), err
}
