package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// profile writes a file like those of N.I.N.A. 3, with other paths around.
func profile(t *testing.T, name, lastUsed, folder string) {
	t.Helper()
	writeFile(t, filepath.Join(os.Getenv("LOCALAPPDATA"), "NINA", "Profiles", name+".profile"),
		`<Profile xmlns="http://schemas.datacontract.org/2004/07/NINA.Profile" xmlns:i="http://www.w3.org/2001/XMLSchema-instance">`+
			`<ApplicationSettings><FilePath>C:\wrong</FilePath></ApplicationSettings><Id>`+name+`</Id>`+
			`<ImageFileSettings><FilePath>`+folder+`</FilePath><FilePattern>$$DATEMINUS12$$\$$IMAGETYPE$$</FilePattern><FileType>FITS</FileType></ImageFileSettings>`+
			`<LastUsed>`+lastUsed+`</LastUsed><Name>Default</Name></Profile>`)
}

func TestFindNINA(t *testing.T) {
	t.Setenv("LOCALAPPDATA", "")
	if got := findNINA(); got != nil {
		t.Errorf("without N.I.N.A.: %q", got)
	}
	base := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(base, "Local"))
	older, newer := filepath.Join(base, "older"), filepath.Join(base, "Fotos & más")
	for _, dir := range []string{older, newer} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	profile(t, "a", "2026-03-01T20:00:00.1234567-06:00", older)
	profile(t, "b", "2026-03-10T20:00:00.1234567-06:00", strings.ReplaceAll(newer, "&", "&amp;")+string(filepath.Separator))
	profile(t, "c", "2026-03-11T20:00:00-06:00", filepath.Join(base, "missing"))
	profile(t, "d", "2026-02-01T20:00:00-06:00", newer) // repeated
	profile(t, "e", "2026-03-12T20:00:00-06:00", "")
	profile(t, "f", "2026-03-13T20:00:00-06:00", "relative")
	writeFile(t, filepath.Join(base, "Local", "NINA", "Profiles", "g.profile"), "<Profile><ImageFileSett") // half written
	if got, want := findNINA(), []string{newer, older}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// With N.I.N.A. in the computer, the first time needs no folder at all.
func TestWindowFindsNINA(t *testing.T) {
	d := twoObjects(t)
	t.Setenv("LOCALAPPDATA", filepath.Join(t.TempDir(), "Local"))
	profile(t, "a", "2026-03-10T20:00:00-06:00", d.src)
	w, _ := d.window("")
	wantTitles(t, must[Review](t)(w.Read(nil)), "M101 (Pinwheel Galaxy)", "M97 (Owl Nebula)")
	if before := files(t, d.src); len(before) != 6 {
		t.Errorf("reading changed the source: %q", before)
	}
}

func TestWindowWarnsAboutOtherFormats(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("")
	if r := must[Review](t)(w.Read([]string{d.src})); len(r.Remarks) != 0 {
		t.Errorf("remarks %q", r.Remarks)
	}
	writeFile(t, filepath.Join(d.src, "LIGHT", "a.xisf"), "x")
	writeFile(t, filepath.Join(d.src, "LIGHT", "b.fits.fz"), "x")
	r := must[Review](t)(w.Read([]string{d.src}))
	if len(r.Remarks) != 1 || !strings.HasPrefix(r.Remarks[0], "2 photos in XISF") {
		t.Errorf("remarks %q", r.Remarks)
	}
	if out := must[Result](t)(w.Transfer([]int{0, 1})); !out.OK {
		t.Errorf("%+v", out)
	}
	wantFiles(t, d.src, "LIGHT/a.xisf", "LIGHT/b.fits.fz", "LIGHT/old.fits")
}
