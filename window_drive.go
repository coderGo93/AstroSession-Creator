//go:build window && windowtest

package main

import (
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// An automatic run of the real window: ASTRO_DRIVE is a folder with drive.js,
// which clicks on the page, and where its reports are written. Never released.
// window/check uses it in the releases.

var chosenFolders int

// Report writes what the script saw.
func (w *Window) Report(name, text string) {
	_ = os.WriteFile(filepath.Join(os.Getenv("ASTRO_DRIVE"), name), []byte(text), 0644)
}

// Chosen counts how many times the folder dialog was opened.
func (w *Window) Chosen() int { return chosenFolders }

// Unplug hides or returns the fake drive given as the first argument.
func (w *Window) Unplug(out bool) error {
	drive := os.Args[1]
	if out {
		return os.Rename(drive, drive+"-unplugged")
	}
	return os.Rename(drive+"-unplugged", drive)
}

// Close asks the window to close, as its button does.
func (w *Window) Close() { w.view.Close() }

// Size changes the window.
func (w *Window) Size(width, height int) { w.view.SetSize(width, height) }

func init() {
	instanceID += ".check"                                       // it can run next to the real one
	pickFolder = func(*Window, string, string) (string, error) { // the dialog of the system cannot be clicked
		chosenFolders++
		return os.Getenv("ASTRO_PHOTOS"), nil
	}
	adjustWindow = func(o *application.WebviewWindowOptions) {
		o.Mac.Appearance = application.NSAppearanceNameAqua
		if os.Getenv("ASTRO_THEME") == "dark" {
			o.Mac.Appearance = application.NSAppearanceNameDarkAqua
		}
	}
	windowOpened = func(w *Window) {
		script, err := os.ReadFile(filepath.Join(os.Getenv("ASTRO_DRIVE"), "drive.js"))
		if err != nil {
			panic(err)
		}
		w.view.OnWindowEvent(events.Common.WindowRuntimeReady, func(*application.WindowEvent) { w.view.ExecJS(string(script)) })
	}
}
