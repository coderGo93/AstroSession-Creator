package main

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestKeepsTheProfiles(t *testing.T) {
	n := newNINA(t)
	n.profile("EdgeHD8_f10_2600MC")
	now := testNow
	w := n.desk()
	w.now = func() time.Time { return now }
	kept := filepath.Join(n.d.root, libraryName, settingsFolder)
	keep := func() []string {
		t.Helper()
		if err := w.KeepSettings(); err != nil {
			t.Fatal(err)
		}
		if !isFolder(kept) {
			return nil
		}
		return files(t, kept)
	}
	before := tree(t, n.data)
	first := "2026-03-12 09.00/EdgeHD8_f10_2600MC.profile"
	if got := keep(); !reflect.DeepEqual(got, []string{first}) {
		t.Fatalf("copied %v", got)
	}
	if !reflect.DeepEqual(before, tree(t, n.data)) {
		t.Error("the folder of N.I.N.A. changed")
	}
	care := func() (c Care) {
		for _, c = range must[Checkup](t)(w.Checkup()).Care {
			if c.ID == settingsKey {
				return c
			}
		}
		t.Fatal("not in the list")
		return c
	}
	if c := care(); c.Last != "2026-03-12" {
		t.Errorf("care %+v", c)
	}
	// Opening N.I.N.A. only changes when it was used.
	now = now.AddDate(0, 0, 1)
	profile := filepath.Join(n.data, "Profiles", "EdgeHD8_f10_2600MC.profile")
	text := readFile(t, profile)
	writeFile(t, profile, lastUsed.ReplaceAllString(text, "<LastUsed>2026-03-13T01:00:00</LastUsed>"))
	if got := keep(); len(got) != 1 {
		t.Errorf("copied without changes: %v", got)
	}
	writeFile(t, profile, strings.Replace(text, "<Gain>100", "<Gain>0", 1))
	if got := keep(); len(got) != 2 || !strings.Contains(readFile(t, filepath.Join(kept, got[0])), "<Gain>100") {
		t.Errorf("after a change: %v", got)
	}
	// Half written, it is not a copy worth keeping.
	now = now.AddDate(0, 0, 1)
	writeFile(t, profile, text[:len(text)/2])
	if got := keep(); len(got) != 2 {
		t.Errorf("copied half a profile: %v", got)
	}
	if c := must[Checkup](t)(w.Checkup()); c.Problem == "" {
		t.Error("it does not say so")
	}
}

// secondDrive makes the folders of the test be on several drives.
func secondDrive(t *testing.T) (dir string) {
	dir = filepath.Join(t.TempDir(), "Other drive")
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	onSameDrive = func(a, b string) bool { return !contains(dir, a) && !contains(dir, b) }
	t.Cleanup(func() { onSameDrive = sameDrive })
	return dir
}

