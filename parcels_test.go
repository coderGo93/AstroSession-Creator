package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestProgramFromAnyHeader(t *testing.T) {
	for _, c := range []struct{ key, value, want string }{
		{"CREATOR", "ZWO ASIAIR Plus", programASIAIR},
		{"SWCREATE", "N.I.N.A. 3.1.2.9001 (x64)", programNINA},
		{"CREATOR", "ZWO Seestar S50", programSeestar},
		{"SWCREATE", "SharpCap 4.1.11", "SharpCap"},
		{"SWCREATE", "Sequence Generator Pro v4.4", "Sequence Generator Pro"},
		{"PROGRAM", "PixInsight 1.9", ""}, // it did not take the photo
		{"PROGRAM", "6.58", ""},
	} {
		if got := programFromHeader(map[string]string{c.key: c.value}); got != c.want {
			t.Errorf("%s is %q, want %q", c.value, got, c.want)
		}
	}
}

// A camera and a program that were never seen, and nobody is asked.
func TestAnyOtherEquipment(t *testing.T) {
	d := newDrive(t)
	writeFITS(t, filepath.Join(d.src, "a.fits"), "a", "IMAGETYP= 'Light Frame'", "OBJECT  = 'M 101'", "EXPTIME =  180.",
		"DATE-LOC= '2026-03-10T22:00:00'", "INSTRUME= 'QHY268M'", "SWCREATE= 'Sequence Generator Pro v4.4'")
	w, _ := d.window("", "yes", "yes")
	r := must[Review](t)(w.Read([]string{d.src}))
	if len(r.Objects) != 1 {
		t.Fatalf("%+v", r)
	}
	if out := must[Result](t)(w.Transfer([]int{0})); !out.OK {
		t.Fatalf("%+v", out)
	}
	found, _ := filepath.Glob(filepath.Join(d.root, libraryName, "Sequence Generator Pro", "QHY268M", objectsFolder, "M101*", "2026", "Mar", "Night_11", "Lights", "a.fits"))
	if len(found) != 1 {
		t.Errorf("it went to another place: %v", tree(t, filepath.Join(d.root, libraryName)))
	}
}

func (d drive) calibration(path, kind, local string) {
	d.t.Helper()
	writeFITS(d.t, filepath.Join(d.src, filepath.FromSlash(path)), path, "IMAGETYP= '"+kind+"'", "EXPTIME = 0.001", "GAIN    = 100", "OFFSET  = 50", "SET-TEMP= -5.",
		"DATE-LOC= '"+local+"'", "INSTRUME= 'ZWO ASI2600MC Pro'", byNINA)
}

func TestTransfersBiasAndDarks(t *testing.T) {
	d := newDrive(t)
	d.calibration("x/b1.fits", "Bias Frame", "2026-03-11T07:20:00")
	d.calibration("x/b2.fits", "BIAS", "2026-03-11T07:21:00")
	d.calibration("x/d1.fits", "DARK", "2026-03-11T08:00:00")
	d.calibration("x/old.fits", "BIAS", "2026-01-05T20:00:00")
	w, _ := d.window("")
	before := tree(t, d.root)
	r := must[Review](t)(w.Read([]string{d.src}))
	if !reflect.DeepEqual(before, tree(t, d.root)) {
		t.Error("the review changed the drive")
	}
	got := make(map[string]int)
	all := []ChosenExtra{}
	for i, x := range r.Extras {
		got[x.Object+" "+x.When] = x.Count
		if x.Kind != kindCalibration || !x.Sure || x.Camera != "ASI2600MC Pro" || !strings.Contains(x.Detail, "gain 100") {
			t.Errorf("row %+v", x)
		}
		all = append(all, ChosenExtra{N: i})
	}
	if want := map[string]int{"Bias 11 March 2026": 2, "Bias 5 January 2026": 1, "Darks 11 March 2026": 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("%v, want %v", got, want)
	}
	if out := must[Result](t)(w.Transfer(nil, all...)); !out.OK || out.Files != 4 {
		t.Fatalf("%+v", out)
	}
	base := filepath.Join(d.root, filepath.Dir(filepath.FromSlash(strings.TrimSuffix(ninaDir, "/"))))
	wantFiles(t, base, "Bias/11 Mar 2026/b1.fits", "Bias/11 Mar 2026/b2.fits", "Bias/5 Jan 2026/old.fits", "Darks/11 Mar 2026/d1.fits")
	wantFiles(t, d.src)

	// One that was filed by hand in another folder is not there twice.
	if err := os.Rename(filepath.Join(base, "Bias", "5 Jan 2026"), filepath.Join(base, "Bias", "Mine")); err != nil {
		t.Fatal(err)
	}
	d.calibration("x/old.fits", "BIAS", "2026-01-05T20:00:00")
	r = must[Review](t)(w.Read([]string{d.src}))
	if out := must[Result](t)(w.Transfer(nil, ChosenExtra{N: 0})); !out.OK || len(r.Extras) != 1 {
		t.Fatalf("%+v, %+v", r.Extras, out)
	}
	wantFiles(t, filepath.Join(base, "Bias"), "11 Mar 2026/b1.fits", "11 Mar 2026/b2.fits", "Mine/old.fits")
}

