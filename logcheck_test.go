package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var logNight = time.Date(2026, 3, 10, 0, 0, 0, 0, testZone)

// badAutorun has the lines of a real ASIAIR: five dithers of six that did not
// settle, three photos that could not be solved of four, and a failed focus.
func badAutorun() string {
	var b strings.Builder
	at := time.Date(2026, 3, 10, 22, 0, 0, 0, testZone)
	line := func(after time.Duration, text string) {
		at = at.Add(after)
		b.WriteString(at.Format("2006/01/02 15:04:05 ") + text + "\r\n")
	}
	line(0, "[Autorun|Begin] M 101 Start")
	line(0, "Shooting 6 light frames, exposure 300.0s Bin1")
	for i := range 4 {
		line(0, "Plate Solve")
		if i < 3 {
			line(100*time.Second, "[AutoCenter|End] Plate Solve failed, Star number = 109")
		} else {
			line(5*time.Second, "Solve succeeded: RA:14h4m8s DEC:+54°13'27\" Angle = 1, Star number = 109")
		}
	}
	line(0, "[AutoFocus|Begin] Run AF")
	line(time.Minute, "[AutoFocus|End] Auto focus failed")
	for i := range 6 {
		line(0, fmt.Sprintf("Exposure 300.0s image %d#", i+1))
		line(5*time.Minute, "[Guide] Dither")
		line(0, "[Guide] Dither Settle")
		if i == 0 {
			line(10*time.Second, "[Guide] Settle Done")
		} else {
			line(time.Minute, "[Guide] Settle Timeout")
		}
	}
	line(0, "[Autorun|End] Finish Autorun")
	line(0, "[Autorun|Begin] M 101 Start")
	line(0, "Shooting 20 flat frames, exposure 2.0s Bin1")
	line(0, "Exposure 2.0s image 1#")
	line(time.Minute, "[Autorun|End] Finish Autorun")
	return b.String()
}

func phd(profile, issue string, drops int) string {
	s := "PHD2 version 2.6.13, Log version 2.5. Log enabled at 2026-03-10 21:59:00\n\nGuiding Begins at 2026-03-10 22:00:00\n" +
		"Pixel scale = 2.00 arc-sec/px, Binning = 1, Focal length = 1422 mm\nEquipment Profile = " + profile + "\n" +
		"Camera = ZWO ASI174MM Mini, gain = 285, full size = 1936 x 1216, no dark, no defect map, pixel size = 5.9 um\n" +
		"RA Guide Speed = Unknown, Dec Guide Speed = Unknown, Cal Dec = 16.0, Last Cal Issue = " + issue + ", Timestamp = Unknown\n"
	for i := range 200 {
		s += fmt.Sprintf("%d,%d.0,\"Mount\",0,0,0.3,0.4,0,0,0,,0,,,,326,12.35,0\n", i, i*2)
	}
	for i := range drops {
		s += fmt.Sprintf("%d,%d.0,\"DROP\",,,,,,,,,,,,,0,2.1,3,\"Star lost - low SNR\"\n", 200+i, 400+i*2)
	}
	return s + "Guiding Ends at 2026-03-10 23:00:00\n"
}

func found(nights ...loggedNight) string {
	var c Checkup
	reviewLogs(&c, nights)
	return strings.Join(short(c.Nights), "; ")
}

func TestWhatTheLogsSay(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "log.txt"), badAutorun()) // it is known by its lines
	writeFile(t, filepath.Join(dir, "PHD2_GuideLog_2026-03-10_215900.txt"), phd("", "Rates", 60))
	writeFile(t, filepath.Join(dir, "Autorun_Log_2026-03-10_220000_CHN.txt"), badAutorun())
	writeFile(t, filepath.Join(dir, "notes.txt"), "Settle Timeout")
	f := readFacts([]string{dir, dir}, logNight) // the same log with two objects
	if f.exposed != 1800 || f.running != 2475 || fmt.Sprintf("%.2f", f.guiding()) != "1.00" {
		t.Errorf("light %v of %v, guiding %v", f.exposed, f.running, f.guiding())
	}
	const want = "Settling after a dither: Failed 5 of 6, 5m lost; PHD2 calibration: Doubtful in 1 night; Plate solving: Failed 3 of 4, 5m lost; Guide star: Lost in 23% of its photos; Focus: Failed 1 of 1"
	if got := found(loggedNight{night: logNight, facts: f}); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if other := readFacts([]string{dir}, logNight.AddDate(0, 0, 1)); other.any() {
		t.Errorf("the next night has %+v", other)
	}

	good := t.TempDir()
	writeFile(t, filepath.Join(good, "PHD2_GuideLog_2026-03-10_215900.txt"), phd("", "None", 2))
	if got := found(loggedNight{night: logNight, facts: readFacts([]string{good}, logNight)}); got != "" {
		t.Errorf("a good night: %s", got)
	}
}

