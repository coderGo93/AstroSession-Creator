package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// window opens a desk next to the library. Each answer is used once, in order;
// "skip" leaves the object out. A question without an answer fails the test.
func (d drive) window(start string, answers ...string) (*desk, *[]prompt) {
	d.t.Helper()
	asked := &[]prompt{}
	w := newDesk(filepath.Join(d.root, filepath.FromSlash(start)), filepath.Join(filepath.Dir(d.src), "memory", "folders.json"), func() time.Time { return testNow },
		func(p prompt) (string, bool) {
			*asked = append(*asked, p)
			if len(answers) == 0 {
				d.t.Errorf("unexpected question: %+v", p)
				return "", false
			}
			text := answers[0]
			answers = answers[1:]
			return text, text != "skip"
		})
	d.t.Cleanup(func() { screen = nil })
	w.Open()
	return w, asked
}

func must[T any](t *testing.T) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

func titles(r Review) (out []string) {
	for _, o := range r.Objects {
		name := o.Title
		if o.Left {
			name = "left out: " + name
		}
		out = append(out, name)
	}
	return out
}

func wantTitles(t *testing.T, r Review, want ...string) {
	t.Helper()
	if got := titles(r); !reflect.DeepEqual(got, want) {
		t.Errorf("objects %q, want %q", got, want)
	}
}

func wantFiles(t *testing.T, dir string, want ...string) {
	t.Helper()
	if got := files(t, dir); !reflect.DeepEqual(got, want) {
		t.Errorf("in %s: %v, want %v", filepath.Base(dir), got, want)
	}
}

// twoObjects is the same session of TestEverythingProposed.
func twoObjects(t *testing.T) drive {
	d := newDrive(t)
	d.shot("LIGHT/m101_1.fits", "LIGHT", "M 101", "2026-03-10T22:00:00")
	d.shot("LIGHT/m101_2.fits", "LIGHT", "M 101", "2026-03-10T23:00:00")
	d.shot("LIGHT/m97.fits", "LIGHT", "M 97", "2026-03-11T01:00:00")
	d.shot("FLAT/flat.fits", "FLAT", "", "2026-03-11T07:00:00")
	d.shot("LIGHT/old.fits", "LIGHT", "M 97", "2026-03-01T22:00:00")
	writeFile(t, filepath.Join(d.src, "log", "Autorun_Log_2026-03-10_203000.txt"), "log")
	return d
}

const (
	m101Night = ninaDir + "M101 (Pinwheel Galaxy)/2026/Mar/Night_11/"
	m97Night  = ninaDir + "M97 (Owl Nebula)/2026/Mar/Night_11/"
	logName   = "Logs/Autorun_Log_2026-03-10_203000.txt"
)

func (d drive) wants(paths ...string) {
	d.t.Helper()
	for _, path := range paths {
		if !d.has(path) {
			d.t.Errorf("missing %s", path)
		}
	}
}

func TestWindowTransfersSeveralObjects(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("")
	before := tree(t, d.root)
	r := must[Review](t)(w.Read([]string{d.src}))
	wantTitles(t, r, "M101 (Pinwheel Galaxy)", "M97 (Owl Nebula)")
	if r.Night != "10 to 11 March 2026" || len(r.Nights) != 2 || r.Objects[0].Lights != 2 || r.Objects[0].Hours != "6m" || r.Objects[0].Flats != 1 || r.Objects[0].Logs != 1 {
		t.Errorf("review %+v", r)
	}
	if len(r.Marks) != 4 || r.Marks[3].Object != -1 || r.Marks[2].Object != 1 || r.Hours[0] != "18:00" {
		t.Errorf("strip %v %v", r.Hours, r.Marks)
	}
	if after := tree(t, d.root); !reflect.DeepEqual(before, after) {
		t.Errorf("the review changed the drive: %v", after)
	}

	var steps []Step
	w.onStep = func(s Step) { steps = append(steps, s) }
	out := must[Result](t)(w.Transfer([]int{0, 1}))
	if !out.OK || out.Left != 1 || len(out.Arrived) != 2 || len(out.Problems) != 0 {
		t.Errorf("result %+v", out)
	}
	// The same as the terminal: the flats and logs leave with the last object.
	d.wants(m101Night+"Lights/m101_1.fits", m101Night+"Lights/m101_2.fits", m101Night+"Flats/flat.fits", m101Night+logName,
		m97Night+"Lights/m97.fits", m97Night+"Flats/flat.fits", m97Night+logName)
	wantFiles(t, d.src, "LIGHT/old.fits")
	checkHistory(t, filepath.Join(d.root, libraryName, historyFile), map[string]int{"moved": 5, "copied": 2})
	for i := 1; i < len(steps); i++ {
		if steps[i].Fraction < steps[i-1].Fraction {
			t.Errorf("the progress went back: %v", steps)
		}
	}
	if len(steps) == 0 || steps[len(steps)-1].Fraction != 1 {
		t.Errorf("steps %v", steps)
	}

	// Without dropping anything, it reads the same folder the next time.
	again, _ := d.window("")
	wantTitles(t, must[Review](t)(again.Read(nil)), "M97 (Owl Nebula)")
}

