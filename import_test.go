package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var testZone = time.FixedZone("test", -7*3600)

func date(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, testZone) }

// writeFITS creates a fake capture with the given header and some data.
func writeFITS(t *testing.T, path, data string, cards ...string) {
	t.Helper()
	var b strings.Builder
	for _, c := range append(append([]string{"SIMPLE  =                    T"}, cards...), "END") {
		fmt.Fprintf(&b, "%-80s", c)
	}
	for b.Len()%fitsBlockSize != 0 {
		b.WriteByte(' ')
	}
	writeFile(t, path, b.String()+data)
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReadFITSHeader(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.fits")
	cards := []string{"OBJECT  = 'Bode''s / Galaxy'  / name", "EXPTIME =  180. / seconds", "FILTER  = 'HaOIII  '"}
	for i := 0; i < 50; i++ { // push a keyword into a second block
		cards = append(cards, "COMMENT filler")
	}
	writeFITS(t, good, "data", append(cards, "INSTRUME= 'ZWO ASI2600MC Pro'")...)
	h, err := readFITSHeader(good)
	if err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]string{"OBJECT": "Bode's / Galaxy", "EXPTIME": "180.", "FILTER": "HaOIII", "INSTRUME": "ZWO ASI2600MC Pro"} {
		if h[k] != want {
			t.Errorf("%s = %q, want %q", k, h[k], want)
		}
	}
	bad := filepath.Join(dir, "bad.fits")
	writeFile(t, bad, "SIMPLE  = truncated")
	if _, err := readFITSHeader(bad); err == nil {
		t.Error("truncated file accepted")
	}
}

