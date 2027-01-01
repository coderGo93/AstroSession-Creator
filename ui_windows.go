package main

import (
	"os"
	"syscall"
)

// prepareConsole turns on UTF-8 and colors, off by default in the classic
// Windows console. It returns false if the console does not support colors.
func prepareConsole() bool {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	const utf8, virtualTerminal = 65001, 0x0004
	_, _, _ = kernel32.NewProc("SetConsoleOutputCP").Call(utf8)

	handle := syscall.Handle(os.Stdout.Fd())
	var mode uint32
	if syscall.GetConsoleMode(handle, &mode) != nil {
		return false
	}
	ok, _, _ := kernel32.NewProc("SetConsoleMode").Call(uintptr(handle), uintptr(mode|virtualTerminal))
	return ok != 0
}
