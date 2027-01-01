//go:build window

package main

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The window: it connects the page in window/page with the desk.

//go:embed window/page
var pageFiles embed.FS

type reply struct {
	text string
	ok   bool
}

// Window is what the page can call, besides the desk.
type Window struct {
	desk    *desk
	app     *application.App
	view    *application.WebviewWindow
	moving  atomic.Bool
	replies chan reply
}

// The automatic check of the window replaces these.
var (
	instanceID   = "io.github.codergo93.astrosession"
	adjustWindow = func(*application.WebviewWindowOptions) {}
	windowOpened = func(*Window) {}
	pickFolder   = func(w *Window, title, dir string) (string, error) {
		return w.app.Dialog.OpenFile().CanChooseDirectories(true).CanChooseFiles(false).
			SetTitle(title).SetDirectory(dir).AttachToWindow(w.view).PromptForSingleSelection()
	}
)

func (w *Window) Open() Home { return w.desk.Open() }

func (w *Window) UseLibrary(dir string, create bool) (Home, error) {
	return w.desk.UseLibrary(dir, create)
}
func (w *Window) Read(paths []string) (Review, error)           { return w.desk.Read(paths) }
func (w *Window) Look(night int) (Review, error)                { return w.desk.Look(night) }
func (w *Window) AskAgain(night int) (Review, error)            { return w.desk.AskAgain(night) }
func (w *Window) UseLogs(dir string, night int) (Review, error) { return w.desk.UseLogs(dir, night) }
func (w *Window) Missing(chosen []int, extras []ChosenExtra) (string, error) {
	return w.desk.Missing(chosen, extras...)
}
func (w *Window) Collection() (Collection, error)      { return w.desk.Collection() }
func (w *Window) Photos(night string) ([]Photo, error) { return w.desk.Photos(night) }
func (w *Window) Preview(object string) error          { return w.desk.Preview(object) }
func (w *Window) StopPreview()                         { w.desk.StopPreview() }
func (w *Window) Judge(night string) error             { return w.desk.Judge(night) }
func (w *Window) Note(object string, goal float64, text string) error {
	return w.desk.Note(object, goal, text)
}
func (w *Window) Checkup() (Checkup, error)        { return w.desk.Checkup() }
func (w *Window) Done(id, day string) error        { return w.desk.Done(id, day) }
func (w *Window) Ignore(key string, on bool) error { return w.desk.Ignore(key, on) }
func (w *Window) Copy(text string) bool            { return w.app.Clipboard.SetText(text) }
func (w *Window) KeepSettings() error              { return w.desk.KeepSettings() }
func (w *Window) Spare() (Spare, error)            { return w.desk.Spare() }
func (w *Window) UseSpare(dir string) error        { return w.desk.UseSpare(dir) }
func (w *Window) StopSpare()                       { w.desk.StopSpare() }
func (w *Window) StopJudging()                     { w.desk.judging.halt() }
func (w *Window) Show(path string) error           { return w.desk.Show(path) }
func (w *Window) Quit()                            { w.app.Quit() }

// Choose opens the dialog of the system for the photos, logs or library; ""
// means canceled.
func (w *Window) Choose(what, title string) (string, error) {
	return pickFolder(w, title, w.desk.Near(what))
}

// VerifySpare compares the second copy. Nothing moves meanwhile.
func (w *Window) VerifySpare() (SpareCheck, error) {
	if !w.moving.CompareAndSwap(false, true) {
		return SpareCheck{}, errors.New("wait for the transfer to finish")
	}
	defer w.moving.Store(false)
	r, err := w.desk.VerifySpare(func(s SpareStep) { w.app.Event.Emit("spare", s) })
	if !w.view.IsFocused() && !r.Stopped {
		w.view.Flash(true)
		if err == nil && len(r.Problems) == 0 {
			notify("The second copy is good.")
		} else {
			notify("The check found something. Open the window to see it.")
		}
	}
	return r, err
}

// CopySpare makes the second copy. Nothing else moves meanwhile.
func (w *Window) CopySpare() (SpareResult, error) {
	if !w.moving.CompareAndSwap(false, true) {
		return SpareResult{}, errors.New("wait for the transfer to finish")
	}
	defer w.moving.Store(false)
	r, err := w.desk.CopySpare(func(s SpareStep) { w.app.Event.Emit("spare", s) })
	if !w.view.IsFocused() && !r.Stopped {
		w.view.Flash(true)
		if err == nil && len(r.Problems) == 0 {
			notify("The second copy is ready.")
		} else {
			notify("The second copy is not complete. Open the window to see why.")
		}
	}
	return r, err
}

