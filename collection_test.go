package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestReadCollection(t *testing.T) {
	d := newDrive(t)
	w := func(path, filter, seconds string) {
		writeFITS(t, filepath.Join(d.root, filepath.FromSlash(path)), "x", "FILTER  = '"+filter+"'", "EXPTIME =  "+seconds)
	}
	w(asiair+"M101 (Pinwheel)/2026/Mar/Night_17/Lights/a.fit", "RGB", "3600.")
	w(asiair+"M101 (Pinwheel)/2026/Mar/Night_17/Lights/b.fit", "HaO3", "300.")
	w(asiair+"M101 (Pinwheel)/2026/Mar/Night_17/Flats/f.fit", "rgb", "1.")
	w(asiair+"M101 (Pinwheel)/PixInsight/master.fit", "RGB", "9000.")
	w(asiair+"Rejected/M101 (Pinwheel)/2026/Mar/Night_17/Lights/r.fit", "RGB", "9000.")
	w(ninaDir+"NGC_5457/2026/Apr/Night_01/Lights/a.fits", "RGB", "60.") // M101
	w(ninaDir+"NGC_5457/2026/Apr/Night_01/Flats/f.fits", "", "1.")
	w(ninaDir+"M97 (Owl Nebula)/2026/Feb/Night_02/Lights/a.fits", "", "120.")
	writeFile(t, filepath.Join(d.root, filepath.FromSlash(ninaDir+"M97 (Owl Nebula)/2026/Feb/Night_02/Lights/bad.fits")), "broken")

	places, err := libraryPlaces(filepath.Join(d.root, libraryName))
	if err != nil {
		t.Fatal(err)
	}
	before := tree(t, d.root)
	got, unreadable, err := readCollection(places, testZone, func(int) {})
	if err != nil || unreadable != 1 {
		t.Fatalf("unreadable = %d, %v", unreadable, err)
	}
	day := func(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }
	old, new := filepath.Join("Asiair", "ASI2600MC Pro"), filepath.Join("NINA", "ASI2600MC Pro")
	want := []collected{
		{Name: "M101 (Pinwheel)", Nights: 2, Last: day(3, 31), NoFlats: []string{"Night_17 Mar 2026, 16 to 17: HaO3"},
			Places: []placeTotal{{old, 2, exposures{"RGB": 3600, "HaO3": 300}, nil, "", nil, nil}, {new, 1, exposures{"RGB": 60}, nil, "", nil, nil}}, Rejected: 1},
		{Name: "M97 (Owl Nebula)", Nights: 1, Last: day(2, 1), NoFlats: []string{"Night_02 Feb 2026, 1 to 2: unknown filter"},
			Places: []placeTotal{{new, 1, exposures{"": 120}, nil, "", nil, nil}}},
	}
	for n, c := range got { // their own test
		got[n].RejectedIn = nil
		for i := range c.Places {
			c.Places[i].Shots, c.Places[i].Dir, c.Places[i].Extra = nil, "", nil
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if after := tree(t, d.root); !reflect.DeepEqual(before, after) {
		t.Errorf("reading changed the drive: %v", after)
	}
}

func TestTypingAllShowsTheCollectionAndAsksAgain(t *testing.T) {
	d := newDrive(t)
	d.photo("a.fits", byNINA, "ZWO ASI2600MC Pro")
	library := filepath.Join(d.root, libraryName)
	for name, offers := range map[string][]offer{"without offers": nil, "with offers": {{Captures: []string{d.src}}}} {
		shown := 0
		_, sources := askCaptures(answers("all\nALL\n"+d.src+"\n\n"), library, testZone, offers, &logsFolder{}, func() { shown++ })
		if shown != 2 || !reflect.DeepEqual(sources, []string{d.src}) {
			t.Errorf("%s: shown %d times, sources %v", name, shown, sources)
		}
	}
}

// Every line of a panel has the same width, whatever it holds.
func TestPanelIsAligned(t *testing.T) {
	colors := useColor
	defer func() { useColor = colors }()
	for _, useColor = range []bool{false, true} {
		out := captureOutput(t, func() {
			showPanel("M101", "", []string{"short", paint(bold, "color"), "ñandú ×3 " + gauge(0.01, 10), ""})
			showPanel(strings.Repeat("long ", 40), "note", []string{paint(red, strings.Repeat("wide", 40))})
		})
		for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
			if got := width(line); got != panelWidth+2 {
				t.Errorf("color %v: width %d, want %d: %q", useColor, got, panelWidth+2, line)
			}
		}
	}
}

func captureOutput(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout := os.Stdout
	os.Stdout = w
	f()
	os.Stdout = stdout
	w.Close()
	var b bytes.Buffer
	if _, err := io.Copy(&b, r); err != nil {
		t.Fatal(err)
	}
	return b.String()
}
