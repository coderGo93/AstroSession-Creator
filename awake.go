//go:build !windows

package main

import "os/exec"

// holding runs a program of the system until release is called. Its input is
// closed too, so that it also ends if this program does. Without it, the
// transfer goes on as always.
func holding(cmd *exec.Cmd) (release func()) {
	input, err := cmd.StdinPipe()
	if err != nil || cmd.Start() != nil {
		return func() {}
	}
	return func() {
		_ = input.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
}
