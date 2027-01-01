package main

import (
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func freeSpace(dir string) (int64, bool) {
	path, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, false
	}
	var free uint64
	ok, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW").Call(
		uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&free)), 0, 0)
	return int64(free), ok != 0
}

func sameDrive(a, b string) bool {
	return strings.EqualFold(filepath.VolumeName(realPath(a)), filepath.VolumeName(realPath(b)))
}

// connectedDrives lists the drives other than the system one.
func connectedDrives() []string {
	var drives []string
	for letter := 'D'; letter <= 'Z'; letter++ {
		if drive := string(letter) + `:\`; isFolder(drive) {
			drives = append(drives, drive)
		}
	}
	return drives
}