func TestSecondCopy(t *testing.T) {
	d := twoObjects(t)
	other := secondDrive(t)
	lib := filepath.Join(d.root, libraryName)
	for path, text := range map[string]string{
		"Asiair/ASI2600MC Pro/Bias/b.fit":                            "bias",
		"Asiair/ASI2600MC Pro/Videos/Jupiter/2026/March/10/a.avi":    "video",
		"Asiair/ASI2600MC Pro/Objects/M101 (Pinwheel)/Final/a.jpg":   "one",
		"Asiair/ASI2600MC Pro/Objects/M101 (Pinwheel)/x.fit.partial": "half",
		"Pixinsight/Gaia/big.xpsd":                                   "catalog",
		"Seestar/Subs/M 31_sub/Light_1.fit":                          "seestar",
	} {
		writeFile(t, filepath.Join(lib, filepath.FromSlash(path)), text)
	}
	recorded := testNow.AddDate(0, 0, -2)
	if err := os.Chtimes(filepath.Join(lib, filepath.FromSlash("Asiair/ASI2600MC Pro/Videos/Jupiter/2026/March/10/a.avi")), recorded, recorded); err != nil {
		t.Fatal(err)
	}
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	if out := must[Result](t)(w.Transfer([]int{0, 1})); !out.OK || out.Spare != "" {
		t.Fatalf("%+v", out)
	}
	must[Collection](t)(w.Collection())
	said := func() string {
		t.Helper()
		c := must[Checkup](t)(w.Checkup())
		for _, one := range append(c.Fix, c.Better...) {
			if one.Open == copiedKey {
				return one.Now
			}
		}
		return ""
	}
	if said() != "None" {
		t.Errorf("before: %q", said())
	}

	onStep := func(SpareStep) {}
	if s := must[Spare](t)(w.Spare()); s.Folder != "" {
		t.Errorf("without a folder: %+v", s)
	}
	if _, err := w.CopySpare(onStep); err == nil {
		t.Error("copied without a folder")
	}
	for name, bad := range map[string]string{"same drive": filepath.Join(d.root, "DJ"), "its parent": d.root, "the library": lib, "inside": filepath.Join(lib, "Asiair"), "missing": filepath.Join(other, "no")} {
		if w.UseSpare(bad) == nil {
			t.Errorf("accepted: %s", name)
		}
	}
	if err := w.UseSpare(other); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, other)
	original := tree(t, lib)
	s := must[Spare](t)(w.Spare())
	out := must[SpareResult](t)(w.CopySpare(onStep))
	if s.Files != out.Files || out.Files != 7+4+1+1 || // with the history and the list of sessions
		len(out.Problems) != 0 {
		t.Errorf("asked %+v, copied %+v", s, out)
	}
	if after := tree(t, lib); len(after) != len(original)+1 { // the date
		t.Errorf("the library changed: %v", after)
	}
	to := filepath.Join(other, spareName)
	for _, path := range []string{"Asiair/ASI2600MC Pro/Bias/b.fit", "Seestar/Subs/M 31_sub/Light_1.fit", historyFile,
		strings.TrimPrefix(m101Night, libraryName+"/") + "Lights/m101_1.fits"} {
		if readFile(t, filepath.Join(to, filepath.FromSlash(path))) != readFile(t, filepath.Join(lib, filepath.FromSlash(path))) {
			t.Errorf("different: %s", path)
		}
	}
	for _, no := range []string{"Pixinsight", "Asiair/ASI2600MC Pro/Objects/M101 (Pinwheel)/x.fit.partial"} {
		if _, err := os.Stat(filepath.Join(to, filepath.FromSlash(no))); err == nil {
			t.Errorf("copied: %s", no)
		}
	}
	if said() != "" {
		t.Errorf("after: %q", said())
	}

	// A file that changed is kept next to the older one, and only once.
	picture := filepath.FromSlash("Asiair/ASI2600MC Pro/Objects/M101 (Pinwheel)/Final/a")
	writeFile(t, filepath.Join(lib, picture+".jpg"), "two two")
	out = must[SpareResult](t)(w.CopySpare(onStep)) // with the file of the date
	if out.Files != 2 || readFile(t, filepath.Join(to, picture+".jpg")) != "one" || readFile(t, filepath.Join(to, picture+"_1.jpg")) != "two two" {
		t.Errorf("after a change: %+v", out)
	}
	if s = must[Spare](t)(w.Spare()); s.Files != 0 || s.Ago != "Today" {
		t.Errorf("it lacks something: %+v", s)
	}
	// What was deleted from the library stays in the copy.
	if err := os.Remove(filepath.Join(lib, picture+".jpg")); err != nil {
		t.Fatal(err)
	}
	must[SpareResult](t)(w.CopySpare(onStep))
	if readFile(t, filepath.Join(to, picture+".jpg")) != "one" {
		t.Error("deleted from the copy")
	}

	// Photos of a later night are missing.
	w.nightsMu.Lock()
	w.known.last.night = testNow.AddDate(0, 0, 1)
	w.nightsMu.Unlock()
	if said() != "There are newer photos" {
		t.Errorf("with a newer night: %q", said())
	}

	// In another computer, it is found in the drive.
	w.memory.Spare = ""
	spareDrives = func() []string { return []string{d.root, other} }
	t.Cleanup(func() { spareDrives = func() []string { return nil } })
	if s = must[Spare](t)(w.Spare()); s.Folder != to {
		t.Errorf("not found: %+v", s)
	}
}

