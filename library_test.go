package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"
)

var testNow = time.Date(2026, 3, 12, 9, 0, 0, 0, testZone) // Enter means the night of the 11th

// drive is a fake external drive with the library, plus a folder of captures.
type drive struct {
	t         *testing.T
	root, src string
}

func newDrive(t *testing.T) drive {
	d := drive{t, filepath.Join(t.TempDir(), "T9"), filepath.Join(t.TempDir(), "captures")}
	d.mkdir("DJ")
	d.mkdir("AstroPhotography/Seestar/Subs")
	d.mkdir("AstroPhotography/Asiair/ASI2600MC Pro/Objects/M101 (Pinwheel)/Final")
	return d
}

func (d drive) mkdir(path string) {
	d.t.Helper()
	if err := os.MkdirAll(filepath.Join(d.root, filepath.FromSlash(path)), 0755); err != nil {
		d.t.Fatal(err)
	}
}

func (d drive) photo(name, program, camera string) {
	d.t.Helper()
	writeFITS(d.t, filepath.Join(d.src, "LIGHT", name), name, "IMAGETYP= 'LIGHT'", "OBJECT  = 'M 101'", "EXPTIME =  180.",
		"DATE-LOC= '2026-03-11T22:00:00'", "INSTRUME= '"+camera+"'", program)
}

func (d drive) run(start, input string) error {
	d.t.Helper()
	return run(answers(input+"\n"), filepath.Join(d.root, filepath.FromSlash(start)), testNow, filepath.Join(filepath.Dir(d.src), "memory", "folders.json"))
}

// tree lists everything under dir.
func tree(t *testing.T, dir string) []string {
	t.Helper()
	var all []string
	err := filepath.WalkDir(dir, func(path string, _ fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, path)
		all = append(all, filepath.ToSlash(rel))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(all)
	return all
}

const (
	byASIAIR = "CREATOR = 'ZWO ASIAIR Plus'    / Capture software"
	byNINA   = "SWCREATE= 'N.I.N.A. 3.1.2.9001 (x64)'"
	unnamed  = "COMMENT   none"
	night12  = "/2026/Mar/Night_12/Lights/a.fits"
	asiair   = "AstroPhotography/Asiair/ASI2600MC Pro/Objects/"
	ninaDir  = "AstroPhotography/NINA/ASI2600MC Pro/Objects/"
)

func TestLibraryDestination(t *testing.T) {
	const pro = "ZWO ASI2600MC Pro"
	tests := []struct {
		name, start, program, camera, folder string
		before, after                        string // answers around object and date
		want                                 string
	}{
		{"ASIAIR goes to the existing object", "", byASIAIR, pro, "", "", "", asiair + "M101 (Pinwheel)"},
		{"NINA gets its own folder", "", byNINA, pro, "", "", "", ninaDir + "M101 (Pinwheel Galaxy)"},
		{"existing N.I.N.A. folder is used", "", byNINA, pro, "AstroPhotography/N.I.N.A/asi2600mc pro/Objects", "", "",
			"AstroPhotography/N.I.N.A/asi2600mc pro/Objects/M101 (Pinwheel Galaxy)"},
		{"opened inside the library", "AstroPhotography", byNINA, pro, "", "", "", ninaDir + "M101 (Pinwheel Galaxy)"},
		{"opened in an Objects folder", asiair, byASIAIR, pro, "", "", "", asiair + "M101 (Pinwheel)"},
		{"another camera is apart", "", byNINA, "ZWO ASI585MC Pro", "", "", "",
			"AstroPhotography/NINA/ASI585MC Pro/Objects/M101 (Pinwheel Galaxy)"},
		{"unknown program is asked", "", unnamed, pro, "", "", "2\n", asiair + "M101 (Pinwheel)"},
		{"unknown camera is asked", "", byNINA, "", "", "", "\nASI2600MC Pro\n", ninaDir + "M101 (Pinwheel Galaxy)"},
		{"similar camera: use the existing", "", byASIAIR, "ZWO ASI2600MC Duo", "", "", "1\n", asiair + "M101 (Pinwheel)"},
		{"similar camera: create", "", byASIAIR, "ZWO ASI2600MC Duo", "", "", "2\n",
			"AstroPhotography/Asiair/ASI2600MC Duo/Objects/M101 (Pinwheel Galaxy)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := newDrive(t)
			if tt.folder != "" {
				d.mkdir(tt.folder)
			}
			d.photo("a.fits", tt.program, tt.camera)
			input := d.src + "\n\n\nM101\n" + tt.after + "\n"

			before := tree(t, d.root)
			if err := d.run(tt.start, input+"n\n"); err != nil {
				t.Fatal(err)
			}
			if after := tree(t, d.root); !reflect.DeepEqual(before, after) {
				t.Errorf("canceled, but the drive changed: %v", after)
			}
			readFile(t, filepath.Join(d.src, "LIGHT", "a.fits"))

			if err := d.run(tt.start, input+"y\n"); err != nil {
				t.Fatal(err)
			}
			readFile(t, filepath.Join(d.root, filepath.FromSlash(tt.want+night12)))
			if _, err := os.Stat(filepath.Join(d.src, "LIGHT", "a.fits")); !os.IsNotExist(err) {
				t.Errorf("the original is still there: %v", err)
			}
		})
	}
}