func (w *Window) Transfer(chosen []int, extras []ChosenExtra) (Result, error) {
	if !w.moving.CompareAndSwap(false, true) {
		return Result{}, errors.New("a transfer is already running")
	}
	defer w.moving.Store(false)
	r, err := w.desk.Transfer(chosen, extras...)
	if !w.view.IsFocused() {
		text := "The transfer stopped. Open the window to see why."
		if err == nil && r.OK {
			text = "Done. Your photos are in place."
		}
		w.view.Flash(true)
		notify(text)
	}
	return r, err
}

// Eject closes the program and ejects the drives.
func (w *Window) Eject() error {
	if w.moving.Load() {
		return errors.New("wait for the transfer to finish")
	}
	if err := w.desk.Eject(); err != nil {
		return err
	}
	w.app.Quit()
	return nil
}

// Answer replies to the question on screen.
func (w *Window) Answer(text string, ok bool) {
	select {
	case w.replies <- reply{text, ok}:
	default: // it was already answered
	}
}

func (w *Window) ask(p prompt) (string, bool) {
	select {
	case <-w.replies: // a late double click is not an answer to this one
	default:
	}
	w.app.Event.Emit("question", p)
	r := <-w.replies
	return r.text, r.ok
}

// serve adds the pictures of the collection to the files of the page.
func (w *Window) serve(page http.Handler) http.Handler {
	return http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/picture" {
			page.ServeHTTP(out, r)
			return
		}
		side, _ := strconv.Atoi(r.URL.Query().Get("side"))
		data, err := w.desk.gallery.get(r.Context(), r.URL.Query().Get("id"), min(max(side, 64), maxPictureSide))
		if err != nil {
			http.Error(out, err.Error(), http.StatusNotFound)
			return
		}
		out.Header().Set("Content-Type", "image/jpeg")
		_, _ = out.Write(data)
	})
}

// mayClose is false while files move; the page tells why.
func (w *Window) mayClose() bool {
	if w.moving.Load() {
		w.app.Event.Emit("busy", true)
		return false
	}
	return true
}

func openWindow() bool {
	page, err := fs.Sub(pageFiles, "window/page")
	if err != nil {
		panic(err) // the files are part of the program
	}
	cwd, _ := os.Getwd()
	start := resolveBaseDir(os.Args[0], cwd)
	if len(os.Args) > 1 && isFolder(os.Args[1]) { // the launcher says where it is
		start = filepath.Clean(os.Args[1])
	}
	w := &Window{replies: make(chan reply, 1)}
	w.desk = newDesk(start, memoryPath(), time.Now, w.ask)
	w.app = application.New(application.Options{
		Name:        "AstroSession",
		Description: "Files the photos of an astrophotography session",
		Services:    []application.Service{application.NewService(w)},
		Assets:      application.AssetOptions{Handler: w.serve(application.BundledAssetFileServer(page))},
		ShouldQuit:  w.mayClose,
		Mac:         application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		// Two windows could move the same files at once.
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: instanceID,
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if w.view != nil {
					w.view.Restore()
					w.view.Focus()
				}
			},
		},
	})
	w.desk.onStep = func(s Step) { w.app.Event.Emit("step", s) }
	w.desk.onCollect = func(files int) { w.app.Event.Emit("collecting", files) }
	w.desk.onNight = func(r NightReport) { w.app.Event.Emit("night", r) }
	w.desk.onOutlook = func(s OutlookStep) { w.app.Event.Emit("preview", s) }
	w.desk.talk.onProgress = func(_ float64, text string) { w.app.Event.Emit("reading", text) }

	options := application.WebviewWindowOptions{
		Title: named("AstroSession"), Width: 880, Height: 740, MinWidth: 640, MinHeight: 540,
		EnableFileDrop: true, BackgroundColour: application.NewRGB(246, 248, 251),
	}
	if w.app.Env.IsDarkMode() { // what is seen until the page is ready
		options.BackgroundColour = application.NewRGB(15, 19, 27)
	}
	options.Mac.WebviewPreferences.TabFocusesLinks.Set(true) // or Tab skips the buttons
	adjustWindow(&options)
	w.view = w.app.Window.NewWithOptions(options)
	w.view.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !w.mayClose() {
			e.Cancel()
		}
	})
	w.view.OnWindowEvent(events.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		w.app.Event.Emit("dropped", e.Context().DroppedFiles())
	})
	windowOpened(w)
	if err := w.app.Run(); err != nil {
		showError("%v", err)
		os.Exit(1)
	}
	return true
}