func TestSecondCopyInterrupted(t *testing.T) {
	d := newDrive(t)
	other := secondDrive(t)
	lib := filepath.Join(d.root, libraryName)
	for _, name := range []string{"a", "b", "c"} {
		writeFile(t, filepath.Join(lib, "Asiair", "ASI2600MC Pro", "Bias", name+".fit"), name)
	}
	w, _ := d.window("")
	if err := w.UseSpare(other); err != nil {
		t.Fatal(err)
	}
	// Its drive is gone: nothing may be created in its place.
	gone := false
	out := must[SpareResult](t)(w.CopySpare(func(SpareStep) {
		if !gone {
			gone = true
			go w.StopSpare()
			for w.copying.stop == nil {
				time.Sleep(time.Millisecond)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}))
	if !out.Stopped || out.Files != 1 {
		t.Errorf("stopped: %+v", out)
	}
	if done := must[doneChecks](t)(readChecks(lib)); done.Done[copiedKey] != "" {
		t.Error("noted as complete")
	}
	if out = must[SpareResult](t)(w.CopySpare(func(SpareStep) {})); out.Stopped || out.Files != 2 {
		t.Errorf("it goes on: %+v", out)
	}
	if err := os.RemoveAll(other); err != nil { // the fake drive of this test
		t.Fatal(err)
	}
	if _, err := w.CopySpare(func(SpareStep) {}); err == nil {
		t.Error("copied to a drive that is not there")
	}
	if _, err := os.Stat(other); err == nil {
		t.Error("it made a folder in the place of the drive")
	}
}

// A drive that is gone in the middle: no folder is made in its place.
func TestSecondCopyUnplugged(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("an open file keeps its folder there")
	}
	d := newDrive(t)
	other := secondDrive(t)
	for _, name := range []string{"a", "b"} {
		writeFile(t, filepath.Join(d.root, libraryName, "Asiair", "ASI2600MC Pro", "Bias", name+".fit"), name)
	}
	w, _ := d.window("")
	if err := w.UseSpare(other); err != nil {
		t.Fatal(err)
	}
	out := must[SpareResult](t)(w.CopySpare(func(SpareStep) { _ = os.Rename(other, other+" unplugged") }))
	if len(out.Problems) == 0 || out.Files != 0 {
		t.Errorf("%+v", out)
	}
	if _, err := os.Stat(other); err == nil {
		t.Error("it made a folder in the place of the drive")
	}
	if done := must[doneChecks](t)(readChecks(filepath.Join(d.root, libraryName))); done.Done[copiedKey] != "" {
		t.Error("noted as complete")
	}
}

func TestLastNightAndSpace(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	must[Result](t)(w.Transfer([]int{0, 1}))
	must[Collection](t)(w.Collection())
	find := func(title string) (found Check) {
		c := must[Checkup](t)(w.Checkup())
		for _, one := range append(c.Fix, c.Better...) {
			if one.Title == title {
				found = one
			}
		}
		return found
	}
	const flats, space = "Flats of the last night", "Space on the drive"
	if c := find(flats); c.Title != "" {
		t.Errorf("it has flats: %+v", c)
	}
	if c := find(space); c.Title != "" {
		t.Errorf("there is space: %+v", c)
	}
	for _, night := range []string{m101Night, m97Night} {
		if err := os.Remove(filepath.Join(d.root, filepath.FromSlash(night+"Flats/flat.fits"))); err != nil {
			t.Fatal(err)
		}
	}
	must[Collection](t)(w.Collection())
	if c := find(flats); !strings.HasPrefix(c.Now, "None for ") {
		t.Errorf("without flats: %+v", c)
	}
	w.now = func() time.Time { return testNow.AddDate(0, 0, 7) }
	if c := find(flats); c.Title != "" {
		t.Errorf("a week later: %+v", c)
	}
	free, ok := freeSpace(d.root)
	if !ok {
		t.Skip("the free space is not known here")
	}
	w.known.last.each = free / 3
	if c := find(space); c.Now != "About 3 nights" && c.Now != "About 2 nights" {
		t.Errorf("little space: %+v", c)
	}
}
