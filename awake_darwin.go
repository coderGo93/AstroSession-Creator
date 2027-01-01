package main

import (
	"os"
	"os/exec"
	"strconv"
)

// stayAwake keeps the computer from going to sleep by itself until release is
// called. Closing the lid still puts it to sleep.
var stayAwake = func() (release func()) {
	return holding(exec.Command("/usr/bin/caffeinate", "-i", "-m", "-w", strconv.Itoa(os.Getpid())))
}
