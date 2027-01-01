package main

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Headers as ASIAIR and N.I.N.A. write them.
func TestEquipmentAndSubs(t *testing.T) {
	shot := func(seconds, focal, gain string) settings {
		return settingsFrom(map[string]string{"CREATOR": "ZWO ASIAIR Plus", "INSTRUME": "ZWO ASI2600MC Pro", "TELESCOP": "ZWO AM5N",
			"FOCALLEN": focal, "EXPTIME": seconds, "GAIN": gain, "SET-TEMP": "-5"})
	}
	all := []settings{shot("90.", "1466", "100"), shot("180.", "1468", "100."), shot("180.", "1470", "100")}
	for _, c := range []struct {
		name, got, want string
	}{
		{"equipment", equipment(all), "ASIAIR, ASI2600MC Pro, ZWO AM5N, 1468 mm"},
		{"subs", subs(all), "2 × 180s, 1 × 90s, gain 100, -5 °C"},
		{"two telescopes", equipment(append(all, shot("60.", "250", "100"))), "ASIAIR, ASI2600MC Pro, ZWO AM5N, 250 mm and 1468 mm"},
		{"nothing known", equipment([]settings{settingsFrom(nil)}), ""},
		{"nothing known", subs([]settings{settingsFrom(nil)}), "1 × unknown exposure"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}

func TestWindowCollectionDetails(t *testing.T) {
	d := newDrive(t)
	photo := func(path, filter, seconds string, more ...string) {
		writeFITS(t, filepath.Join(d.root, filepath.FromSlash(asiair+path)), "x", "CREATOR = 'ZWO ASIAIR Plus'", "INSTRUME= 'ZWO ASI2600MC Pro'",
			"GUIDECAM= 'ZWO ASI174MM Mini'", "FILTER  = '"+filter+"'", "EXPTIME =  "+seconds, "GAIN    = 100", strings.Join(more, ""))
	}
	photo("M101/2026/Mar/Night_17/Lights/a.fit", "RGB", "180.", "DATE-LOC= '2026-03-16T22:00:00'")
	photo("M101/2026/Mar/Night_17/Lights/b.fit", "RGB", "180.", "DATE-LOC= '2026-03-16T23:00:00'")
	photo("M101/2026/Mar/Night_17/Flats/f.fit", "RGB", "1.")
	photo("M101/2026/Mar/Night_19/Lights/c.fit", "", "300.")
	photo("Rejected/M101/2026/Mar/Night_17/Lights/r.fit", "RGB", "180.")
	final := filepath.Join(d.root, filepath.FromSlash(asiair+"M101/Final"))
	writeFile(t, filepath.Join(d.root, filepath.FromSlash(asiair+"M101/2026/Mar/Night_17/Logs/a.txt")), "log")
	writeFile(t, filepath.Join(final, "old.png"), "broken")
	writeFile(t, filepath.Join(final, "project.tif"), "x")
	var png1 bytes.Buffer
	if err := png.Encode(&png1, image.NewRGBA(image.Rect(0, 0, 400, 200))); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(final, "new.png"), png1.String())
	if err := os.Chtimes(filepath.Join(final, "old.png"), testNow.AddDate(-1, 0, 0), testNow.AddDate(-1, 0, 0)); err != nil {
		t.Fatal(err)
	}
	w, _ := d.window("")
	c := must[Collection](t)(w.Collection())
	if len(c.Objects) != 1 {
		t.Fatalf("%+v", c)
	}
	o := c.Objects[0]
	var bytes64 int64 // what is really in the drive
	for _, kind := range []string{"Lights", "Flats"} {
		found, _ := filepath.Glob(filepath.Join(d.root, filepath.FromSlash(asiair+"M101"), "*", "*", "*", kind, "*.fit*"))
		for _, path := range found {
			info, _ := os.Stat(path)
			bytes64 += info.Size()
		}
	}
	if want := []Setup{{Gear: "ASIAIR, ASI2600MC Pro", Guide: "ASI174MM Mini", With: "ASIAIR, ASI2600MC Pro", Hours: "11m", Bytes: bytes64, Seconds: 660, Nights: 2, Filters: []Amount{
		{Name: "RGB", Time: "6m", How: "2 × 180s, gain 100", Fraction: 1},
		{Name: "unknown filter", Time: "5m", How: "1 × 300s, gain 100", Fraction: 300.0 / 360},
	}}}; !reflect.DeepEqual(o.Setups, want) {
		t.Errorf("setups %+v\nwant   %+v", o.Setups, want)
	}
	dir := filepath.Join(d.root, filepath.FromSlash(asiair+"M101"))
	night := func(day string) string { return filepath.Join(dir, "2026", "Mar", day) }
	if want := []KeptNight{
		{When: "Night_19 Mar 2026, 18 to 19", Hours: "5m", Key: night("Night_19"), Folder: night("Night_19"), Size: "0.0 MB", Filters: []Amount{{Name: "unknown filter", Time: "5m", Count: 1, How: "1 × 300s, gain 100"}}},
		{When: "Night_17 Mar 2026, 16 to 17", Hours: "6m", From: "22:00", To: "23:03", Key: night("Night_17"), Folder: night("Night_17"), Size: "0.0 MB", Flats: 1, Logs: 1, Rejected: 1,
			Filters: []Amount{{Name: "RGB", Time: "6m", Count: 2, How: "2 × 180s, gain 100"}}},
	}; !reflect.DeepEqual(o.EachNight, want) {
		t.Errorf("nights %+v\nwant   %+v", o.EachNight, want)
	}
	if len(o.Pictures) != 2 || o.Pictures[0].Name != "new.png" || !reflect.DeepEqual(o.Folders, []string{dir}) {
		t.Errorf("pictures %+v, folders %q", o.Pictures, o.Folders)
	}
	data, err := w.gallery.get(context.Background(), o.Pictures[0].ID, 100)
	if small, _, decodeErr := image.Decode(bytes.NewReader(data)); err != nil || decodeErr != nil || small.Bounds().Dx() != 100 || small.Bounds().Dy() != 50 {
		t.Errorf("picture: %v, %v", err, decodeErr)
	}
	for _, id := range []string{"", "x", filepath.Join(dir, "Final", "old.png")} {
		if _, err := w.gallery.get(context.Background(), id, 100); err == nil {
			t.Errorf("%q could be read", id)
		}
	}
	if _, err := w.gallery.get(context.Background(), o.Pictures[1].ID, 100); err == nil {
		t.Error("a broken picture was accepted")
	}
	if o.Rejected != 1 || c.Lights != 3 {
		t.Errorf("rejected %d, lights %d", o.Rejected, c.Lights)
	}
}
