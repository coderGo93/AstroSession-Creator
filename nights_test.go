package main

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// starPhoto writes a photo with n stars over a sky, each wide and long.
func starPhoto(t *testing.T, path string, n int, sky, wide, long float64, cards ...string) {
	t.Helper()
	const w, h = 480, 320
	r := rand.New(rand.NewSource(7))
	v := make([]float64, w*h)
	for i := range v {
		v[i] = sky + r.NormFloat64()*12
	}
	for range n {
		x, y, flux := 20+r.Float64()*(w-40), 20+r.Float64()*(h-40), 2500+r.Float64()*9000
		for dy := -9; dy <= 9; dy++ {
			for dx := -9; dx <= 9; dx++ {
				px, py := int(x)+dx, int(y)+dy
				fx, fy := (float64(px)-x)/(wide*long), (float64(py)-y)/wide
				v[py*w+px] += flux * math.Exp(-(fx*fx+fy*fy)/2)
			}
		}
	}
	data := make([]byte, (w*h*2+2879)/2880*2880)
	for i, x := range v {
		q := uint16(int(min(max(x, 0), 65535)) - 32768)
		data[2*i], data[2*i+1] = byte(q>>8), byte(q)
	}
	all := append([]string{"SIMPLE  = T", "BITPIX  = 16", "NAXIS   = 2", "NAXIS1  = 480", "NAXIS2  = 320", "BZERO   = 32768"}, cards...)
	all = append(all, "END")
	var header strings.Builder
	for _, c := range all {
		header.WriteString(c + strings.Repeat(" ", 80-len(c)))
	}
	for header.Len()%2880 != 0 {
		header.WriteByte(' ')
	}
	writeFile(t, path, header.String()+string(data))
}

// judged waits for the report of a night.
func judged(t *testing.T, w *desk, key string) NightReport {
	t.Helper()
	done := make(chan NightReport, 1)
	w.onNight = func(r NightReport) {
		if r.Done {
			done <- r
		}
	}
	if err := w.Judge(key); err != nil {
		t.Fatal(err)
	}
	select {
	case r := <-done:
		w.judging.halt() // also what it keeps
		return r
	case <-time.After(30 * time.Second):
		t.Fatal("the night never ended")
		panic("")
	}
}

func TestNightReport(t *testing.T) {
	d := newDrive(t)
	night := filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)/2026/Feb/Night_21"))
	const normal, clouds, moon, trail, blur = 0, 1, 2, 3, 4
	kinds := []int{clouds, clouds, moon, 0, 0, 0, 0, 0, 0, trail, blur, 0, 0, 0}
	start := time.Date(2026, 2, 20, 22, 0, 0, 0, testZone)
	for i, k := range kinds {
		n, sky, wide, long := 60, 800.0, 1.5, 1.0
		switch k {
		case clouds:
			n, sky = 20, 1100
		case moon:
			sky = 1500
		case trail:
			long = 1.6
		case blur:
			wide = 2.3
		}
		when := start.Add(time.Duration(i) * 5 * time.Minute)
		starPhoto(t, filepath.Join(night, "Lights", when.Format("150405")+".fit"), n, sky, wide, long,
			"FILTER  = 'RGB'", "EXPTIME = 300.", "DATE-LOC= '"+when.Format("2006-01-02T15:04:05")+"'")
	}
	writeFile(t, filepath.Join(night, "Logs", "Autorun_Log_2026-02-20_210000.txt"), `Log enabled at 2026/02/20 21:00:00
2026/02/20 21:30:00 [AutoFocus|End] Auto focus succeeded
2026/02/20 22:30:00 [AutoFocus|End] Auto focus succeeded
2026/02/20 22:40:00 Meridian Flip succeeded
`)
	rows := "PHD2 version, Log version 2.5. Log enabled at 2026-02-20 21:50:00\n\nGuiding Begins at 2026-02-20 22:00:00\nPixel scale = 2.00 arc-sec/px, Binning = 1\nFrame,Time,mount,dx,dy,RARawDistance,DECRawDistance\nINFO: SETTLING STATE CHANGE, Settling started\n1,1.0,\"Mount\",0,0,50,50\nINFO: SETTLING STATE CHANGE, Settling complete\n"
	for i := range 20 { // 0.3 pixels to each side, of 2 arc seconds
		side := []string{"0.3", "-0.3"}[i%2]
		rows += strings.Join([]string{"2", time.Duration(float64(10+i*5) * 1e9).String()[:0] + []string{"10", "15", "20", "25", "30", "35", "40", "45", "50", "55", "60", "65", "70", "75", "80", "85", "90", "95", "100", "105"}[i], `"Mount"`, "0", "0", side, "0"}, ",") + "\n"
	}
	writeFile(t, filepath.Join(night, "Logs", "PHD2_GuideLog_2026-02-20_215000.txt"), rows+"77,110.0,\"DROP\",,,,\n")

	w, _ := d.window("")
	must[Collection](t)(w.Collection())
	r := judged(t, w, night)
	got := make([]string, len(r.Photos))
	for i, p := range r.Photos {
		got[i] = p.Doubt
	}
	few := "Few stars and a bright sky"
	if want := []string{few, few, "Bright sky", "", "", "", "", "", "", "Long stars", "Large stars", "", "", ""}; !reflect.DeepEqual(got, want) {
		t.Errorf("doubts: %q, want %q", got, want)
	}
	if r.Doubtful != 5 || r.Useful != "45m" || r.Hours != "1h 10m" || !r.Compared {
		t.Errorf("%+v", r)
	}
	if r.Photos[0].Guide != 0.6 || r.Photos[1].Guide != 0 || r.Guide != "0.60″" {
		t.Errorf("guiding %v, %v and %s", r.Photos[0].Guide, r.Photos[1].Guide, r.Guide)
	}
	var moments []string
	for _, m := range r.Moments {
		moments = append(moments, m.Text)
	}
	if want := []string{"22:30 Focus", "22:40 Meridian flip"}; !reflect.DeepEqual(moments, want) {
		t.Errorf("moments: %q, want %q", moments, want)
	}

	// The second time it does not read the photos: they could not be read now.
	before := tree(t, d.root)
	for i := range kinds {
		path := filepath.Join(night, "Lights", start.Add(time.Duration(i)*5*time.Minute).Format("150405")+".fit")
		info := must[os.FileInfo](t)(os.Stat(path))
		writeFile(t, path, strings.Repeat("x", int(info.Size())))
		if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
	}
	if again := judged(t, w, night); again.Doubtful != 5 {
		t.Errorf("from the kept measures: %d to check", again.Doubtful)
	}
	if after := tree(t, d.root); len(after) != len(before) {
		t.Error("looking at a night left files in the library")
	}
	if err := w.Judge("/other"); err == nil {
		t.Error("a folder that is not in the collection was accepted")
	}
}

