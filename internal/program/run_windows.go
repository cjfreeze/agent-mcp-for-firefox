package program

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// run runs another program and ends with its exit code. It returns only if the
// other program can't be started.
func run(path string, args []string) error {
	signal.Notify(make(chan os.Signal, 1), os.Interrupt) // The other one gets it too, and decides.
	command := exec.Command(path, args...)
	command.Stdin, command.Stdout, command.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := command.Run()
	if err == nil {
		os.Exit(0)
	}
	var ended *exec.ExitError
	if errors.As(err, &ended) {
		os.Exit(ended.ExitCode())
	}
	signal.Reset(os.Interrupt)
	return err
}

// IsElevated reports whether the user chose "Run as administrator". It is false
// if this computer makes no difference between the two.
func IsElevated() bool {
	const full = 2 // TokenElevationTypeFull
	var kind, size uint32
	err := windows.GetTokenInformation(windows.GetCurrentProcessToken(), windows.TokenElevationType,
		(*byte)(unsafe.Pointer(&kind)), uint32(unsafe.Sizeof(kind)), &size)
	return err == nil && kind == full
}

// Invoke is what to type in PowerShell to run the program at path.
func Invoke(path string) string { return "& '" + strings.ReplaceAll(path, "'", "''") + "'" }
