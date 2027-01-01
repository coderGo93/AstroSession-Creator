//go:build !darwin && !windows

package main

import "os/exec"

// stayAwake keeps the computer from going to sleep by itself until release is
// called, if it has systemd.
var stayAwake = func() (release func()) {
	return holding(exec.Command("systemd-inhibit", "--what=idle:sleep", "--who=AstroSession", "--why=Moving photos", "cat"))
}