func TestParseNight(t *testing.T) {
	now := time.Date(2026, 1, 2, 9, 0, 0, 0, testZone)
	good := map[string]time.Time{ // folder date typed -> day the night started
		"":            date(2026, 1, 1),
		"1 ene":       date(2025, 12, 31),
		"3 jan":       date(2026, 1, 2),   // tomorrow: finished before midnight
		"31 dic":      date(2025, 12, 30), // not in the future
		"12 feb 2025": date(2025, 2, 11),
		"3 jan 2026":  date(2026, 1, 2),
		"5 August":    date(2025, 8, 4),
		"2025-03-01":  date(2025, 2, 28),
	}
	for in, want := range good {
		got, err := parseNight(in, now)
		if err != nil || !got.Equal(want) {
			t.Errorf("parseNight(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"31 feb 2025", "12", "12 xyz", "x feb", "12 feb 25", "4 jan 2026", "12 mar 2062", "2062-03-12"} {
		if got, err := parseNight(in, now); err == nil {
			t.Errorf("parseNight(%q) accepted as %v", in, got)
		}
	}
}

// Real case: ASIAIR light taken 11 March 21:29 local, filed in Mar/Night_12.
func TestFolderCarriesTheMorningDate(t *testing.T) {
	taken, ok := captureTime(map[string]string{"DATE-OBS": "2026-03-12T04:29:42.310198"}, "", testZone)
	if got := folderDate(nightOf(taken)); !ok || !got.Equal(date(2026, 3, 12)) {
		t.Errorf("folder date = %v", got)
	}
}

func TestLogCoversNight(t *testing.T) {
	night := date(2026, 3, 11)
	at := func(d, h int) time.Time { return time.Date(2026, 3, d, h, 0, 0, 0, testZone) }
	tests := []struct {
		name string
		mod  time.Time
		want bool
	}{
		{"PHD2_GuideLog_2026-03-11_201113.txt", at(12, 5), true},
		{"Autorun_Log_2026-03-12_013000.txt", at(12, 5), true},
		{"20260311-093000-3.1.2.9001.log", at(12, 5), true}, // N.I.N.A. opened in the morning
		{"Autorun_Log_2026-03-10_203726.txt", at(11, 5), false},
		{"Autorun_Log_2026-03-10_203726.txt", at(20, 5), false}, // copied days later
		{"Autorun_Log_2026-03-12_202151.txt", at(13, 5), false},
		{"notes.txt", at(12, 2), true},
		{"notes.txt", at(13, 2), false},
	}
	for _, tt := range tests {
		if got := logCoversNight(tt.name, tt.mod, night); got != tt.want {
			t.Errorf("logCoversNight(%q, %v) = %v", tt.name, tt.mod, got)
		}
	}
}

func TestSplitTargets(t *testing.T) {
	for in, want := range map[string][]string{
		"M81 M82":               {"M81", "M82"},
		"m 101":                 {"M101"},
		"NGC 4236":              {"NGC 4236"},
		"C32 NGC_4656":          {"C32", "NGC_4656"},
		"Orion Nebula":          {"Orion Nebula"},
		"Sh2-155":               {"Sh2-155"},
		"Orion Nebula, NGC1977": {"Orion Nebula", "NGC1977"},
		" , ":                   nil,
	} {
		if got := splitTargets(in); !reflect.DeepEqual(got, want) {
			t.Errorf("splitTargets(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanPath(t *testing.T) {
	tests := []struct{ in, goos, want string }{
		{`/Volumes/T9/M101\ \(Pinwheel\)/Bode\'s `, "darwin", "/Volumes/T9/M101 (Pinwheel)/Bode's"},
		{`'/a b/c'`, "linux", "/a b/c"},
		{`"C:\AstroCapturas\N.I.N.A."`, "windows", `C:\AstroCapturas\N.I.N.A.`},
		{`C:\AstroCapturas\N.I.N.A.`, "windows", `C:\AstroCapturas\N.I.N.A.`},
	}
	for _, tt := range tests {
		if got := cleanPath(tt.in, tt.goos); got != tt.want {
			t.Errorf("cleanPath(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestTransferNeverReplaces(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	writeFile(t, filepath.Join(dest, "a.fit"), "old!")
	src := filepath.Join(dir, "src", "a.fit")
	writeFile(t, src, "new!") // same size, other content
	if _, st, err := transfer(src, dest, false, func(int64) {}); err != nil || st != moved {
		t.Fatalf("got %v, %v", st, err)
	}
	if got := readFile(t, filepath.Join(dest, "a.fit")); got != "old!" {
		t.Errorf("existing file replaced: %q", got)
	}
	if got := readFile(t, filepath.Join(dest, "a_1.fit")); got != "new!" {
		t.Errorf("a_1.fit = %q", got)
	}
	writeFile(t, src, "new!")
	if _, st, err := transfer(src, dest, false, func(int64) {}); err != nil || st != alreadyThere {
		t.Errorf("identical file: got %v, %v", st, err)
	}
	if got := readFile(t, src); got != "new!" {
		t.Errorf("source changed: %q", got)
	}
}

func TestCopyVerifiedKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	src, dest := filepath.Join(dir, "a.fit"), filepath.Join(dir, "b.fit")
	writeFile(t, src, "data")
	old := date(2026, 3, 11)
	if err := os.Chtimes(src, old, old); err != nil {
		t.Fatal(err)
	}
	info, _ := os.Stat(src)
	if err := copyVerified(src, dest, info, func(int64) {}); err != nil {
		t.Fatal(err)
	}
	if readFile(t, src) != "data" || readFile(t, dest) != "data" {
		t.Error("content differs")
	}
	if got, _ := os.Stat(dest); !got.ModTime().Equal(old) {
		t.Errorf("date not kept: %v", got.ModTime())
	}
	if err := copyVerified(src, dest, info, func(int64) {}); err == nil {
		t.Error("existing destination replaced")
	}
}

func nina(object, filter, camera, loc string) []string {
	kind := "LIGHT"
	if object == "" {
		kind = "FLAT"
	}
	return []string{"IMAGETYP= '" + kind + "'", "OBJECT  = '" + object + "'", "FILTER  = '" + filter + "'",
		"INSTRUME= '" + camera + "'", "DATE-LOC= '" + loc + "'", "DATE-OBS= '2001-01-01T00:00:00'"}
}

func choose(t *testing.T, s session, src, answers string) []string {
	t.Helper()
	res, err := scanCaptures(src, testZone, func(int) {})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	p := chooseCaptures(bufio.NewReader(strings.NewReader(answers)), s, res.Captures)
	for _, j := range p.Jobs {
		name := filepath.Base(j.DestDir) + "/" + filepath.Base(j.Src)
		if j.Keep {
			name += " (keep)"
		}
		got = append(got, name)
	}
	return got
}

func TestChooseCaptures(t *testing.T) {
	const big, small = "ZWO ASI2600MC Pro", "ZWO ASI585MC Pro"
	src := t.TempDir()
	w := func(name string, cards []string) { writeFITS(t, filepath.Join(src, name), name, cards...) }
	w("M 101/LIGHT/a.fits", nina("M 101", "Triband", big, "2026-03-11T21:00:00.123"))
	w("M 101/LIGHT/b.fits", nina("M 101", "HaOIII", big, "2026-03-12T02:00:00"))
	w("M 101/LIGHT/next.fits", nina("M 101", "Triband", big, "2026-03-12T21:00:00"))
	w("M 97/LIGHT/c.fits", nina("M 97", "Triband", big, "2026-03-12T03:00:00"))
	w("M 101/FLAT/f.fits", nina("", "Triband", big, "2026-03-12T07:00:00"))
	w("other/LIGHT/d.fits", nina("M 101", "", small, "2026-03-11T22:00:00"))
	w("dark.fits", []string{"IMAGETYP= 'DARK'", "DATE-LOC= '2026-03-11T22:00:00'"})

	s := session{BaseDir: "/x/ASI2600MC Pro/Objects", TargetRoot: "/x/M101", CapturePath: "/x/n", Night: date(2026, 3, 11), Names: []string{"M101"}}
	want := []string{"Lights/a.fits", "Lights/b.fits", "Flats/f.fits (keep)"} // M 97 still needs the flats
	// First camera; Enter accepts the object the user typed.
	if got := choose(t, s, src, "1\n\n"); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	// The other camera does not belong in this folder.
	if got := choose(t, s, src, "2\nn\n"); got != nil {
		t.Errorf("wrong camera accepted: %v", got)
	}
}

func TestChooseCapturesASIAIR(t *testing.T) {
	src := t.TempDir()
	// As written by ASIAIR: UTC only, and a name that differs from the typed one.
	writeFITS(t, filepath.Join(src, "Light", "l.fit"), "l", "IMAGETYP= 'Light   '", "OBJECT  = 'NGC 4631'", "DATE-OBS= '2026-03-12T04:29:42.310198'")
	writeFITS(t, filepath.Join(src, "Flat", "f.fit"), "f", "IMAGETYP= 'Flat    '", "DATE-OBS= '2026-03-12T21:00:00'") // 14:00 next day
	s := session{BaseDir: "/x", TargetRoot: "/x/C32", CapturePath: "/x/n", Night: date(2026, 3, 11), Names: newTarget("C32", lookupCatalog("C32")[0]).Names}
	if got, want := choose(t, s, src, "1\n"), []string{"Lights/l.fit", "Flats/f.fit"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got, want := choose(t, s, src, "0\n"), []string{"Lights/l.fit"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestPathsOverlap(t *testing.T) {
	d := t.TempDir()
	a, b := filepath.Join(d, "a"), filepath.Join(d, "ab")
	for _, p := range []string{a, b} {
		if err := os.Mkdir(p, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if pathsOverlap(a, b) || !pathsOverlap(d, a) || !pathsOverlap(a, d) || !pathsOverlap(a, a) {
		t.Error("wrong overlap")
	}
}

func TestRemoveOriginal(t *testing.T) {
	dir := t.TempDir()
	src, dest := filepath.Join(dir, "src.fit"), filepath.Join(dir, "dest.fit")
	exists := func() bool { _, err := os.Stat(src); return err == nil }
	writeFile(t, src, "data")
	before, _ := os.Stat(src)

	if err := removeOriginal(src, dest, before); err == nil || !exists() {
		t.Fatal("removed without a copy")
	}
	writeFile(t, dest, "dat")
	if err := removeOriginal(src, dest, before); err == nil || !exists() {
		t.Fatal("removed with an incomplete copy")
	}
	if err := removeOriginal(src, src, before); err == nil || !exists() {
		t.Fatal("removed the only copy")
	}
	writeFile(t, dest, "data and more")
	writeFile(t, src, "data and more")
	if err := removeOriginal(src, dest, before); err == nil || !exists() {
		t.Fatal("removed a file that changed")
	}
	before, _ = os.Stat(src)
	if err := removeOriginal(src, dest, before); err != nil || exists() {
		t.Fatalf("original not removed: %v", err)
	}
	if readFile(t, dest) != "data and more" {
		t.Error("copy damaged")
	}
}

func TestRunCopy(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "dest")
	writeFile(t, filepath.Join(dest, "same.fit"), "same")
	for _, n := range []string{"same", "move", "keep", "fail"} {
		writeFile(t, filepath.Join(dir, n+".fit"), n)
	}
	job := func(n, d string, keep bool) copyJob {
		return copyJob{Src: filepath.Join(dir, n+".fit"), DestDir: d, Size: 4, Keep: keep}
	}
	runCopy([]copyJob{job("same", dest, false), job("move", dest, false), job("keep", dest, true),
		job("fail", filepath.Join(dir, "missing"), false)}, nil)

	for n, stays := range map[string]bool{"same": false, "move": false, "keep": true, "fail": true} {
		if _, err := os.Stat(filepath.Join(dir, n+".fit")); (err == nil) != stays {
			t.Errorf("%s: original still there = %v, want %v", n, err == nil, stays)
		}
		if n != "fail" && readFile(t, filepath.Join(dest, n+".fit")) != n {
			t.Errorf("%s: wrong content at destination", n)
		}
	}
}

func TestWrongObjectIsRefused(t *testing.T) {
	src := t.TempDir()
	writeFITS(t, filepath.Join(src, "l.fit"), "l", "IMAGETYP= 'Light   '", "OBJECT  = 'M 97'", "DATE-LOC= '2026-03-11T22:00:00'")
	s := session{BaseDir: "/x", TargetRoot: "/x/M101", CapturePath: "/x/n", Night: date(2026, 3, 11), Names: []string{"M101"}}
	if got := choose(t, s, src, "n\n"); got != nil {
		t.Errorf("got %v", got)
	}
	s.Names = newTarget("Owl Nebula", lookupCatalog("Owl Nebula")[0]).Names
	if got := choose(t, s, src, ""); len(got) != 1 {
		t.Errorf("right object refused: %v", got)
	}
}

func TestCaptureKind(t *testing.T) {
	root := filepath.Join("x", "M 101")
	for _, tt := range []struct {
		header, path      string
		kind              string
		guessed, conflict bool
	}{
		{"LIGHT", "LIGHT/Triband/a.fits", kindLight, false, false},
		{"Flat", "Flat_1.2s_0001.fit", kindFlat, false, false},
		{"Flat Field", "a.fits", kindFlat, false, false},
		{"LIGHT", "FLAT/Triband/a.fits", kindLight, false, true},
		{"FLAT", "Lights/a.fits", kindFlat, false, true},
		{"", "FLAT/Triband/a.fits", kindFlat, true, false},
		{"", "a.fits", kindOther, false, false},
		{"DARK", "LIGHT/a.fits", kindOther, false, false},
	} {
		c := newCapture(root, filepath.Join(root, filepath.FromSlash(tt.path)), 1, map[string]string{"IMAGETYP": tt.header}, testZone)
		if c.Kind != tt.kind || c.Guessed != tt.guessed || c.Conflict != tt.conflict {
			t.Errorf("%q in %s: got %s, guessed %v, conflict %v", tt.header, tt.path, c.Kind, c.Guessed, c.Conflict)
		}
	}
}

func TestDoubtfulCapturesAreNotMoved(t *testing.T) {
	src := t.TempDir()
	w := func(name, kind, exposure string) {
		writeFITS(t, filepath.Join(src, name), name, "IMAGETYP= '"+kind+"'", "OBJECT  = 'M 101'",
			"EXPTIME =  "+exposure, "DATE-LOC= '2026-03-11T22:00:00'")
	}
	w("LIGHT/good.fits", "LIGHT", "180.")
	w("FLAT/wrong.fits", "LIGHT", "180.")
	w("LIGHT/short.fits", "LIGHT", "1.2")
	s := session{BaseDir: "/x", TargetRoot: "/x/M101", CapturePath: "/x/n", Night: date(2026, 3, 11), Names: []string{"M101"}}
	if got, want := choose(t, s, src, "\n"), []string{"Lights/good.fits"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got, want := choose(t, s, src, "y\n"), []string{"Lights/good.fits", "Lights/short.fits"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRunSession(t *testing.T) {
	src, base := t.TempDir(), t.TempDir()
	photo := filepath.Join(src, "LIGHT", "a.fits")
	writeFITS(t, photo, "a", "IMAGETYP= 'LIGHT'", "OBJECT  = 'M 101'", "EXPTIME =  180.", "DATE-LOC= '2026-03-11T22:00:00'")
	root := filepath.Join(base, "M101")
	s := session{Root: base, BaseDir: base, TargetRoot: root, CapturePath: filepath.Join(root, "n"), RejectedPath: filepath.Join(base, "Rejected", "n"),
		Night: date(2026, 3, 11), Names: []string{"M101"}}

	res, err := scanCaptures(src, testZone, func(int) {})
	if err != nil {
		t.Fatal(err)
	}
	s.Captures = res.Captures
	runSession(answers("\nn\n"), s, &logsFolder{})
	if left, _ := os.ReadDir(base); len(left) != 0 {
		t.Errorf("canceled, but it created %v", left)
	}
	if _, err := os.Stat(photo); err != nil {
		t.Errorf("canceled, but the photo is gone: %v", err)
	}

	runSession(answers("\ny\n"), s, &logsFolder{})
	if _, err := os.Stat(filepath.Join(s.CapturePath, "Lights", "a.fits")); err != nil {
		t.Error(err)
	}
	for _, path := range sessionFolders(s) {
		if _, err := os.Stat(path); err != nil {
			t.Error(err)
		}
	}
}

func TestPathsOverlapBeforeCreatingTheFolder(t *testing.T) {
	d := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(d, link); err != nil {
		t.Skip(err)
	}
	if !pathsOverlap(link, filepath.Join(d, "M101", "2026")) {
		t.Error("destination inside the source not detected")
	}
}

func TestWrongNightNamesTheOnesFound(t *testing.T) {
	light := func(day int) capture {
		return capture{Kind: kindLight, Object: "M 101", Exposure: 180, Night: date(2026, 3, day)}
	}
	s := session{Night: date(2026, 3, 14), Names: []string{"M101"}}
	p := chooseCaptures(answers(""), s, []capture{light(9), light(11), light(11)})
	want := []string{"Night_12 Mar 2026, 11 to 12: 2 files", "Night_10 Mar 2026, 9 to 10: 1 files"}
	if len(p.Jobs) != 0 || len(p.Warnings) != 1 || strings.Join(p.Warnings[0].Files, "|") != strings.Join(want, "|") {
		t.Errorf("plan = %+v", p)
	}

	s.Night = date(2026, 3, 11)
	if p := chooseCaptures(answers(""), s, []capture{light(9), light(11)}); len(p.Jobs) != 1 || len(p.Warnings) != 0 {
		t.Errorf("right night: plan = %+v", p)
	}
}
