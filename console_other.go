//go:build !windows

package main

func leaveConsole() {}

func isUnknownTerminal() bool { return false }
