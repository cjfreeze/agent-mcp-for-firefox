package test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// On macOS and Windows, our files are inside the folder that an update changes.
func TestFirefoxUpdate(t *testing.T) {
	if os.Getenv("UPDATE") == "" {
		t.Skip("UPDATE isn't set. This needs the network, and an older Firefox that may update itself.")
	}
	c := newComputer(t)
	c.write(filepath.Join(c.profile, "user.js"),
		strings.Replace(preferences, `"app.update.disabledForTesting", true`, `"app.update.disabledForTesting", false`, 1), 0o600)
	c.setup()
	b := c.startFirefox(c.profile)
	b.token = strings.TrimSpace(b.read(b.dir.Token()))
	b.waitUntilConnected()

	const version = "return Services.appinfo.version"
	old := b.js(version)
	b.js(`
		const { AppUpdater } = ChromeUtils.importESModule("resource://gre/modules/AppUpdater.sys.mjs");
		const updater = (window.testUpdater = new AppUpdater());
		updater.addListener((status) => {
			if (status === AppUpdater.STATUS.DOWNLOAD_AND_INSTALL) {
				updater.allowUpdateDownload();
			}
		});
		updater.check();
	`)
	state := ""
	for deadline := time.Now().Add(5 * time.Minute); state != "READY_FOR_RESTART"; time.Sleep(time.Second) {
		state = b.js(`return testUpdater.constructor.STATUS.debugStringFor(testUpdater.status)`)
		if b.js(`return testUpdater.constructor.STATUS.isTerminalStatus(testUpdater.status)`) == "true" && state != "READY_FOR_RESTART" ||
			time.Now().After(deadline) {
			t.Fatalf("Firefox %s didn't update itself: %s", old, state)
		}
	}
	b.js(`setTimeout(() => Services.startup.quit(Services.startup.eForceQuit), 100)`)
	b.firefox.Wait()
	b.stopFirefox()

	b.startFirefox()
	b.waitUntilConnected()
	if now := b.js(version); now == old {
		t.Errorf("Firefox is still %s", now)
	} else {
		t.Logf("Firefox updated itself from %s to %s", old, now)
	}
	if broken := c.status().broken(); len(broken) > 0 {
		t.Errorf("not working: %v", broken)
	}
}
