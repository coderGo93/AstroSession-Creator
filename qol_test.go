package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func init() { drives = func() []string { return nil } } // never look at the real ones

// shot writes a fake N.I.N.A. photo of any object, kind and local time.
func (d drive) shot(path, kind, object, local string) {
	d.t.Helper()
	writeFITS(d.t, filepath.Join(d.src, filepath.FromSlash(path)), path, "IMAGETYP= '"+kind+"'", "OBJECT  = '"+object+"'",
		"EXPTIME =  180.", "DATE-LOC= '"+local+"'", "INSTRUME= 'ZWO ASI2600MC Pro'", byNINA)
}

func (d drive) has(path string) bool {
	_, err := os.Stat(filepath.Join(d.root, filepath.FromSlash(path)))
	return err == nil
}

// Only Enter and the two confirmations: everything comes from the photos.
func TestEverythingProposed(t *testing.T) {
	d := newDrive(t)
	d.shot("LIGHT/m101_1.fits", "LIGHT", "M 101", "2026-03-10T22:00:00")
	d.shot("LIGHT/m101_2.fits", "LIGHT", "M 101", "2026-03-10T23:00:00")
	d.shot("LIGHT/m97.fits", "LIGHT", "M 97", "2026-03-11T01:00:00")
	d.shot("FLAT/flat.fits", "FLAT", "", "2026-03-11T07:00:00")
	d.shot("LIGHT/old.fits", "LIGHT", "M 97", "2026-03-01T22:00:00")
	writeFile(t, filepath.Join(d.src, "log", "Autorun_Log_2026-03-10_203000.txt"), "log")

	// folder, no more folders, date, object, logs, yes / another, date, object, yes / no more
	if err := d.run("", d.src+"\n\n\n\n\ny\n"+"y\n\n\ny\n"+"n\n"); err != nil {
		t.Fatal(err)
	}
	const m101, m97 = ninaDir + "M101 (Pinwheel Galaxy)/2026/Mar/Night_11/", ninaDir + "M97 (Owl Nebula)/2026/Mar/Night_11/"
	for _, path := range []string{m101 + "Lights/m101_1.fits", m101 + "Lights/m101_2.fits", m101 + "Flats/flat.fits", m97 + "Lights/m97.fits",
		m97 + "Flats/flat.fits", m101 + "Logs/Autorun_Log_2026-03-10_203000.txt", m97 + "Logs/Autorun_Log_2026-03-10_203000.txt"} {
		if !d.has(path) {
			t.Errorf("missing %s", path)
		}
	}
	// The flats leave with the last object, and the other night stays.
	if got, want := files(t, d.src), []string{"LIGHT/old.fits"}; !reflect.DeepEqual(got, want) {
		t.Errorf("left in the source: %v, want %v", got, want)
	}

	// Next time the folder is remembered; the night and object can be numbers.
	d.shot("LIGHT/new.fits", "LIGHT", "M 101", "2026-03-11T22:00:00")
	if err := d.run("", "\n2\n1\n\ny\nn\n"); err != nil {
		t.Fatal(err)
	}
	if !d.has(ninaDir + "M97 (Owl Nebula)/2026/Mar/Night_02/Lights/old.fits") {
		t.Error("the second night was not transferred")
	}
	if got, want := files(t, d.src), []string{"LIGHT/new.fits"}; !reflect.DeepEqual(got, want) {
		t.Errorf("left in the source: %v, want %v", got, want)
	}

	checkHistory(t, filepath.Join(d.root, libraryName, historyFile), map[string]int{"moved": 6, "copied": 2})
}

func files(t *testing.T, dir string) []string {
	t.Helper()
	var all []string
	if err := walkFiles(dir, func(path string, _ os.FileInfo) {
		rel, _ := filepath.Rel(dir, path)
		all = append(all, filepath.ToSlash(rel))
	}); err != nil {
		t.Fatal(err)
	}
	return all
}

