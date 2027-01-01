package main

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCameraAngle(t *testing.T) {
	for _, c := range []struct {
		header map[string]string
		want   float64
	}{
		{map[string]string{"ROTATOR": "264"}, 84},
		{map[string]string{"ROTATOR": "84."}, 84},
		{map[string]string{"ROTATOR": "0"}, 180},
		{map[string]string{"ROTATOR": "-10"}, 170},
		// The same photo of an ASIAIR, by its position in the sky.
		{map[string]string{"CD1_1": "1.4653826046825E-05", "CD2_1": "0.00014618374421"}, 84.3},
		{map[string]string{"CD1_1": "0", "CD2_1": "0"}, 0},
		{map[string]string{}, 0},
	} {
		if got := angleFrom(c.header); math.Abs(got-c.want) > 0.05 {
			t.Errorf("%v: %.2f, want %.2f", c.header, got, c.want)
		}
	}
	night := func(degrees ...float64) (all []settings) {
		for _, d := range degrees {
			all = append(all, settings{Angle: halfTurn(d)})
		}
		return all
	}
	// A meridian flip in the middle, and angles at both sides of 0.
	if got := middleAngle(night(247, 247, 68, 67)); math.Abs(got-67.25) > 0.1 {
		t.Errorf("with a flip: %.2f", got)
	}
	if got := middleAngle(night(1, 359)); turned(got, 180) > 0.1 {
		t.Errorf("around 0: %.2f", got)
	}
	if got := turned(halfTurn(178), halfTurn(2)); math.Abs(got-4) > 1e-9 {
		t.Errorf("178 and 2 are %.2f apart", got)
	}
}

func TestCollectionSaysWhatToDoNext(t *testing.T) {
	d := newDrive(t)
	const m101 = asiair + "M101 (Pinwheel)/"
	w := func(path, when, angle string) {
		writeFITS(t, filepath.Join(d.root, filepath.FromSlash(m101+path)), "x", "FILTER  = 'RGB'", "EXPTIME =  300.", "DATE-LOC= '"+when+"'", "ROTATOR = "+angle)
	}
	w("2026/Feb/Night_21/Lights/a.fit", "2026-02-20T22:00:00", "264")
	w("2026/Feb/Night_21/Lights/b.fit", "2026-02-21T03:00:00", "85")
	w("2026/Feb/Night_22/Lights/a.fit", "2026-02-21T22:00:00", "247")
	w("2026/Mar/Night_21/Lights/a.fit", "2026-03-20T22:00:00", "262")
	kept := func() Kept {
		t.Helper()
		desk, _ := d.window("")
		c := must[Collection](t)(desk.Collection())
		if len(c.Objects) != 1 {
			t.Fatalf("%d objects", len(c.Objects))
		}
		return c.Objects[0]
	}
	k := kept()
	if k.New != 0 {
		t.Errorf("%d new nights without a final picture", k.New)
	}
	if want := []string{"Night_21 of March 2026 and February 2026"}; !reflect.DeepEqual(k.Mixed, want) {
		t.Errorf("mixed: %q, want %q", k.Mixed, want)
	}
	if got := k.Setups[0].Angle; got != "85° or 265°" && got != "84° or 264°" {
		t.Errorf("angle: %s", got)
	}
	var off []int
	for _, n := range k.EachNight {
		off = append(off, n.Turned)
	}
	if want := []int{0, 18, 0}; !reflect.DeepEqual(off, want) && !reflect.DeepEqual(off, []int{0, 17, 0}) {
		t.Errorf("turned: %v, want %v", off, want)
	}

	final := filepath.Join(d.root, filepath.FromSlash(m101), "Final", "m101.xisf") // not only pictures
	writeFile(t, final, "x")
	for when, want := range map[string]int{"2026-02-21T12:00:00Z": 2, "2026-03-21T12:00:00Z": 0} {
		at, _ := time.Parse(time.RFC3339, when)
		if err := os.Chtimes(final, at, at); err != nil {
			t.Fatal(err)
		}
		if got := kept().New; got != want {
			t.Errorf("finished %s: %d new nights, want %d", when, got, want)
		}
	}
}

func TestTransferKeepsTheComputerAwake(t *testing.T) {
	d := twoObjects(t)
	awake, times := 0, 0
	before := stayAwake
	t.Cleanup(func() { stayAwake = before })
	stayAwake = func() func() { awake++; times++; return func() { awake-- } }
	w, _ := d.window("")
	w.onStep = func(s Step) {
		if s.Text != "" && awake != 1 {
			t.Errorf("moving with the computer free to sleep: %+v", s)
		}
	}
	must[Review](t)(w.Read([]string{d.src}))
	if times != 0 {
		t.Error("reading does not need it")
	}
	if r := must[Result](t)(w.Transfer([]int{0, 1})); !r.OK {
		t.Fatalf("%+v", r)
	}
	if times != 2 || awake != 0 {
		t.Errorf("held %d times and %d not released", times, awake)
	}
}

// The real one, in this system.
func TestStayAwakeIsReleased(t *testing.T) {
	done := make(chan struct{})
	go func() {
		stayAwake()()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("it was not released")
	}
}

func TestEjectOnlyTheExternalDrives(t *testing.T) {
	d := twoObjects(t)
	beforeCan, beforeEject := canEject, ejectAfterClosing
	t.Cleanup(func() { canEject, ejectAfterClosing = beforeCan, beforeEject })
	canEject = func(string) bool { t.Error("it asked about a folder of the computer"); return true }
	var ejected []string
	ejectAfterClosing = func(drives []string) error { ejected = drives; return nil }
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	if os.Getenv("SystemDrive") == "" { // the temporary folder can be in another drive on Windows
		r := must[Result](t)(w.Transfer([]int{0}))
		if len(r.Drives) != 0 {
			t.Errorf("offers to eject %q", r.Drives)
		}
	}
	if err := w.Eject(); err != nil || os.Getenv("SystemDrive") == "" && len(ejected) != 0 {
		t.Errorf("ejected %q, %v", ejected, err)
	}
}

func TestListOfSessionsNamesTheKeyword(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "PixInsight", "x"), "")
	path := must[string](t)(writeSessionsFile([]objectFolder{{Dir: dir}}))
	if text, _ := os.ReadFile(path); !strings.Contains(string(text), "grouping keyword Night") {
		t.Errorf("%s", text)
	}
}

func TestTwoFocalLengths(t *testing.T) {
	d := newDrive(t)
	shoot := func(night, mm string) {
		writeFITS(t, filepath.Join(d.root, filepath.FromSlash(asiair+"M51/2026/Mar/"+night+"/Lights/a.fit")), mm, "EXPTIME = 60.", "FOCALLEN= "+mm, "DATE-LOC= '2026-03-01T22:00:00'")
	}
	scales := func() string {
		w, _ := d.window("")
		return must[Collection](t)(w.Collection()).Objects[0].Setups[0].Scales
	}
	shoot("Night_02", "1422")
	shoot("Night_03", "1468") // the same, measured in the sky
	if got := scales(); got != "" {
		t.Errorf("one telescope: %q", got)
	}
	shoot("Night_04", "2032") // without the reducer
	if got := scales(); got != "1422 mm and 2032 mm" {
		t.Errorf("with and without reducer: %q", got)
	}
}
