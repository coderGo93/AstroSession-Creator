package main

import (
	"os"
	"path/filepath"
	"strings"
)

// Ejecting drives. The program may be running from the drive, so it has to be
// closed first: a small script of the system waits for that and then ejects.

// externalDrives returns the drives of these folders that can be ejected,
// without repeating them.
func externalDrives(folders []string) (drives []string) {
	seen := make(map[string]bool)
	for _, dir := range folders {
		drive := driveOf(realPath(dir))
		if drive == "" || seen[drive] {
			continue
		}
		seen[drive] = true
		if canEject(drive) {
			drives = append(drives, drive)
		}
	}
	return drives
}

// driveName is how the system shows it.
func driveName(drive string) string {
	return strings.TrimSuffix(filepath.Base(drive), string(filepath.Separator))
}

// ejectAfterClosing starts what ejects the drives when this program ends.
var ejectAfterClosing = func(drives []string) error {
	cmd := ejector(os.Getpid(), drives)
	cmd.Dir = os.TempDir() // not in the drive
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
