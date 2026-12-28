package program

import (
	"os/exec"
	"strings"
	"testing"
)

func TestInvoke(t *testing.T) {
	system, err := exec.LookPath("cmd.exe")
	if err != nil {
		t.Fatal(err)
	}
	output, err := exec.Command("powershell.exe", "-NoProfile", "-Command", Invoke(system)+" /c echo it works").Output()
	if err != nil || strings.TrimSpace(string(output)) != "it works" {
		t.Errorf("got %q, %v", output, err)
	}
}
