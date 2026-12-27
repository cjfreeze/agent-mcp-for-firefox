//go:build !linux

package setup

import "errors"

// Setup stops before it needs any of these.
const supported = false

var errUnsupported = errors.New("not supported on this system yet")

func configFolder(firefox string) string { return firefox }
func programPath() (string, error)       { return "", errUnsupported }
func firefoxFolders() []string           { return nil }
func stableFolder(folder string) string  { return folder }
func profileRoots() []string             { return nil }
func makePrivate(string) error           { return errUnsupported }
func isPrivate(string) bool              { return false }
func refuseShared(string) error          { return errUnsupported }
func isElevated() bool                   { return false }
func elevate(string, []string) error     { return errUnsupported }
func autostartPath() (string, error)     { return "", errUnsupported }
func autostartFile(string) []byte        { return nil }
func hasAutostart() bool                 { return false }
func isAutostartOn() bool                { return false }
func startService() error                { return errUnsupported }
func stopService() error                 { return errUnsupported }
