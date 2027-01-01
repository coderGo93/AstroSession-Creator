//go:build !windows

package main

import (
	"path/filepath"
	"syscall"
)

func freeSpace(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil {
		return 0, false
	}
	return int64(st.Bavail) * int64(st.Bsize), true
}

func sameDrive(a, b string) bool {
	var x, y syscall.Stat_t
	return syscall.Stat(a, &x) == nil && syscall.Stat(b, &y) == nil && x.Dev == y.Dev
}

// connectedDrives lists the mounted drives of macOS and Linux.
func connectedDrives() []string {
	var drives []string
	for _, pattern := range []string{"/Volumes/*", "/media/*/*", "/run/media/*/*", "/mnt/*"} {
		found, _ := filepath.Glob(pattern)
		for _, dir := range found {
			if realPath(dir) != "/" { // macOS also lists the system drive
				drives = append(drives, dir)
			}
		}
	}
	return drives
}