func TestLibraryWithSeveralPrograms(t *testing.T) {
	d := newDrive(t)
	d.photo("a.fits", byNINA, "ZWO ASI2600MC Pro")
	d.photo("b.fits", byASIAIR, "ZWO ASI2600MC Pro")
	if err := d.run("", d.src+"\n\n\nM101\n0\n"); err == nil {
		t.Error("nothing chosen, but it went on")
	}
	if err := d.run("", d.src+"\n\n\nM101\n2\n\ny\nn\n"); err != nil {
		t.Fatal(err)
	}
	readFile(t, filepath.Join(d.root, filepath.FromSlash(ninaDir+"M101 (Pinwheel Galaxy)"+night12)))
	readFile(t, filepath.Join(d.src, "LIGHT", "b.fits"))
}

func TestLibraryWithoutCaptures(t *testing.T) {
	d := newDrive(t)
	if err := d.run("", "\n\nM97\n1\n\ny\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.root, filepath.FromSlash(asiair+"M97 (Owl Nebula)/2026/Mar/Night_12/Lights"))); err != nil {
		t.Error(err)
	}
}

func TestDraggingTheLibraryIsRefused(t *testing.T) {
	d := newDrive(t)
	d.src = filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)/2026/Mar/Night_12"))
	d.photo("a.fits", byASIAIR, "ZWO ASI2600MC Pro")
	before := tree(t, d.root)
	// The whole drive is refused at once, and the object folder when it is known.
	if err := d.run("", d.root+"\n"+d.src+"\n\n\nM101\n"); err == nil {
		t.Error("the destination was accepted as source")
	}
	if after := tree(t, d.root); !reflect.DeepEqual(before, after) {
		t.Errorf("the drive changed: %v", after)
	}
}

func TestSameObject(t *testing.T) {
	d := newDrive(t)
	places, err := libraryPlaces(filepath.Join(d.root, libraryName))
	if err != nil {
		t.Fatal(err)
	}
	got, err := sameObject(places, []target{mustTarget(t, "NGC 5457")})
	if want := []objectFolder{{filepath.Join("Asiair", "ASI2600MC Pro"), filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)"))}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v; want %v", got, err, want)
	}
	if got, _ := sameObject(places, []target{mustTarget(t, "M97")}); got != nil {
		t.Errorf("another object found: %v", got)
	}
}

func TestWholeDriveIsNotScanned(t *testing.T) {
	d := newDrive(t)
	d.photo("a.fits", byNINA, "ZWO ASI2600MC Pro")
	library := filepath.Join(d.root, libraryName)
	captures, sources := askCaptures(answers(d.root+"\n"+library+"\n"+d.src+"\n\n"), library, testZone, nil, &logsFolder{}, func() {})
	if len(captures) != 1 || !reflect.DeepEqual(sources, []string{d.src}) {
		t.Errorf("captures %d, sources %v; want only %s", len(captures), sources, d.src)
	}
}

func TestChooseRoot(t *testing.T) {
	d := newDrive(t)
	library := filepath.Join(d.root, libraryName)
	d.mkdir("plain/M31/PixInsight")
	d.mkdir("plain/M31/2026")
	at := func(path string) string { return filepath.Join(d.root, filepath.FromSlash(path)) }
	tests := []struct {
		name, start, input, want string
		library                  bool
	}{
		{"next to the library", "", "", library, true},
		{"deep inside the library", "AstroPhotography/Seestar/Subs", "", library, true},
		{"plain folder with objects", "plain", "", at("plain"), false},
		{"elsewhere: drag the library", "DJ", library + "\n", library, true},
		{"elsewhere: drag the drive", "DJ", d.root + "\n", library, true},
		{"elsewhere: wrong folder, then right", "DJ", at("DJ") + "\n/does/not/exist\n" + library + "\n", library, true},
		{"elsewhere: start a new one", "DJ", "\ny\n", at("DJ/AstroPhotography"), true},
		{"elsewhere: refuse", "DJ", "\nn\n", "", false},
	}
	before := tree(t, d.root)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, isLibrary, err := chooseRoot(answers(tt.input), at(tt.start))
			if got != tt.want || isLibrary != tt.library || (err != nil) != (tt.want == "") {
				t.Errorf("got %q, %v, %v; want %q, %v", got, isLibrary, err, tt.want, tt.library)
			}
		})
	}
	if after := tree(t, d.root); !reflect.DeepEqual(before, after) {
		t.Errorf("choosing changed the drive: %v", after)
	}
}

