package main

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCalibrationReminders(t *testing.T) {
	d := newDrive(t)
	n, temp := 0, "-5."
	shoot := func(path, kind, date, offset, seconds string) {
		n++
		writeFITS(t, filepath.Join(d.root, filepath.FromSlash(path), fmt.Sprintf("%d.fit", n)), "x", "IMAGETYP= '"+kind+"'", "GAIN    = 100", "OFFSET  = "+offset, "SET-TEMP= "+temp, "EXPTIME = "+seconds, "DATE-LOC= '"+date+"T22:00:00'")
	}
	base := filepath.ToSlash(filepath.Dir(filepath.FromSlash(asiair + "x")))
	beside := filepath.ToSlash(filepath.Dir(filepath.FromSlash(base)))
	shoot(base+"/M101/2026/Feb/Night_21/Lights", "Light", "2026-02-20", "50", "300.")
	at := func(now string) []Reminder {
		t.Helper()
		desk, _ := d.window("")
		when := must[time.Time](t)(time.ParseInLocation("2006-01-02", now, testZone))
		desk.now = func() time.Time { return when }
		return must[Collection](t)(desk.Collection()).Calibration
	}
	check := func(what, now string, want ...Reminder) {
		t.Helper()
		got := at(now)
		for i := range got {
			if got[i].Title == "" || got[i].Now == "" || got[i].Key == "" {
				t.Errorf("%s: it cannot be shown short: %+v", what, got[i])
			}
			got[i] = Reminder{Text: got[i].Text, Missing: got[i].Missing}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
		}
	}
	check("nobody asked for bias", "2027-02-20")
	shoot(beside+"/Bias/old", "Bias", "2025-06-01", "50", "0.001")
	shoot(beside+"/Bias/new", "Bias", "2026-02-20", "50", "0.001")
	check("recent", "2026-08-20")
	check("old, by the newest ones", "2026-12-31", Reminder{Text: "ASI2600MC Pro: your bias are from 20 Feb 2026, 10 months ago. It may be time for new ones (gain 100, offset 50).", Missing: false})

	// The same camera with N.I.N.A. uses them, if nothing changed.
	shoot(ninaDir+"M101/2026/Mar/Night_02/Lights", "LIGHT", "2026-03-01", "50", "300.")
	check("the same settings in another program", "2026-04-01")
	shoot(ninaDir+"M101/2026/Mar/Night_03/Lights", "LIGHT", "2026-03-02", "30", "300.")
	check("another offset", "2026-04-01", Reminder{Text: "ASI2600MC Pro: you have no bias like your last lights (gain 100, offset 30).", Missing: true})

	// Darks also need the same exposure.
	shoot(beside+"/Bias/new", "Bias", "2026-03-03", "30", "0.001")
	shoot(beside+"/Darks", "Dark", "2026-03-03", "30", "180.")
	check("other exposure", "2026-04-01", Reminder{Text: "ASI2600MC Pro: you have no darks like your last lights (gain 100, offset 30, -5 °C, 300s).", Missing: true})
	shoot(beside+"/Darks", "Dark", "2026-03-03", "30", "300.")
	check("all there", "2026-04-01")

	// Another night can be colder: the same bias, and not the same darks.
	temp = "-10."
	shoot(ninaDir+"M101/2026/Mar/Night_05/Lights", "LIGHT", "2026-03-04", "30", "300.")
	check("colder", "2026-04-01", Reminder{Text: "ASI2600MC Pro: you have no darks like your last lights (gain 100, offset 30, -10 °C, 300s).", Missing: true})
	shoot(beside+"/Darks", "Dark", "2026-03-05", "30", "300.")

	// The first night of another camera.
	shoot(strings.Replace(ninaDir, "ASI2600MC Pro", "ASI585MC Pro", 1)+"M57/2026/Mar/Night_06/Lights", "LIGHT", "2026-03-05", "10", "60.")
	check("another camera", "2026-04-01", Reminder{Text: "ASI585MC Pro: you have no bias like your last lights (gain 100, offset 10).", Missing: true})
}
