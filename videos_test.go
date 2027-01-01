package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func init() { spareDrives = func() []string { return nil } } // never look at the real ones

// serFile has the header that Siril and SER Player read.
func serFile(t *testing.T, path, camera string, local time.Time) {
	t.Helper()
	header := make([]byte, serHeaderLength)
	copy(header, "LUCAM-RECORDER")
	copy(header[82:], camera)
	if !local.IsZero() {
		wall := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), local.Minute(), local.Second(), 0, time.UTC)
		binary.LittleEndian.PutUint64(header[162:], uint64(wall.Unix()*ticksPerSecond+ticksToUnixEpoch))
	}
	writeFile(t, path, string(header)+path)
}

const asiairText = "[ZWO ASI2600MC Pro]\nBin = 1\nDuration=15 Sec\n"

func TestVideoFromItsMetadata(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My captures")
	changed := time.Date(2026, 3, 11, 23, 0, 0, 0, testZone)
	recorded := time.Date(2026, 3, 11, 1, 30, 0, 0, testZone)
	const named = "2026-02-10-230148-Jupiter-Bin1 -4.5C"
	writeFile(t, filepath.Join(dir, "Video", named+".avi"), "a")
	writeFile(t, filepath.Join(dir, "Video", named+".avi.txt"), asiairText)
	writeFile(t, filepath.Join(dir, "Video", named+"_thn.jpg"), "b")
	writeFile(t, filepath.Join(dir, "Video", "2026-02-10-230148-Jupiter-Bin1_-5.tif"), "stacked")
	serFile(t, filepath.Join(dir, "2026-03-11", "Saturn", "01_30_00.ser"), "ZWO ASI585MC Pro", recorded)
	writeFile(t, filepath.Join(dir, "2026-03-11", "Saturn", "01_30_00.CameraSettings.txt"), "[ZWO ASI585MC Pro]\nGain=252")
	serFile(t, filepath.Join(dir, "x", "01_30.ser"), "ZWO ASI585MC Pro", time.Time{}) // nothing is known but the camera
	serFile(t, filepath.Join(dir, "x", "01_30_05.ser"), "\x01\x02", recorded)
	writeFile(t, filepath.Join(dir, "x", "01_30_05.txt"), "FireCapture v2.7\nCamera=ZWO ASI585MC")
	writeFile(t, filepath.Join(dir, "x", "holiday.avi"), "c")
	writeFile(t, filepath.Join(dir, "x", "cut.ser"), "LUCAM")
	_ = filepath.WalkDir(dir, func(path string, _ os.DirEntry, _ error) error { return os.Chtimes(path, changed, changed) })

	res := must[scanResult](t)(scanCaptures(dir, testZone, func(int) {}))
	got := make(map[string]string)
	for _, v := range res.Videos {
		sure := ""
		if v.Sure {
			sure = " sure"
		}
		got[filepath.Base(v.Path)] = strings.Join([]string{v.Program, v.Camera, v.Object + sure, v.Taken.Format("2 Jan 15:04"), plural(len(v.Beside), "file")}, "|")
	}
	want := map[string]string{
		named + ".avi": "Asiair|ZWO ASI2600MC Pro|Jupiter sure|10 Feb 23:01|2 files",
		"01_30_00.ser": "SharpCap|ZWO ASI585MC Pro|Saturn sure|11 Mar 01:30|1 file",
		"01_30.ser":    "SharpCap|ZWO ASI585MC Pro|x|11 Mar 23:00|0 files",
		"01_30_05.ser": "FireCapture||x|11 Mar 01:30|1 file",
		"holiday.avi":  "||x|11 Mar 23:00|0 files",
		"cut.ser":      "SharpCap||x|11 Mar 23:00|0 files",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%v\nwant\n%v", got, want)
	}
	if res.Ignored != 1 { // the picture that was stacked
		t.Errorf("ignored %d", res.Ignored)
	}
}

func TestSolarNames(t *testing.T) {
	for text, want := range map[string]string{"Lunar_mosaic": "Moon", "Júpiter 2": "Jupiter", "SOL": "Sun", "Solaris": "", "M 31": "", "marsh": ""} {
		if got := solarName(text); got != want {
			t.Errorf("%q is %q, want %q", text, got, want)
		}
	}
}

func TestVideoDay(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 3, 11, hour, 0, 0, 0, testZone) }
	for _, c := range []struct {
		object string
		hour   int
		want   int
	}{{"Jupiter", 23, 11}, {"Jupiter", 1, 10}, {"Sun", 10, 11}} {
		if got := videoDay(c.object, at(c.hour)); got.Day() != c.want {
			t.Errorf("%s at %d: day %d, want %d", c.object, c.hour, got.Day(), c.want)
		}
	}
}

func TestVideosDir(t *testing.T) {
	d := newDrive(t)
	d.mkdir("AstroPhotography/NINA/ASI585MC Pro/Objects")
	d.mkdir("AstroPhotography/Asiair/ASI2600MC Pro/Videos/Luna")
	lib := library{Root: filepath.Join(d.root, libraryName)}
	for _, c := range []struct{ program, camera, object, want string }{
		{"Asiair", "ZWO ASI2600MC Pro", "Moon", "Asiair/ASI2600MC Pro/Videos/Luna"}, // as the user named it
		{"Asiair", "ZWO ASI2600MC Pro", "Mars", "Asiair/ASI2600MC Pro/Videos/Mars"},
		{"SharpCap", "ZWO ASI585MC", "Mars", "SharpCap/ASI585MC Pro/Videos/Mars"}, // the folder that is known
		{"SharpCap", "ZWO ASI174MM", "Mars", "SharpCap/ASI174MM/Videos/Mars"},
	} {
		got := must[string](t)(videosDir(lib, c.program, c.camera, c.object))
		if rel, _ := filepath.Rel(lib.Root, got); filepath.ToSlash(rel) != c.want {
			t.Errorf("%+v goes to %s", c, rel)
		}
	}
}

