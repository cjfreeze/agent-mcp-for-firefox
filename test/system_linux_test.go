package test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

const (
	configFolder = "/etc/firefox"
	accelerator  = "ctrl"
)

// programFolder is the folder that setup takes for this Firefox.
var programFolder = filepath.Dir(firefoxPath)

func configHome(home string) string { return filepath.Join(home, ".config") }

func profilesIn(home string) string { return filepath.Join(home, ".mozilla/firefox") }

func programIn(home string) string { return filepath.Join(home, ".local/share", app.Name, app.Name) }

func homeVariables(home string) []string {
	return []string{"HOME=" + home, "XDG_CONFIG_HOME=" + configHome(home), "XDG_DATA_HOME=" + filepath.Join(home, ".local/share")}
}

// prepare lets kill end every process of this Firefox.
func (b *browser) prepare(firefox *exec.Cmd) {
	// Without a usable libsecret, Firefox keeps the key for cards in the profile
	// and not in the keyring of whoever runs the tests.
	libraries := b.TempDir()
	b.write(filepath.Join(libraries, "libsecret-1.so.0"), "")
	firefox.Env = append(firefox.Env, "LD_LIBRARY_PATH="+libraries)
	firefox.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func configFiles() (map[string]string, error) {
	found := map[string]string{}
	return found, addFiles(found, configFolder)
}

func configFolders() ([]string, error) { return pathsIn(configFolder, "") }

func removeConfigFiles() error {
	paths, err := configFolders()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	for _, path := range paths {
		err = errors.Join(err, os.RemoveAll(path))
	}
	return err
}

func autostartFile(home string) string {
	return filepath.Join(configHome(home), "systemd/user", app.Name+".service")
}

// inTerminal runs a command in a terminal of its own.
func (c *computer) inTerminal(args ...string) *exec.Cmd {
	return c.command("script", "-qec", strings.Join(args, " "), "/dev/null")
}

// addPrograms puts stand-ins on the PATH.
func (c *computer) addPrograms() { c.write(filepath.Join(c.bin, "systemctl"), systemctl, 0o755) }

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

var turnOffAutostart = []string{"systemctl", "--user", "disable", app.Name + ".service"}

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

// Every Firefox reads the same folder, so another one would load our script instead of its own.
func TestSetupChecksEveryFirefox(t *testing.T) {
	c := newComputer(t)
	other := filepath.Join(c.home, "other")
	foreign := filepath.Join(other, "defaults/pref/other.js")
	c.write(filepath.Join(other, "application.ini"), "[App]\nName=Firefox\nVersion=162.0\n", 0o644)
	c.write(foreign, `pref("general.config.filename", "other.cfg");`, 0o644)
	c.write(filepath.Join(c.addProfile("second"), "compatibility.ini"), "[Compatibility]\nLastPlatformDir="+other+"\n", 0o600)
	c.write(filepath.Join(profilesIn(c.home), "profiles.ini"),
		"[Profile0]\nName=main\nIsRelative=1\nPath=main\n[Profile1]\nName=second\nIsRelative=1\nPath=second\n", 0o600)
	c.refuses(foreign, "setup", "--yes", "--firefox", firefoxPath, "--profile", filepath.Join(profilesIn(c.home), "main"))
}

func TestUninstallWhileTheServiceRuns(t *testing.T) {
	c := newComputer(t)
	c.setup()
	stop := func() { check(t, c.command(filepath.Join(c.bin, "systemctl"), "disable --now").Run()) }

	// The service still runs, but the file that starts it is gone.
	unit := autostartFile(c.home)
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