func TestWhatNINALogsSay(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "20260310-205000-3.1.2.9001.1234-202603.log"), "----\nDATE|LEVEL|SOURCE|MEMBER|LINE|MESSAGE\n"+
		"2026-03-10T22:00:00.1234|ERROR|CameraVM.cs|Capture|10|Failed after 12.5 s\n   at NINA.Camera()\n"+
		"2026-03-10T22:10:00.1234|ERROR|CameraVM.cs|Capture|10|Failed after 13 s\n"+
		"2026-03-10T22:20:00.1234|WARNING|X.cs|Y|10|Sony - Camera disconnected! Maybe USB connection was interrupted.\n"+
		"2026-03-10T22:30:00.1234|INFO|ImageSolver.cs|Solve|56|Platesolve failed\n"+
		"2026-03-10T22:31:00.1234|WARNING|X.cs|Y|10|AutoFocus did not complete successfully, so restoring the focuser position to 5\n"+
		"2026-03-08T22:00:00.1234|ERROR|CameraVM.cs|Capture|10|Another night\n")
	writeFile(t, filepath.Join(dir, "2026-03-10--22-40-00--id.json"), `{"Filter":"L","CalculatedFocusPoint":{"Position":5,"Value":2.314}}`)
	writeFile(t, filepath.Join(dir, "PHD2_GuideLog_2026-03-10_215900.txt"), phd("EdgeHD", "None", 0))
	f := readFacts([]string{dir}, logNight)
	if got, want := found(loggedNight{night: logNight, facts: f}), "Focus: Failed 1 of 2; PHD2 darks: Not in use; Errors of N.I.N.A.: 3 in 1 night"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if f.errors["Failed after # s"] != 2 || len(f.errors) != 2 {
		t.Errorf("errors %v", f.errors)
	}
	_, events := readLogs(dir, testZone)
	if len(events) != 2 || events[0].What != "Focus failed" || !strings.HasPrefix(events[1].What, "Focus, HFR 2.31") {
		t.Errorf("events %+v", events)
	}
}

// What was hidden comes back only if it happens in a newer night.
func TestLogsInTheCheckup(t *testing.T) {
	d := newDrive(t)
	add := func(day string, date string) {
		night := filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)/2026/Mar/"+day))
		writeFITS(t, filepath.Join(night, "Lights", day+".fit"), day, "EXPTIME = 300.", "DATE-LOC= '"+date+"T22:00:00'")
		writeFile(t, filepath.Join(night, "Logs", "Autorun_Log_"+date+"_220000.txt"), strings.ReplaceAll(badAutorun(), "2026/03/10", strings.ReplaceAll(date, "-", "/")))
	}
	add("Night_11", "2026-03-10")
	w, _ := d.window("")
	must[Collection](t)(w.Collection())
	c := must[Checkup](t)(w.Checkup())
	if len(c.Nights) != 3 || len(c.Logs) != 1 || c.Logs[0].Used != "30m of 41m" || c.Logs[0].Objects != "M101 (Pinwheel)" {
		t.Fatalf("%q, %+v", short(c.Nights), c.Logs)
	}
	if err := w.Ignore(c.Nights[0].Key, true); err != nil {
		t.Fatal(err)
	}
	if c = must[Checkup](t)(w.Checkup()); len(c.Nights) != 2 || len(c.Ignored) != 1 {
		t.Errorf("not hidden: %q", short(c.Nights))
	}
	add("Night_12", "2026-03-11")
	must[Collection](t)(w.Collection())
	if c = must[Checkup](t)(w.Checkup()); len(c.Nights) != 3 || c.Nights[0].Now != "Failed 10 of 12, 10m lost" {
		t.Errorf("after another bad night: %q", short(c.Nights))
	}
	r := judged(t, w, filepath.Join(d.root, filepath.FromSlash(asiair+"M101 (Pinwheel)/2026/Mar/Night_12")))
	if len(r.Notes) != 3 || r.Notes[0] != "Settling after a dither: failed 5 of 6, 5m lost" {
		t.Errorf("in the night: %q", r.Notes)
	}
}

