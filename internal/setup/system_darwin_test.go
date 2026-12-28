package setup

import (
	"encoding/xml"
	"testing"
)

func TestAutostartEntry(t *testing.T) {
	const program = `/a b/<&>"'/program`
	var entry struct {
		Arguments []string `xml:"dict>array>string"`
	}
	if err := xml.Unmarshal(autostartEntry(program), &entry); err != nil {
		t.Fatal(err)
	}
	if got := entry.Arguments; len(got) != 2 || got[0] != program || got[1] != "serve" {
		t.Errorf("macOS starts %q", got)
	}
}

func TestFirefoxFolder(t *testing.T) {
	const folder = "/Applications/Firefox.app/Contents/Resources"
	for _, path := range []string{"/Applications/Firefox.app", "/Applications/Firefox.app/Contents/MacOS/firefox", folder} {
		if got := firefoxFolder(path); got != folder {
			t.Errorf("%s leads to %s", path, got)
		}
	}
}