func TestWindowKeepsWhatOthersNeed(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	must[Result](t)(w.Transfer([]int{1}))
	d.wants(m97Night+"Flats/flat.fits", m97Night+logName)
	wantFiles(t, d.src, "FLAT/flat.fits", "LIGHT/m101_1.fits", "LIGHT/m101_2.fits", "LIGHT/old.fits", "log/Autorun_Log_2026-03-10_203000.txt")

	must[Review](t)(w.Look(0))
	must[Result](t)(w.Transfer([]int{0}))
	d.wants(m101Night+"Flats/flat.fits", m101Night+logName)
	wantFiles(t, d.src, "LIGHT/old.fits")
}

// Flats taken the next afternoon belong to both nights.
func TestWindowKeepsFlatsOfTheNextNight(t *testing.T) {
	for _, next := range []bool{true, false} {
		d := newDrive(t)
		d.shot("LIGHT/a.fits", "LIGHT", "M 101", "2026-03-09T22:00:00")
		d.shot("FLAT/flat.fits", "FLAT", "", "2026-03-10T17:00:00")
		if next {
			d.shot("LIGHT/b.fits", "LIGHT", "M 101", "2026-03-10T22:00:00")
		}
		w, asked := d.window("", "1")
		r := must[Review](t)(w.Read([]string{d.src}))
		if next {
			r = must[Review](t)(w.Look(1))
		}
		if len(*asked) != 1 || r.Objects[0].Flats != 1 {
			t.Fatalf("asked %+v, review %+v", *asked, r)
		}
		must[Result](t)(w.Transfer([]int{0}))
		if next {
			wantFiles(t, d.src, "FLAT/flat.fits", "LIGHT/b.fits")
		} else {
			wantFiles(t, d.src)
		}
	}
}

func TestWindowAsksOnce(t *testing.T) {
	d := twoObjects(t)
	d.shot("LIGHT/typo.fits", "LIGHT", "Wale Galaxy", "2026-03-11T02:00:00")
	w, asked := d.window("", "1", "0", "skip") // the Whale; no flats from another night; leave it out
	r := must[Review](t)(w.Read([]string{d.src}))
	wantTitles(t, r, "M101 (Pinwheel Galaxy)", "M97 (Owl Nebula)", "NGC_4631 (Whale Galaxy)")
	if len(*asked) != 1 || (*asked)[0].Kind != "one" || (*asked)[0].About != "Wale Galaxy" || len((*asked)[0].Messages) != 1 || len((*asked)[0].Options) < 3 {
		t.Fatalf("asked %+v", *asked)
	}
	must[Review](t)(w.Look(1))
	must[Review](t)(w.Look(1))
	wantTitles(t, must[Review](t)(w.Look(0)), titles(r)...) // the same answers, without asking
	if !r.Answered || len(*asked) != 2 {
		t.Errorf("asked %d times", len(*asked))
	}

	r = must[Review](t)(w.AskAgain(0))
	wantTitles(t, r, "M101 (Pinwheel Galaxy)", "M97 (Owl Nebula)", "left out: Wale Galaxy")
	if _, err := w.Transfer([]int{2}); err == nil {
		t.Error("an object that was left out was transferred")
	}
	must[Result](t)(w.Transfer([]int{0, 1}))
	wantFiles(t, d.src, "FLAT/flat.fits", "LIGHT/old.fits", "LIGHT/typo.fits", "log/Autorun_Log_2026-03-10_203000.txt")
}

