//go:build !windows

package main

// restrictToOwner is a no-op: os.CreateTemp already creates files with mode 0600.
func restrictToOwner(string) error { return nil }
