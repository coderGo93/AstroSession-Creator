package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestEjectOnWindows(t *testing.T) {
	for path, want := range map[string]string{`e:\AstroPhotography`: "E:", `\\asiair\data`: "", os.Getenv("SystemDrive") + `\Users`: ""} {
		if got := driveOf(path); got != want {
			t.Errorf("%s is in %q, want %q", path, got, want)
		}
	}
	if canEject(os.Getenv("SystemDrive")) {
		t.Error("it would eject the system drive")
	}
	// The script runs to the end: that program ended, and there is no drive B:.
	ended := exec.Command("cmd", "/c", "exit")
	if err := ended.Run(); err != nil {
		t.Fatal(err)
	}
	cmd := ejector(ended.Process.Pid, []string{"B:"})
	var problems strings.Builder
	cmd.Stderr = &problems
	if err := cmd.Run(); err != nil || problems.Len() > 0 {
		t.Errorf("%v\n%s", err, problems.String())
	}
}
