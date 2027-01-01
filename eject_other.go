//go:build !darwin && !windows

package main

import "os/exec"

// The window is only for macOS and Windows.

func driveOf(string) string { return "" }

var canEject = func(string) bool { return false }

func ejector(int, []string) *exec.Cmd { return exec.Command("true") }

func notify(string) {}
