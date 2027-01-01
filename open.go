package main

import (
	"os/exec"
	"runtime"
)

// openFolder shows a folder in Finder, Explorer or the Linux file manager. The
// tests replace it.
var openFolder = func(path string) error {
	program := map[string]string{"darwin": "open", "windows": "explorer"}[runtime.GOOS]
	if program == "" {
		program = "xdg-open"
	}
	return exec.Command(program, path).Start()
}
