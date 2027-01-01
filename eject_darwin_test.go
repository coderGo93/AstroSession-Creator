package main

import (
	"reflect"
	"testing"
)

func TestDriveOf(t *testing.T) {
	for path, want := range map[string]string{
		"/Volumes/T9/AstroPhotography": "/Volumes/T9", "/Volumes/My drive": "/Volumes/My drive",
		"/Volumes": "", "/Users/a/Volumes/T9": "", "/": "",
	} {
		if got := driveOf(path); got != want {
			t.Errorf("%s is in %q, want %q", path, got, want)
		}
	}
	before := canEject
	t.Cleanup(func() { canEject = before })
	canEject = func(drive string) bool { return drive != "/Volumes/Internal" }
	got := externalDrives([]string{"/Volumes/T9/a", "/Volumes/T9/b", "/Volumes/Internal/a", "/Volumes/ASIAIR/Autorun", "/tmp"})
	if want := []string{"/Volumes/T9", "/Volumes/ASIAIR"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
