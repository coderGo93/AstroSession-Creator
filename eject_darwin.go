package main

import (
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
)

func driveOf(path string) string {
	name, inside := strings.CutPrefix(path, "/Volumes/")
	if name, _, _ = strings.Cut(name, "/"); !inside || name == "" {
		return ""
	}
	return "/Volumes/" + name
}

var externalDevice = regexp.MustCompile(`<key>RemovableMediaOrExternalDevice</key>\s*<true/>`)

var canEject = func(drive string) bool {
	info, err := exec.Command("/usr/sbin/diskutil", "info", "-plist", drive).Output()
	return err == nil && externalDevice.Match(info)
}

// The texts go as arguments, never inside the script.
const say1 = `say1() { osascript -e 'on run argv' -e 'display notification (item 1 of argv) with title "AstroSession" sound name "Glass"' -e 'end run' "$1"; }
`

const ejectScript = say1 + `
pid=$1; shift
while kill -0 "$pid" 2>/dev/null; do sleep 0.2; done
for drive; do
	[ -d "$drive" ] || continue
	for try in 1 2 3; do
		diskutil eject "$drive" && break
		sleep 2
	done
	if [ -d "$drive" ]; then
		osascript -e 'on run argv' -e 'display alert "The drive is still in use" message (item 1 of argv)' -e 'end run' "Close what is open in ${drive##*/} and eject it in Finder before disconnecting it."
	else
		say1 "You can disconnect ${drive##*/}."
	fi
done`

func ejector(pid int, drives []string) *exec.Cmd {
	cmd := exec.Command("/bin/sh", append([]string{"-c", ejectScript, "eject", strconv.Itoa(pid)}, drives...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd
}

// notify shows a notification of the system with a sound.
func notify(text string) {
	cmd := exec.Command("/bin/sh", "-c", say1+`say1 "$1"`, "say", text)
	if cmd.Start() == nil {
		go func() { _ = cmd.Wait() }()
	}
}
