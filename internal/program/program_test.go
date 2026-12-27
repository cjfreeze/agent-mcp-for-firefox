package program

import "testing"

func TestIsOlder(t *testing.T) {
	for _, test := range []struct {
		version, other string
		want           bool
	}{
		{"0.9.0", "0.10.0", true},
		{"0.10.0", "0.9.0", false},
		{"0.9.9", "1.0.0", true},
		{"1.0.0", "1.0.0", false},
		{"", "1.0.0", true},
	} {
		if got := IsOlder(test.version, test.other); got != test.want {
			t.Errorf("IsOlder(%q, %q) is %t", test.version, test.other, got)
		}
	}
}

func TestQuote(t *testing.T) {
	for text, want := range map[string]string{"/a/b-c": "/a/b-c", "/a b/it's": `'/a b/it'\''s'`, "/$a": "'/$a'"} {
		if got := Quote(text); got != want {
			t.Errorf("Quote(%q) is %s", text, got)
		}
	}
}