func TestWindowTransfersVideos(t *testing.T) {
	d := newDrive(t)
	d.shot("LIGHT/m101.fits", "LIGHT", "M 101", "2026-03-10T22:00:00")
	const a, b = "2026-02-10-235900-Jupiter-Bin1 -4.5C", "2026-02-11-000300-Jupiter-Bin1 -4.5C"
	for _, name := range []string{a, b} {
		writeFile(t, filepath.Join(d.src, "Video", name+".avi"), name)
		writeFile(t, filepath.Join(d.src, "Video", name+".avi.txt"), asiairText)
	}
	serFile(t, filepath.Join(d.src, "x", "1.ser"), "", time.Date(2026, 3, 9, 22, 0, 0, 0, testZone))
	w, _ := d.window("")
	before := tree(t, d.root)
	r := must[Review](t)(w.Read([]string{d.src}))
	if len(r.Objects) != 1 || len(r.Extras) != 2 || r.Extras[0].Sure || r.Extras[1].Count != 2 || r.Extras[1].When != "10 February 2026" {
		t.Fatalf("review %+v", r.Extras)
	}
	if !reflect.DeepEqual(before, tree(t, d.root)) {
		t.Error("the review changed the drive")
	}
	for name, bad := range map[string][]ChosenExtra{"no camera": {{0, "Mars", ""}}, "no object": {{0, " ", "ASI585MC"}}, "twice": {{1, "", ""}, {1, "", ""}}, "not there": {{2, "", ""}}} {
		if _, err := w.Transfer(nil, bad...); err == nil {
			t.Errorf("accepted: %s", name)
		}
	}
	// Only some videos, and no object: the rest stays and is offered again.
	out := must[Result](t)(w.Transfer(nil, ChosenExtra{N: 1}))
	const day = "AstroPhotography/Asiair/ASI2600MC Pro/Videos/Jupiter/2026/February/10/"
	d.wants(day+a+".avi", day+a+".avi.txt", day+b+".avi", day+b+".avi.txt")
	if !out.OK || out.Files != 4 || out.Left != 1 || !reflect.DeepEqual(out.Rest, []string{"1 video"}) || !reflect.DeepEqual(out.Arrived, []Arrived{{"Jupiter", "2 videos"}}) {
		t.Errorf("result %+v", out)
	}
	wantFiles(t, d.src, "LIGHT/m101.fits", "x/1.ser")
	checkHistory(t, filepath.Join(d.root, libraryName, historyFile), map[string]int{"moved": 4})

	var rows []int
	w.onStep = func(s Step) { rows = append(rows, s.Object) }
	must[Review](t)(w.Look(0))
	out = must[Result](t)(w.Transfer([]int{0}, ChosenExtra{0, "marte", "ZWO ASI585MC Pro"}))
	d.wants(m101Night+"Lights/m101.fits", "AstroPhotography/SharpCap/ASI585MC Pro/Videos/Mars/2026/March/09/1.ser")
	if !out.OK || out.Left+len(out.Rest) != 0 || rows[0] != 0 || rows[len(rows)-1] != 1 {
		t.Errorf("result %+v, rows %v", out, rows)
	}
	wantFiles(t, d.src)
	c := must[Collection](t)(w.Collection())
	if len(c.Videos) != 2 || c.Videos[0].Name != "Jupiter" || c.Videos[0].Count != 2 || c.Videos[0].Days != 1 || c.Videos[0].With != "ASIAIR, ASI2600MC Pro" {
		t.Errorf("collection %+v", c.Videos)
	}
	// What is filed is not offered again.
	if _, err := w.Read([]string{filepath.Join(d.root, filepath.FromSlash("AstroPhotography/Asiair/ASI2600MC Pro/Videos"))}); err != nil || len(w.parcels) != 0 {
		t.Errorf("offered again: %v, %v", w.parcels, err)
	}
}

// Another drive: the originals leave only after the copy is checked, and one
// that is already there is never replaced.
func TestVideosNeverReplaced(t *testing.T) {
	d := newDrive(t)
	const name = "2026-02-10-235900-Jupiter-Bin1 -4.5C.avi"
	writeFile(t, filepath.Join(d.src, name), "new")
	writeFile(t, filepath.Join(d.src, name+".txt"), asiairText)
	const day = "AstroPhotography/Asiair/ASI2600MC Pro/Videos/Jupiter/2026/February/10/"
	old := filepath.Join(d.root, filepath.FromSlash(day+name))
	writeFile(t, old, "old")
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	if out := must[Result](t)(w.Transfer(nil, ChosenExtra{N: 0})); !out.OK {
		t.Fatalf("result %+v", out)
	}
	if readFile(t, old) != "old" || readFile(t, strings.TrimSuffix(old, ".avi")+"_1.avi") != "new" {
		t.Error("the one that was there was replaced")
	}
}
