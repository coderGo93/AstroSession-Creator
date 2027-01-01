//go:build !window

package main

// openWindow reports false: this build is the terminal one.
func openWindow() bool { return false }
