//go:build !windows

package program

import "testing"

func TestQuote(t *testing.T) {
	for text, want := range map[string]string{"/a/b-c": "/a/b-c", "/a b/it's": `'/a b/it'\''s'`, "/$a": "'/$a'"} {
		if got := Quote(text); got != want {
			t.Errorf("Quote(%q) is %s", text, got)
		}
	}
}