func TestLogWithoutDateInItsName(t *testing.T) {
	path := filepath.Join(t.TempDir(), "log.txt")
	copied := time.Date(2026, 5, 1, 12, 0, 0, 0, testZone) // when it was copied
	check := func(text string, covers, others bool) {
		t.Helper()
		writeFile(t, path, text)
		if c, o := logOfNight(path, copied, logNight); c != covers || o != others {
			t.Errorf("%q: %v, %v", text, c, o)
		}
	}
	check("Log enabled at 2026/03/10 20:00:00\n2026/03/11 06:00:00 end", true, false)
	check("2026/03/12 20:00:00 x", false, true)
	check("2026/03/08 20:00:00 x\n2026/03/10 20:00:00 x\n", true, true) // one for several nights
	check("nothing", false, false)
	copied = logNight.Add(22 * time.Hour)
	check("nothing", true, false)
}

// One log for several nights is copied with each, and stays for the next.
func TestLogOfSeveralNightsStays(t *testing.T) {
	d := newDrive(t)
	d.shot("LIGHT/a.fits", "LIGHT", "M 101", "2026-03-10T22:00:00")
	writeFile(t, filepath.Join(d.src, "log", "log.txt"), "2026/03/08 20:00:00 x\n2026/03/10 20:00:00 x\n")
	writeFile(t, filepath.Join(d.src, "log", "one.txt"), "2026/03/10 20:00:00 x\n")
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	if out := must[Result](t)(w.Transfer([]int{0})); !out.OK {
		t.Fatalf("%+v", out)
	}
	wantFiles(t, filepath.Join(d.root, filepath.FromSlash(m101Night), "Logs"), "log.txt", "one.txt")
	wantFiles(t, d.src, "log/log.txt")

	// And in the terminal.
	screen = nil
	d = newDrive(t)
	d.shot("LIGHT/a.fits", "LIGHT", "M 101", "2026-03-10T22:00:00")
	writeFile(t, filepath.Join(d.src, "log", "log.txt"), "2026/03/08 20:00:00 x\n2026/03/10 20:00:00 x\n")
	if err := d.run("", d.src+"\n\n\n\n\ny\nn\n"); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, filepath.Join(d.root, filepath.FromSlash(m101Night), "Logs"), "log.txt")
	wantFiles(t, d.src, "log/log.txt")
}

func TestTakesTheLogsOfOtherPrograms(t *testing.T) {
	d := newDrive(t)
	d.shot("LIGHT/a.fits", "LIGHT", "M 101", "2026-03-10T22:00:00")
	local, home := t.TempDir(), t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	t.Setenv("USERPROFILE", home)
	t.Setenv("OneDrive", "")
	focus, guide := filepath.Join(local, "NINA", "AutoFocus"), filepath.Join(home, "Documents", "PHD2")
	writeFile(t, filepath.Join(focus, "2026-03-10--22-40-00--id.json"), `{}`)
	writeFile(t, filepath.Join(focus, "2026-03-01--22-40-00--id.json"), `{}`)
	writeFile(t, filepath.Join(guide, "PHD2_GuideLog_2026-03-10_215900.txt"), phd("EdgeHD", "None", 0))
	when := time.Date(2026, 3, 11, 1, 0, 0, 0, testZone)
	if err := os.Chtimes(filepath.Join(guide, "PHD2_GuideLog_2026-03-10_215900.txt"), when, when); err != nil {
		t.Fatal(err)
	}
	w, _ := d.window("")
	must[Review](t)(w.Read([]string{d.src}))
	if out := must[Result](t)(w.Transfer([]int{0})); !out.OK {
		t.Fatalf("%+v", out)
	}
	wantFiles(t, filepath.Join(d.root, filepath.FromSlash(m101Night), "Logs"), "2026-03-10--22-40-00--id.json", "PHD2_GuideLog_2026-03-10_215900.txt")
	wantFiles(t, focus, "2026-03-01--22-40-00--id.json", "2026-03-10--22-40-00--id.json") // they stay
	wantFiles(t, guide, "PHD2_GuideLog_2026-03-10_215900.txt")
	wantFiles(t, d.src)
}