func TestFewPhotosAreNotCompared(t *testing.T) {
	lights, found, good := make([]shot, 7), make([]quality, 7), make([]bool, 7)
	for i := range lights {
		found[i], good[i] = quality{Stars: 50, Size: 1, Long: 1, Sky: 500}, true
	}
	found[0].Stars = 1
	if doubts, _, compared := judgeAll(lights, found, good); compared || doubts[0] != "" {
		t.Errorf("compared with 7 photos: %q", doubts)
	}
	// Shapes that change by chance are not a reason, and a much longer one is.
	lights, found, good = make([]shot, 20), make([]quality, 20), make([]bool, 20)
	for i := range lights {
		found[i], good[i] = quality{Stars: 50, Size: 1, Long: 1.3 + .1*float64(i%5-2), Sky: 500}, true
	}
	found[0].Long = 2.2
	if doubts, _, _ := judgeAll(lights, found, good); doubts[0] != "Long stars" || strings.Join(doubts[1:], "") != "" {
		t.Errorf("noisy shapes: %q", doubts)
	}
	lights, found, good = make([]shot, 7), make([]quality, 7), make([]bool, 7)
	for i := range lights {
		found[i], good[i] = quality{Stars: 50, Size: 1, Long: 1, Sky: 500}, true
	}
	found[0].Stars = 1
	lights, found, good = append(lights, shot{}), append(found, found[1]), append(good, true)
	if doubts, _, compared := judgeAll(lights, found, good); !compared || doubts[0] != "Few stars" {
		t.Errorf("with 8: %q", doubts)
	}
}