// seestar writes what a Seestar has of an object.
func seestar(t *testing.T, works string) {
	t.Helper()
	card := []string{"IMAGETYP= 'Light'", "OBJECT  = 'M 31'", "INSTRUME= 'Seestar S50'", "CREATOR = 'ZWO Seestar S50'", "EXPTIME = 10.", "DATE-OBS= '2026-03-11T04:00:00'"}
	writeFITS(t, filepath.Join(works, "M 31_sub", "Light_M 31_10.0s_LP_20260310-210000.fit"), "light", card...)
	writeFITS(t, filepath.Join(works, "M 31", "Stacked_2_M 31_10.0s_LP_20260310-211000.fit"), "stacked", card...)
	writeFile(t, filepath.Join(works, "M 31", "Stacked_2_M 31_10.0s_LP_20260310-211000.jpg"), "picture")
	writeFile(t, filepath.Join(works, "Solar_video", "2026-03-10-120000-Solar.mp4"), "video")
	writeFile(t, filepath.Join(works, "Solar_video", "2026-03-10-120000-Solar_thn.jpg"), "thumbnail")
}

func TestSeestarKeepsItsFiles(t *testing.T) {
	d := newDrive(t)
	device := filepath.Join(d.src, seestarWorks)
	seestar(t, device)
	before := files(t, device)
	w, _ := d.window("")
	r := must[Review](t)(w.Read([]string{device}))
	var all []ChosenExtra
	for i, x := range r.Extras {
		if x.Kind != programSeestar || !strings.Contains(x.Detail, "stay in the Seestar") {
			t.Errorf("row %+v", x)
		}
		all = append(all, ChosenExtra{N: i})
	}
	if len(r.Objects) != 0 || len(all) != 2 {
		t.Fatalf("%+v", r)
	}
	if out := must[Result](t)(w.Transfer(nil, all...)); !out.OK {
		t.Fatalf("%+v", out)
	}
	if got := files(t, device); !reflect.DeepEqual(got, before) {
		t.Errorf("the Seestar lost files: %v", got)
	}
	subs := filepath.Join(d.root, libraryName, programSeestar, "Subs")
	if got := files(t, subs); !reflect.DeepEqual(got, before) {
		t.Errorf("copied %v, want %v", got, before)
	}
	if r = must[Review](t)(w.Read([]string{device})); len(r.Extras) != 0 {
		t.Errorf("offered again: %+v", r.Extras)
	}
	// The video is in the collection, with its picture.
	c := must[Collection](t)(w.Collection())
	if len(c.Videos) != 1 || c.Videos[0].Name != "Sun" || len(c.Videos[0].Pictures) != 1 || c.Videos[0].Days != 1 {
		t.Fatalf("videos %+v", c.Videos)
	}
	if len(c.Objects) == 0 || c.Objects[0].Bytes == 0 || c.Size == "" {
		t.Errorf("without its size: %+v", c)
	}

	// From a folder of the computer they move, as the rest.
	computer := filepath.Join(d.src, "from the Seestar")
	seestar(t, computer)
	r = must[Review](t)(w.Read([]string{computer}))
	if len(r.Extras) != 2 || r.Extras[0].Detail != "" {
		t.Fatalf("%+v", r.Extras)
	}
	if out := must[Result](t)(w.Transfer(nil, ChosenExtra{N: 0}, ChosenExtra{N: 1})); !out.OK {
		t.Fatalf("%+v", out)
	}
	wantFiles(t, computer)
	if got := files(t, subs); !reflect.DeepEqual(got, before) {
		t.Errorf("there are two of them: %v", got)
	}
}

