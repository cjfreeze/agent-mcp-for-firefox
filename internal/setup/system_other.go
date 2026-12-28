//go:build !darwin

package setup

// needed is what the step that writes into Firefox's folder needs.
const needed = "administrator rights"

func firefoxFolder(path string) string { return path }

func isBlocked(error) bool { return false }

func unblock() error { return nil }