// The same question can come twice while typing; it must not answer itself.
func TestWindowTypingAgain(t *testing.T) {
	d := newDrive(t)
	d.shot("LIGHT/a.fits", "LIGHT", "", "2026-03-10T22:00:00")
	w, asked := d.window("", "", "", "M 101")
	wantTitles(t, must[Review](t)(w.Read([]string{d.src})), "M101 (Pinwheel Galaxy)")
	if len(*asked) != 3 {
		t.Errorf("asked %+v", *asked)
	}
	wantTitles(t, must[Review](t)(w.Look(0)), "M101 (Pinwheel Galaxy)")
	if len(*asked) != 3 {
		t.Errorf("asked again: %+v", *asked)
	}
}

func TestWindowJoinsNamesOfTheSameObject(t *testing.T) {
	d := newDrive(t)
	d.shot("LIGHT/a.fits", "LIGHT", "M 101", "2026-03-10T22:00:00")
	d.shot("LIGHT/b.fits", "LIGHT", "NGC 5457", "2026-03-10T23:00:00")
	w, _ := d.window("")
	r := must[Review](t)(w.Read([]string{d.src}))
	if len(r.Objects) != 1 || r.Objects[0].Lights != 2 {
		t.Fatalf("review %+v", r.Objects)
	}
	must[Result](t)(w.Transfer([]int{0}))
	wantFiles(t, d.src)
}

func TestWindowWithTwoCameras(t *testing.T) {
	d := newDrive(t)
	for name, camera := range map[string]string{"a": "ZWO ASI2600MC Pro", "b": "ZWO ASI533MC Pro"} {
		for kind, at := range map[string]string{"LIGHT": "2026-03-10T22:00:00", "FLAT": "2026-03-11T07:00:00"} {
			writeFITS(t, filepath.Join(d.src, kind, name+".fits"), name+kind, "IMAGETYP= '"+kind+"'", "OBJECT  = 'M 101'", "EXPTIME =  180.",
				"DATE-LOC= '"+at+"'", "INSTRUME= '"+camera+"'", byNINA)
		}
	}
	writeFile(t, filepath.Join(d.src, "log", "Autorun_Log_2026-03-10_203000.txt"), "log")
	w, _ := d.window("")
	r := must[Review](t)(w.Read([]string{d.src}))
	if len(r.Objects) != 2 || r.Objects[0].Gear == r.Objects[1].Gear || r.Objects[0].Flats != 1 || r.Objects[1].Flats != 1 {
		t.Fatalf("review %+v", r.Objects)
	}
	must[Result](t)(w.Transfer([]int{0}))
	if got := files(t, d.src); len(got) != 3 { // the light and flat of the other camera, and the shared log
		t.Errorf("left %v", got)
	}
	must[Review](t)(w.Look(0))
	must[Result](t)(w.Transfer([]int{0}))
	wantFiles(t, d.src)
	d.wants(ninaDir+"M101 (Pinwheel Galaxy)/2026/Mar/Night_11/Flats/a.fits", "AstroPhotography/NINA/ASI533MC Pro/Objects/M101 (Pinwheel Galaxy)/2026/Mar/Night_11/Flats/b.fits")
}

func TestWindowStopsAtTheFirstProblem(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	if err := os.Rename(filepath.Join(d.src, "LIGHT", "m101_1.fits"), filepath.Join(d.src, "hidden.dat")); err != nil {
		t.Fatal(err)
	}
	out := must[Result](t)(w.Transfer([]int{0, 1}))
	if out.OK || len(out.Arrived) != 0 || !strings.Contains(strings.Join(out.Problems, "\n"), "m101_1.fits") {
		t.Errorf("result %+v", out)
	}
	if d.has(m97Night) {
		t.Error("it went on with the next object")
	}
	// What did not arrive is still there, and so is what the others need.
	wantFiles(t, d.src, "FLAT/flat.fits", "LIGHT/m97.fits", "LIGHT/old.fits", "hidden.dat", "log/Autorun_Log_2026-03-10_203000.txt")
	// The night that was left halfway is not one more.
	if r := must[Review](t)(w.Look(0)); r.Objects[0].Before != "" {
		t.Errorf("before: %q", r.Objects[0].Before)
	}
}

func TestWindowRefusesTheLibrary(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("")
	r := must[Review](t)(w.Read([]string{d.src}))
	for _, bad := range []string{d.root, filepath.Join(d.root, "AstroPhotography", "Asiair"), filepath.Join(d.src, "nothing")} {
		if _, err := w.Read([]string{bad}); err == nil {
			t.Errorf("%s was accepted", bad)
		}
	}
	empty := drive{t, t.TempDir(), d.src} // a library without places is also refused
	empty.mkdir(libraryName)
	n, _ := empty.window("")
	if _, err := n.Read([]string{empty.root}); err == nil {
		t.Error("the folder of an empty library was accepted")
	}
	screen = w.talk
	wantTitles(t, must[Review](t)(w.Look(0)), titles(r)...) // what was read before is still there
}