func TestSecondCopyOfOnlyBias(t *testing.T) {
	d := newDrive(t)
	writeFile(t, filepath.Join(d.root, libraryName, "NINA", "ASI585MC Pro", "Bias", "b.fits"), "b")
	folders := must[[]string](t)(worthCopying(library{Root: filepath.Join(d.root, libraryName)}))
	if !strings.Contains(strings.Join(folders, "|"), "ASI585MC Pro") {
		t.Errorf("left out: %v", folders)
	}
}

func TestCameraOfAnyBrand(t *testing.T) {
	known := []string{"ASI2600MC Pro", "QHY268M", "ATR3CMOS26000KPA"}
	for id, want := range map[string]string{"ZWO ASI585MC Pro #2": "ASI585MC Pro", "QHY268M-1234": "QHY268M", "ToupTek ATR3CMOS26000KPA": "ATR3CMOS26000KPA", "ASCOM.Simulator.Camera": ""} {
		if got := cameraOf(ninaProfile{Camera: id}, known); got != want {
			t.Errorf("%s is %q, want %q", id, got, want)
		}
	}
}

func TestKeepsSequencesAndScheduler(t *testing.T) {
	n := newNINA(t)
	docs := filepath.ToSlash(filepath.Join(n.dir, "N.I.N.A"))
	writeFile(t, filepath.Join(docs, "night.json"), "{1}")
	writeFile(t, filepath.Join(docs, "Templates", "start.template.json"), "{2}")
	writeFile(t, filepath.Join(docs, "Targets", "Galaxies", "M101.json"), "{3}")
	writeFile(t, filepath.Join(docs, "photo.fits"), "no")
	n.profile("EdgeHD8_f10_2600MC", "<TelescopeSettings>", "<SequenceSettings><DefaultSequenceFolder>"+docs+"</DefaultSequenceFolder><SequencerTargetsFolder>"+docs+"/Targets</SequencerTargetsFolder><SequencerTemplatesFolder>"+docs+"/Templates</SequencerTemplatesFolder></SequenceSettings><TelescopeSettings>")
	database := filepath.Join(n.data, "SchedulerPlugin", "schedulerdb.sqlite")
	const head = "SQLite format 3\x00"
	writeFile(t, database, head+"one")
	now := testNow
	w := n.desk()
	w.now = func() time.Time { return now }
	kept := filepath.Join(n.d.root, libraryName, settingsFolder)
	keep := func(want ...string) {
		t.Helper()
		if err := w.KeepSettings(); err != nil || w.settingsProblem != "" {
			t.Fatal(err, w.settingsProblem)
		}
		wantFiles(t, kept, want...)
	}
	const day = "2026-03-12 09.00/"
	first := []string{day + "EdgeHD8_f10_2600MC.profile", day + "Sequences/N.I.N.A/Targets/Galaxies/M101.json", day + "Sequences/N.I.N.A/Templates/start.template.json", day + "Sequences/N.I.N.A/night.json"}
	keep(append(first, schedulerFolder+"/2026-03-12 09.00.sqlite")...)
	before := tree(t, n.data)

	// The next day the database changed, but a copy a week is enough.
	now = now.AddDate(0, 0, 1)
	writeFile(t, database, head+"two")
	keep(append(first, schedulerFolder+"/2026-03-12 09.00.sqlite")...)
	// Later, it is being written: the copy of the plugin is the good one.
	now = now.AddDate(0, 0, 8)
	writeFile(t, database+"-journal", "x")
	writeFile(t, filepath.Join(filepath.Dir(database), "schedulerdb-2026-03-20-20-00-00-backup.sqlite"), head+"backup")
	keep(append(first, schedulerFolder+"/2026-03-12 09.00.sqlite", schedulerFolder+"/2026-03-21 09.00.sqlite")...)
	if got := readFile(t, filepath.Join(kept, schedulerFolder, "2026-03-21 09.00.sqlite")); got != head+"backup" {
		t.Errorf("kept %q", got)
	}
	// What is not a database is not kept.
	if wholeDatabase(filepath.Join(docs, "night.json")) != nil {
		t.Error("it takes any file for a database")
	}
	// A sequence that changes makes another copy of the settings.
	writeFile(t, filepath.Join(docs, "night.json"), "{9}")
	if err := w.KeepSettings(); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(kept, "2026-03-21 09.00", "Sequences", "N.I.N.A", "night.json")); got != "{9}" {
		t.Errorf("kept %q", got)
	}
	if got := len(tree(t, n.data)); got != len(before)+2 { // those of this test
		t.Error("the folder of N.I.N.A. changed")
	}
}