func TestNewLibrary(t *testing.T) {
	d := newDrive(t)
	d.photo("a.fits", byNINA, "ZWO ASI2600MC Pro")
	if err := d.run("DJ", "\ny\n"+d.src+"\n\n\nM101\n\ny\n"); err != nil {
		t.Fatal(err)
	}
	readFile(t, filepath.Join(d.root, "DJ", filepath.FromSlash(ninaDir+"M101 (Pinwheel Galaxy)"+night12)))
}

func TestSessionsFile(t *testing.T) {
	d := newDrive(t)
	d.photo("a.fits", byNINA, "ZWO ASI2600MC Pro")
	old := filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)"))
	for _, name := range []string{"2026/Mar/Night_17/Lights/1.fit", "2026/Mar/Night_17/Lights/2.fit", "2026/Mar/Night_17/Lights/._2.fit",
		"2026/Mar/Night_17/Flats/f.fit", "2026/Feb/Night_20/Lights/1.fit", "2025/Dec/Night_01/Lights/1.fit", "PixInsight/x.fit"} {
		writeFile(t, filepath.Join(old, filepath.FromSlash(name)), "x")
	}
	before := tree(t, old)
	input := d.src + "\n\n\nM101\n\ny\n"
	if err := d.run("", input); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(d.root, filepath.FromSlash(ninaDir+"M101 (Pinwheel Galaxy)/PixInsight"), sessionsFile)
	want := sessionsMark + `
Calibrate each night with its own flats: in WBPP, add the grouping keyword Night.

NINA/ASI2600MC Pro/M101 (Pinwheel Galaxy)
  2026/Mar/Night_12    Lights    1   Flats    0

Asiair/ASI2600MC Pro/M101 (Pinwheel)
  2025/Dec/Night_01    Lights    1   Flats    0
  2026/Feb/Night_20    Lights    1   Flats    0
  2026/Mar/Night_17    Lights    2   Flats    1
`
	if got := readFile(t, path); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	if after := tree(t, old); !reflect.DeepEqual(before, after) {
		t.Errorf("the other folder changed: %v", after)
	}

	// Rewritten on the next transfer, unless the user wrote it.
	d.photo("b.fits", byNINA, "ZWO ASI2600MC Pro")
	if err := d.run("", input); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got == want {
		t.Error("not updated")
	}
	writeFile(t, path, "my notes")
	d.photo("c.fits", byNINA, "ZWO ASI2600MC Pro")
	if err := d.run("", input); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "my notes" {
		t.Errorf("the user's file was replaced: %q", got)
	}
}

func TestObjectInOnePlaceHasNoSessionsFile(t *testing.T) {
	d := newDrive(t)
	d.photo("a.fits", byASIAIR, "ZWO ASI2600MC Pro")
	if err := d.run("", d.src+"\n\n\nM101\n\ny\n"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)/PixInsight"), sessionsFile)); !os.IsNotExist(err) {
		t.Errorf("file written: %v", err)
	}
}

func TestMissingSpace(t *testing.T) {
	dir := t.TempDir()
	s := session{CapturePath: filepath.Join(dir, "M101", "2026")} // does not exist yet
	free, ok := freeSpace(dir)
	if !ok || free <= 0 {
		t.Fatalf("freeSpace = %d, %v", free, ok)
	}
	job := copyJob{Src: filepath.Join(dir, "a.fits"), Size: free * 2}
	if got := missingSpace(s, []copyJob{job}); got != 0 {
		t.Errorf("a move inside the drive needs %d", got)
	}
	job.Keep = true // a copy
	if got := missingSpace(s, []copyJob{job}); got <= 0 {
		t.Error("a copy that does not fit was not detected")
	}
	job.Size = 1
	if got := missingSpace(s, []copyJob{job}); got != 0 {
		t.Errorf("a small copy needs %d", got)
	}
}
