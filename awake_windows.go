package main

import (
	"runtime"
	"syscall"
)

// stayAwake keeps the computer from going to sleep by itself until release is
// called. Closing the lid still puts it to sleep.
var stayAwake = func() (release func()) {
	const continuous, systemRequired = 0x80000000, 0x00000001
	set := syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		runtime.LockOSThread() // Windows remembers it for this thread
		defer runtime.UnlockOSThread()
		_, _, _ = set.Call(continuous | systemRequired)
		<-stop
		_, _, _ = set.Call(continuous)
	}()
	return func() { close(stop); <-stopped }
}