// checkHistory counts what happened and verifies that every file is where the
// history says.
func checkHistory(t *testing.T, path string, want map[string]int) {
	t.Helper()
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(readFile(t, path), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	got := make(map[string]int)
	for _, row := range rows[1:] {
		got[row[1]]++
		readFile(t, row[3])
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("history %v, want %v", got, want)
	}
}

func TestTypedObjectWinsOverProposed(t *testing.T) {
	d := newDrive(t)
	d.shot("LIGHT/a.fits", "LIGHT", "M 101", "2026-03-11T22:00:00")
	before := tree(t, d.root)
	if err := d.run("", d.src+"\n\n\nM97\nn\n\nn\n"); err != nil { // not M97: refused, and then canceled
		t.Fatal(err)
	}
	if after := tree(t, d.root); !reflect.DeepEqual(before, after) {
		t.Errorf("canceled, but the drive changed: %v", after)
	}
}

func TestNightsWithLights(t *testing.T) {
	light := func(object string, night time.Time) capture {
		return capture{Kind: kindLight, Object: object, Night: night}
	}
	bad := light("M 1", date(2026, 3, 9))
	bad.Conflict = true
	got, future := nightsWithLights([]capture{light("M 97", date(2026, 3, 1)), light("M 101", date(2026, 3, 11)), light("M 101", date(2026, 3, 11)),
		light("M 1", date(2026, 3, 13)), light("M 1", time.Time{}), bad, {Kind: kindFlat, Night: date(2026, 3, 5)}}, testNow)
	want := []foundNight{{date(2026, 3, 11), []group{{"M 101", 2}}}, {date(2026, 3, 1), []group{{"M 97", 1}}}}
	if !reflect.DeepEqual(got, want) || future != 1 {
		t.Errorf("got %v, %d future; want %v, 1", got, future, want)
	}
}

func TestOnlyThisObject(t *testing.T) {
	groups := []group{{"M 101", 2}, {"M 97", 3}}
	if got := onlyThisObject(groups, []string{"M101"}); !reflect.DeepEqual(got, map[string]bool{"M 101": true}) {
		t.Errorf("got %v", got)
	}
	if got := onlyThisObject(append(groups, group{"my target", 1}), []string{"M101"}); got != nil {
		t.Errorf("an unknown name may be the same object, but got %v", got)
	}
	if got := onlyThisObject(groups, []string{"M31"}); got != nil {
		t.Errorf("no photos of the object, but got %v", got)
	}
}

func TestFindASIAIR(t *testing.T) {
	d := newDrive(t)
	d.mkdir("usb1/ASIAIR/Autorun/Light/M 101")
	d.mkdir("usb2/Plan/Light")
	d.mkdir("usb3/Plan/2026") // somebody's plans
	at := func(path string) string { return filepath.Join(d.root, filepath.FromSlash(path)) }
	list := func() []string { return []string{at("usb1"), at("usb2"), at("usb3"), at("gone")} }
	if got, want := findASIAIR(list, time.Minute), []string{at("usb1/ASIAIR"), at("usb2")}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	stuck := make(chan bool)
	defer close(stuck)
	if got := findASIAIR(func() []string { <-stuck; return nil }, time.Millisecond); got != nil {
		t.Errorf("got %v", got)
	}
}

func TestMemory(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings", "folders.json")
	nina, asiair, library := filepath.Join(dir, "nina"), filepath.Join(dir, "asiair"), filepath.Join(dir, "T9", libraryName)
	for _, p := range []string{nina, asiair, library} {
		if err := os.MkdirAll(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	m := loadMemory(path)
	m.remember(offer{[]string{nina}, "logs"})
	m.remember(offer{[]string{filepath.Join(dir, "unplugged")}, ""})
	m.remember(offer{[]string{dir}, ""}) // contains the destination
	m.remember(offer{[]string{asiair}, ""})
	m.remember(offer{[]string{nina}, ""}) // keeps its logs

	usb := filepath.Join(dir, "asiair")
	want := []offer{{Captures: []string{usb}}, {[]string{nina}, "logs"}}
	if got := loadMemory(path).offers([]string{usb}, nil, library); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	writeFile(t, path, "{broken")
	if got := loadMemory(path).offers(nil, nil, library); got != nil {
		t.Errorf("broken file: got %v", got)
	}
}

func TestSummarize(t *testing.T) {
	d := newDrive(t)
	base := filepath.Join(d.root, "x")
	for _, p := range []string{"x/M1/2026/Mar/Night_01", "x/M2/2026/Mar/Night_01", "x/M2/2025/Dec/Night_31", "x/M3/PixInsight", "x/Rejected/M1/2026/Apr/Night_09", "x/other"} {
		d.mkdir(p)
	}
	objects, nights, last, err := summarize(base)
	if err != nil || objects != 3 || nights != 2 || !folderDate(last).Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("got %d objects, %d nights, last %v, %v", objects, nights, last, err)
	}
}

func TestOpenFolderOnlyIfAsked(t *testing.T) {
	var opened []string
	real := openFolder
	openFolder = func(path string) error { opened = append(opened, path); return nil }
	defer func() { openFolder = real }()

	d := newDrive(t)
	for i, answer := range []string{"", "n", "y"} {
		d.shot("LIGHT/a"+answer+".fits", "LIGHT", "M 101", "2026-03-11T22:00:00")
		if err := d.run("", d.src+"\n\n\n\n\ny\n"+answer+"\n"); err != nil {
			t.Fatal(err)
		}
		if want := i / 2; len(opened) != want {
			t.Errorf("after %q: opened %v", answer, opened)
		}
	}
	if want := filepath.Join(d.root, filepath.FromSlash(ninaDir+"M101 (Pinwheel Galaxy)/2026/Mar/Night_12")); len(opened) != 1 || opened[0] != want {
		t.Errorf("opened %v, want %s", opened, want)
	}
}

func TestWithoutFlats(t *testing.T) {
	dir := filepath.Join(t.TempDir(), kindFlat)
	writeFITS(t, filepath.Join(dir, "old.fits"), "x", "FILTER  = 'SIIOIII'")
	light := func(f string) copyJob { return copyJob{DestDir: kindLight, Filter: f} }
	flat := func(f string) copyJob { return copyJob{DestDir: kindFlat, Filter: f} }
	tests := []struct {
		name string
		jobs []copyJob
		want []string
	}{
		{"one filter lacks them", []copyJob{light("Triband"), light("HaOIII"), flat("triband")}, []string{"HaOIII"}},
		{"already in the night", []copyJob{light("SIIOIII")}, nil},
		{"flats without filter may be of any", []copyJob{light("HaOIII"), flat("")}, nil},
		{"only flats", []copyJob{flat("HaOIII")}, nil},
	}
	for _, tt := range tests {
		if got := withoutFlats(tt.jobs, dir); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %v, want %v", tt.name, got, tt.want)
		}
	}
	if got := withoutFlats([]copyJob{light("")}, filepath.Join(dir, "missing")); !reflect.DeepEqual(got, []string{"unknown filter"}) {
		t.Errorf("no flats at all: got %v", got)
	}
}

func TestExposures(t *testing.T) {
	dir := t.TempDir()
	night := filepath.Join(dir, "2026", "Mar", "Night_12")
	w := func(path, filter, seconds string) {
		writeFITS(t, filepath.Join(night, path), "x", "FILTER  = '"+filter+"'", "EXPTIME =  "+seconds)
	}
	w("Lights/a.fits", "Triband", "3600.")
	w("Lights/b.fits", "HaOIII", "300.")
	w("Lights/again.fits", "Triband", "180.")
	w("Flats/f.fits", "Triband", "1.2")
	jobs := []copyJob{{Src: "/x/again.fits", DestDir: filepath.Join(night, kindLight), Filter: "Triband", Exposure: 180}}
	s := session{Folders: []objectFolder{{"", dir}, {"", filepath.Join(dir, "new")}}}
	p := plan{Jobs: jobs}
	addExposures(&p, s)
	want := []string{"With what you already have: HaOIII 5m, Triband 1h 03m"}
	if !reflect.DeepEqual(p.Notes, want) {
		t.Errorf("got %q, want %q", p.Notes, want)
	}
}

func TestPlanWarnsAboutMissingFlats(t *testing.T) {
	night := date(2026, 3, 11)
	light := capture{Path: "/x/l.fits", Kind: kindLight, Object: "M 101", Filter: "HaOIII", Exposure: 300, Night: night}
	flat := capture{Path: "/x/f.fits", Kind: kindFlat, Filter: "HaOIII", Night: night}
	s := session{CapturePath: filepath.Join(t.TempDir(), "n"), Night: night, Names: []string{"M101"}, Captures: []capture{light}}
	p := makePlan(answers(""), s, &logsFolder{Asked: true})
	if len(p.Warnings) != 1 || p.Warnings[0].Text != "NO FLATS for: HaOIII" {
		t.Errorf("warnings = %v", p.Warnings)
	}
	s.Captures = append(s.Captures, flat)
	if p := makePlan(answers(""), s, &logsFolder{Asked: true}); len(p.Warnings) != 0 {
		t.Errorf("with flats: warnings = %v", p.Warnings)
	}
}