func TestWindowFindsTheLibrary(t *testing.T) {
	d := newDrive(t)
	library := filepath.Join(d.root, libraryName)
	w, _ := d.window("")
	if got := w.Open().Root; got != library {
		t.Errorf("near the program: %q", got)
	}
	elsewhere, _ := d.window("DJ") // remembered
	if got := elsewhere.Open().Root; got != library {
		t.Errorf("remembered: %q", got)
	}

	lost := drive{t, t.TempDir(), filepath.Join(t.TempDir(), "captures")}
	n, _ := lost.window("")
	if got := n.Open().Root; got != "" {
		t.Errorf("found %q", got)
	}
	if _, err := n.Read(nil); err == nil {
		t.Error("it read photos without a place for them")
	}
	if h := must[Home](t)(n.UseLibrary(lost.root, false)); h.Root != "" {
		t.Errorf("it started a library without asking: %+v", h)
	}
	if h := must[Home](t)(n.UseLibrary(lost.root, true)); h.Root != filepath.Join(lost.root, libraryName) {
		t.Errorf("new library: %+v", h)
	}
	if lost.has(libraryName) {
		t.Error("the folder was created before any transfer")
	}
}

// A library on a drive that was unplugged must not look like a new one.
func TestWindowWithoutTheDrive(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	away := d.root + "-unplugged"
	if err := os.Rename(d.root, away); err != nil {
		t.Fatal(err)
	}
	before := files(t, d.src)
	if _, err := w.Transfer([]int{0}); err == nil {
		t.Error("it moved files without the drive")
	}
	if _, err := w.Read([]string{d.src}); err == nil {
		t.Error("it reviewed without the drive")
	}
	if _, err := w.Collection(); err == nil {
		t.Error("an empty collection was shown")
	}
	if isFolder(d.root) {
		t.Error("it created the missing folder")
	}
	wantFiles(t, d.src, before...)
	if err := os.Rename(away, d.root); err != nil {
		t.Fatal(err)
	}
	must[Review](t)(w.Read([]string{d.src}))
	if out := must[Result](t)(w.Transfer([]int{0, 1})); !out.OK {
		t.Errorf("after connecting it: %+v", out)
	}
}

// The drive goes away at every possible moment. After connecting it, what the
// window offers must be enough to complete every object, with its flats and logs.
func TestInterruptedTransferIsCompleted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not rename a folder with open files, which is how the drive goes away here")
	}
	halfway := 0
	for cut := 1; ; cut++ {
		d := twoObjects(t)
		w, _ := d.window("")
		must[Review](t)(w.Read([]string{d.src}))
		away, steps := d.root+"-unplugged", 0
		w.onStep = func(Step) {
			if steps++; steps == cut {
				if err := os.Rename(d.root, away); err != nil {
					t.Error(err)
				}
			}
		}
		out := must[Result](t)(w.Transfer([]int{0, 1}))
		if steps < cut { // it finished before the cut: every moment was tried
			if halfway == 0 {
				t.Error("no cut left an object halfway")
			}
			return
		}
		if !out.OK {
			halfway++
		}
		w.onStep = nil
		if err := os.Rename(away, d.root); err != nil {
			t.Fatal(err)
		}
		r := must[Review](t)(w.Read([]string{d.src}))
		var all []int
		for i, o := range r.Objects {
			if o.Lights > 0 && r.Current == 0 {
				all = append(all, i)
			}
		}
		if !out.OK {
			if again := must[Result](t)(w.Transfer(all)); !again.OK {
				t.Fatalf("cut %d: %+v", cut, again)
			}
		}
		t.Logf("cut %d: ok %v, offered again %v", cut, out.OK, titles(r))
		d.wants(m101Night+"Lights/m101_1.fits", m101Night+"Lights/m101_2.fits", m101Night+"Flats/flat.fits", m101Night+logName,
			m97Night+"Lights/m97.fits", m97Night+"Flats/flat.fits", m97Night+logName)
		wantFiles(t, d.src, "LIGHT/old.fits")
	}
}

