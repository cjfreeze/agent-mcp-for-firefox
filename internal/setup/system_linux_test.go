package setup

import (
	"strings"
	"testing"
)

func TestQuoting(t *testing.T) {
	unit := string(autostartFile(`/a b/100%/$x/"q"\p`))
	if want := `ExecStart="/a b/100%%/$x/\"q\"\\p" serve`; !strings.Contains(unit, want+"\n") {
		t.Errorf("want %s in\n%s", want, unit)
	}
	if got := shellQuote("/a b/it's"); got != `'/a b/it'\''s'` {
		t.Errorf("got %s", got)
	}
}