func TestSeestarIsInTheCollection(t *testing.T) {
	d := newDrive(t)
	d.mkdir("AstroPhotography/Seestar/Subs")
	subs := filepath.Join(d.root, "AstroPhotography", "Seestar", "Subs")
	if !isFolder(filepath.Dir(subs)) {
		subs = filepath.Join(d.root, "Seestar", "Subs")
	}
	light := func(folder, stamp string) {
		writeFITS(t, filepath.Join(subs, filepath.FromSlash(folder), "Light_M 101_20.0s_IRCUT_"+stamp+".fit"), "x", "FILTER  = 'IRCUT'", "EXPTIME = 20.", "INSTRUME= 'Seestar S50'", "DATE-LOC= '"+stamp[:4]+"-"+stamp[4:6]+"-"+stamp[6:8]+"T"+stamp[9:11]+":00:00'")
	}
	light("M 101_sub", "20260105-220000")
	light("M 101_sub", "20260106-010000") // the same night
	light("M 101_sub", "20260106-220000")
	light("M 101_sub/Rejected", "20260106-230000")
	light("M 101_sub1/Lights", "20260107-220000")
	light("M 101_sub1/Lights", "20260106-220000") // copies
	light("M 101_sub1/Rejected", "20260106-230000")
	light("M 101_sub1/Rejected", "20260107-220000")
	writeFITS(t, filepath.Join(subs, "M 101", "Stacked_3_M 101.fit"), "x", "EXPTIME = 20.")
	writeFile(t, filepath.Join(subs, "M 101", "Stacked_3_M 101.jpg"), "x")
	writeFile(t, filepath.Join(subs, "M 101", "Stacked_3_M 101_thn.jpg"), "x")
	writeFile(t, filepath.Join(subs, "Solar_photo", "a.jpg"), "x")
	writeFITS(t, filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)/2026/Feb/Night_21/Lights/a.fit")), "x", "EXPTIME = 300.", "DATE-LOC= '2026-02-20T22:00:00'")
	before := tree(t, d.root)

	w, _ := d.window("")
	c := must[Collection](t)(w.Collection())
	if len(c.Objects) != 1 {
		t.Fatalf("%d objects, want M101 once: %+v", len(c.Objects), c.Objects)
	}
	k := c.Objects[0]
	if k.Name != "M101 (Pinwheel)" || k.Nights != 4 || k.Foldered != 1 || k.Rejected != 1 || len(k.Pictures) != 1 || len(k.NoFlats) > 1 {
		t.Errorf("%+v", k)
	}
	// With each equipment apart, to choose one in the list.
	var with []string
	for _, s := range k.Setups {
		with = append(with, s.With+" "+s.Hours+" "+plural(s.Nights, "night"))
	}
	if want := []string{"ASIAIR, ASI2600MC Pro 5m 1 night", "Seestar 1m 3 nights"}; !reflect.DeepEqual(with, want) {
		t.Errorf("%q, want %q", with, want)
	}
	lights := map[string]int{}
	for _, n := range k.EachNight {
		photos := must[[]Photo](t)(w.Photos(n.Key))
		for _, p := range photos {
			lights[n.When+" "+p.Kind]++
		}
	}
	want := map[string]int{}
	for _, n := range k.EachNight {
		want[n.When+" Lights"] = 1
	}
	want[k.EachNight[3].When+" Lights"] = 2
	want[k.EachNight[2].When+" Rejected"] = 1
	if !reflect.DeepEqual(lights, want) {
		t.Errorf("photos %v, want %v", lights, want)
	}
	if after := tree(t, d.root); !reflect.DeepEqual(before, after) {
		t.Error("reading the collection changed it")
	}
	// Photos are never filed there.
	for _, p := range must[[]place](t)(libraryPlaces(c.Root)) {
		if p.Program == programSeestar {
			t.Error("the Seestar is offered as a destination")
		}
	}
}

func TestGoalAndNotes(t *testing.T) {
	d := newDrive(t)
	writeFITS(t, filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)/2026/Feb/Night_21/Lights/a.fit")), "x", "EXPTIME = 300.", "DATE-LOC= '2026-02-20T22:00:00'")
	w, _ := d.window("")
	root := must[Collection](t)(w.Collection()).Root
	if err := w.Note("M101 (Pinwheel)", 30, " más Ha \n"); err != nil {
		t.Fatal(err)
	}
	if err := w.Note("M 33", 5, ""); err != nil {
		t.Fatal(err)
	}
	other, _ := d.window("") // another computer
	c := must[Collection](t)(other.Collection())
	if k := c.Objects[0]; k.Goal != 30 || k.Note != "más Ha" || c.Problem != "" {
		t.Errorf("%v %q %q", k.Goal, k.Note, c.Problem)
	}
	if err := w.Note("M101", 0, ""); err != nil { // the same object, without the nickname
		t.Fatal(err)
	}
	path := filepath.Join(root, notesFile)
	if text := readFile(t, path); strings.Contains(text, "Ha") || !strings.Contains(text, "M 33") {
		t.Errorf("after deleting one: %s", text)
	}
	for _, hours := range []float64{-1, math.NaN(), 1e9} {
		if w.Note("M101", hours, "") == nil {
			t.Errorf("%v hours were accepted", hours)
		}
	}
	// A file that is not understood is not replaced.
	writeFile(t, path, "{broken")
	if err := w.Note("M101", 3, ""); err == nil || readFile(t, path) != "{broken" {
		t.Errorf("%v, %s", err, readFile(t, path))
	}
	if c := must[Collection](t)(other.Collection()); c.Problem == "" || len(c.Objects) != 1 {
		t.Errorf("the collection has to open and say it: %q", c.Problem)
	}
}

func TestAstroBin(t *testing.T) {
	night := time.Date(2026, 2, 20, 0, 0, 0, 0, testZone)
	how := settings{Exposure: 300, Gain: "100", Temp: "-5"}
	first := &keptNight{Night: night, Shots: []shot{{Filter: "Ha", How: how}, {Filter: "Ha", How: how}, {Filter: "ha", Flat: true}, {Filter: "OIII", How: how}}}
	second := &keptNight{Night: night.AddDate(0, 0, 1), Shots: []shot{{Filter: "Ha", How: settings{Exposure: .5}}, {How: settings{}}}}
	want := "date,number,duration,gain,sensorCooling,flats\n2026-02-20,2,300,100,-5,1\n2026-02-20,1,300,100,-5,\n2026-02-21,1,0.5,,,\n"
	if got := astroBin([]*keptNight{second, first}); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}
