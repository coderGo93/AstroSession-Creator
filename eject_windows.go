package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

func driveOf(path string) string {
	letter := filepath.VolumeName(path)
	if len(letter) != 2 || strings.EqualFold(letter, os.Getenv("SystemDrive")) {
		return "" // a network folder or the system drive
	}
	return strings.ToUpper(letter)
}

// canEject reports if it is a USB drive. External SSDs say that they are fixed,
// as the internal ones, so the way in which they are connected is what tells.
var canEject = func(drive string) bool {
	name, err := syscall.UTF16PtrFromString(`\\.\` + drive)
	if err != nil {
		return false
	}
	h, err := syscall.CreateFile(name, 0, syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return false
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	const queryProperty, busTypeAt, usb = 0x2D1400, 28, 7
	var query [3]uint32 // the standard description of the device
	var out [1024]byte
	var n uint32
	err = syscall.DeviceIoControl(h, queryProperty, (*byte)(unsafe.Pointer(&query)), uint32(unsafe.Sizeof(query)), &out[0], uint32(len(out)), &n, nil)
	return err == nil && n > busTypeAt && out[busTypeAt] == usb
}

// The drives go in the environment, never inside the script.
const ejectScript = `
Wait-Process -Id $env:ASTRO_PID -ErrorAction SilentlyContinue
Start-Sleep 1
Add-Type -AssemblyName System.Windows.Forms
foreach ($drive in $env:ASTRO_EJECT.Split('|')) {
  if (-not (Test-Path "$drive\")) { continue }
  $item = (New-Object -ComObject Shell.Application).Namespace(17).ParseName("$drive\")
  if ($item) { $item.InvokeVerb('Eject') }
  for ($i = 0; $i -lt 20 -and (Test-Path "$drive\"); $i++) { Start-Sleep -Milliseconds 500 }
  $text = if (Test-Path "$drive\") { "Windows could not eject $drive. Use the Safely Remove Hardware icon, next to the clock, before disconnecting it." } else { "You can disconnect $drive" }
  [void][System.Windows.Forms.MessageBox]::Show($text, 'AstroSession')
}`

func ejector(pid int, drives []string) *exec.Cmd {
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-WindowStyle", "Hidden", "-Command", ejectScript)
	cmd.Env = append(os.Environ(), "ASTRO_PID="+strconv.Itoa(pid), "ASTRO_EJECT="+strings.Join(drives, "|"))
	const noWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: noWindow}
	return cmd
}

// notify only makes a sound: the window already blinks in the taskbar.
func notify(string) {
	const information = 0x40
	_, _, _ = syscall.NewLazyDLL("user32.dll").NewProc("MessageBeep").Call(information)
}