// The numbers of the objects follow the night, as its strip does.
func TestWindowNumbersFollowTheNight(t *testing.T) {
	d := newDrive(t)
	d.shot("LIGHT/a.fits", "LIGHT", "M 97", "2026-03-10T21:00:00")
	d.shot("LIGHT/b.fits", "LIGHT", "M 101", "2026-03-10T23:00:00")
	d.shot("LIGHT/c.fits", "LIGHT", "M 101", "2026-03-11T01:00:00")
	w, _ := d.window("")
	r := must[Review](t)(w.Read([]string{d.src}))
	wantTitles(t, r, "M97 (Owl Nebula)", "M101 (Pinwheel Galaxy)")
	if r.Marks[0].Object != 0 {
		t.Errorf("the strip starts with %d", r.Marks[0].Object)
	}
}

// The rest of a night that is already in the library is not another night.
func TestWindowDoesNotCountTheSameNight(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("", "0") // no flats from another night
	r := must[Review](t)(w.Read([]string{d.src}))
	if out := must[Result](t)(w.Transfer([]int{0})); !out.OK {
		t.Fatalf("%+v", out)
	}
	before := func(file, when string) string {
		d.shot(file, "LIGHT", "M 101", when)
		r = must[Review](t)(w.Read([]string{d.src}))
		for _, o := range r.Objects {
			if o.Title == "M101 (Pinwheel Galaxy)" {
				return o.Before
			}
		}
		t.Fatalf("no M101: %v", titles(r))
		return ""
	}
	if got := before("LIGHT/late.fits", "2026-03-11T02:00:00"); got != "" {
		t.Errorf("same night: %q", got)
	}
	if got := before("LIGHT/next.fits", "2026-03-12T22:00:00"); got != "1 night" {
		t.Errorf("another night: %q", got)
	}
}

func TestWindowDialogOpensNearby(t *testing.T) {
	d := twoObjects(t)
	w, _ := d.window("")
	want := func(what, dir string) {
		t.Helper()
		if got := w.Near(what); got != dir {
			t.Errorf("%s: %q, want %q", what, got, dir)
		}
	}
	want("photos", w.start) // nothing used yet
	w.memory.Recent = []offer{{Captures: []string{filepath.Join(d.root, "gone", "photos")}}, {Captures: []string{d.src}}}
	want("photos", filepath.Dir(d.src)) // the first one is not connected
	w.memory.Recent = nil
	must[Review](t)(w.Read([]string{d.src}))
	want("photos", filepath.Dir(d.src))
	want("logs", filepath.Join(d.src, "log"))
	want("library", filepath.Dir(w.lib.Root))
}

// A drive may take long to answer. Meanwhile the collection can be opened.
func TestWindowDoesNotWaitToShowTheCollection(t *testing.T) {
	d := newDrive(t)
	night := filepath.Join(d.root, filepath.FromSlash(asiair+"M101/2026/Mar/Night_17"))
	writeFITS(t, filepath.Join(night, "Lights", "a.fit"), "", "EXPTIME = 180")
	w, _ := d.window("")
	w.mu.Lock() // as while photos are read
	defer w.mu.Unlock()
	opened := make(chan error, 1)
	go func() {
		c, err := w.Collection()
		if err == nil && len(c.Objects) != 1 {
			err = fmt.Errorf("%d objects", len(c.Objects))
		}
		if _, other := w.Photos(night); err == nil {
			err = other
		}
		opened <- err
	}()
	select {
	case err := <-opened:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the collection waited for the photos")
	}
}

func TestFinderWaitsOnlyOnce(t *testing.T) {
	drive := t.TempDir()
	writeFile(t, filepath.Join(drive, "Autorun", "Light", "M101", "a.fit"), "x")
	stuck := make(chan struct{})
	var calls atomic.Int32
	slow := func() []string { calls.Add(1); <-stuck; return []string{drive} }
	var f finder
	start := time.Now()
	for range 4 {
		if got := f.find(slow); got != nil {
			t.Errorf("found %q before the answer", got)
		}
	}
	if took := time.Since(start); took > 3500*time.Millisecond {
		t.Errorf("four searches took %v", took)
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d searches at once", n)
	}
	f.mu.Lock()
	looking := f.looking
	f.mu.Unlock()
	close(stuck)
	<-looking
	if got := f.find(slow); !reflect.DeepEqual(got, []string{drive}) {
		t.Errorf("after the answer: %q", got)
	}
}
