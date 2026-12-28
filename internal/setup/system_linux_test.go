package setup

import (
	"strings"
	"testing"
)

func TestQuoting(t *testing.T) {
	unit := string(autostartEntry(`/a b/100%/$x/"q"\p`))
	if want := `ExecStart="/a b/100%%/$x/\"q\"\\p" serve`; !strings.Contains(unit, want+"\n") {
		t.Errorf("want %s in\n%s", want, unit)
	}
}
