package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// skyPhoto writes a 16 bit photo: a flat sky with a bright square of 40 × 40 at
// 100,60, only in the red pixels when it has a color matrix.
func skyPhoto(t *testing.T, path, pattern string, more ...string) {
	t.Helper()
	const w, h = 400, 200
	var data bytes.Buffer
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := 1000 + (x*7+y*13)%50
			inside := x >= 100 && x < 140 && y >= 60 && y < 100
			if inside && (pattern == "" || x%2 == 0 && y%2 == 0) {
				v = 60000
			}
			_ = binary.Write(&data, binary.BigEndian, int16(v-32768))
		}
	}
	cards := append([]string{"BITPIX  = 16", "NAXIS   = 2", "NAXIS1  = 400", "NAXIS2  = 200", "BZERO   = 32768", "BSCALE  = 1"}, more...)
	if pattern != "" {
		cards = append(cards, "BAYERPAT= '"+pattern+"'")
	}
	writeFITS(t, path, data.String(), cards...)
}

func TestFITSPicture(t *testing.T) {
	dir := t.TempDir()
	at := func(p *image.RGBA, x, y int) (color [3]int) { // the average around a point
		n := 0
		for dy := -8; dy <= 8; dy++ {
			for dx := -8; dx <= 8; dx++ {
				i := p.PixOffset((x+dx)*p.Rect.Dx()/400, (y+dy)*p.Rect.Dy()/200)
				for c := range color {
					color[c] += int(p.Pix[i+c])
				}
				n++
			}
		}
		for c := range color {
			color[c] /= n
		}
		return color
	}
	for _, c := range []struct {
		name, pattern string
		more          []string
		bright        [3]bool
	}{
		{"mono", "", nil, [3]bool{true, true, true}},
		{"red first", "RGGB", nil, [3]bool{true, false, false}},
		{"blue first", "BGGR", nil, [3]bool{false, false, true}},
		{"moved matrix", "BGGR", []string{"XBAYROFF= 1", "YBAYROFF= 1"}, [3]bool{true, false, false}},
	} {
		for _, side := range []int{400, 100, 33} {
			path := filepath.Join(dir, c.name+".fits")
			skyPhoto(t, path, c.pattern, c.more...)
			p, err := fitsPicture(path, side)
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if p.Rect.Dx() > side || p.Rect.Dx() < side/2 {
				t.Errorf("%s: %d wide for %d", c.name, p.Rect.Dx(), side)
			}
			sky, square := at(p, 300, 150), at(p, 120, 80)
			for i, bright := range c.bright {
				if sky[i] < 30 || sky[i] > 110 {
					t.Errorf("%s %d: sky %v", c.name, side, sky)
				}
				if (square[i] > 200) != bright {
					t.Errorf("%s %d: square %v, want bright %v", c.name, side, square, c.bright)
				}
			}
		}
	}
}

func TestFITSPictureRefuses(t *testing.T) {
	dir := t.TempDir()
	size := []string{"BITPIX  = 16", "NAXIS   = 2", "NAXIS1  = 40", "NAXIS2  = 40"}
	for name, c := range map[string]struct {
		cards []string
		bytes int
	}{
		"good":       {size, 3200},
		"incomplete": {size, 3000},
		"no image":   {nil, 3200},
		"huge":       {[]string{"BITPIX  = 16", "NAXIS   = 2", "NAXIS1  = 4000000", "NAXIS2  = 4000000"}, 3200},
		"negative":   {[]string{"BITPIX  = 16", "NAXIS   = 2", "NAXIS1  = -40", "NAXIS2  = 40"}, 3200},
		"format":     {[]string{"BITPIX  = 7", "NAXIS   = 2", "NAXIS1  = 40", "NAXIS2  = 40"}, 3200},
	} {
		path := filepath.Join(dir, name+".fits")
		writeFITS(t, path, strings.Repeat("a", c.bytes), c.cards...)
		if _, err := fitsPicture(path, 20); (err == nil) != (name == "good") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestPhotosOfANight(t *testing.T) {
	d := newDrive(t)
	objects := filepath.Join(d.root, filepath.FromSlash(asiair))
	night := filepath.Join(objects, "M101 (Pinwheel)", "2026", "Mar", "Night_17")
	skyPhoto(t, filepath.Join(night, "Lights", "a.fit"), "RGGB", "DATE-LOC= '2026-03-17T01:00:00'", "FILTER  = 'RGB'", "EXPTIME = 180")
	skyPhoto(t, filepath.Join(night, "Lights", "b.fit"), "RGGB", "DATE-LOC= '2026-03-16T22:00:00'")
	writeFile(t, filepath.Join(night, "Lights", "notes.txt"), "x")
	skyPhoto(t, filepath.Join(night, "Flats", "f.fit"), "RGGB")
	skyPhoto(t, filepath.Join(objects, "Rejected", "M101", "2026", "Mar", "Night_17", "Lights", "r.fit"), "RGGB")
	before := tree(t, d.root)

	w, _ := d.window("")
	photos, err := w.Photos(night)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range photos {
		got = append(got, p.Kind+" "+p.Name+" "+p.Time)
	}
	if want := "Lights b.fit 22:00|Lights a.fit 01:00|Rejected r.fit |Flats f.fit "; strings.Join(got, "|") != want {
		t.Errorf("got  %q\nwant %q", strings.Join(got, "|"), want)
	}
	if photos[1].How != "RGB 180s" {
		t.Errorf("how: %q", photos[1].How)
	}
	if data, err := w.gallery.get(context.Background(), photos[0].ID, 100); err != nil || len(data) == 0 {
		t.Errorf("picture: %v", err)
	}
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := w.gallery.get(gone, photos[1].ID, 100); err == nil {
		t.Error("drew a photo that is no longer on screen")
	}
	if _, err := w.Photos(t.TempDir()); err == nil {
		t.Error("listed a folder outside the library")
	}
	if after := tree(t, d.root); !reflect.DeepEqual(after, before) {
		t.Error("looking at the photos changed the library")
	}
}

func TestWalkPhotosKeepsTheOrder(t *testing.T) {
	dir := t.TempDir()
	for i := range 300 {
		name := filepath.Join(dir, fmt.Sprintf("%d", i%7), fmt.Sprintf("%03d", i))
		switch {
		case i%10 == 0:
			writeFile(t, name+".fit", "broken")
		case i%10 == 1:
			writeFile(t, name+".txt", "x")
		default:
			writeFITS(t, name+".fit", "", fmt.Sprintf("OBJECT  = 'n%03d'", i))
		}
	}
	var want, got []string
	if err := walkFiles(dir, func(path string, _ os.FileInfo) { want = append(want, path) }); err != nil {
		t.Fatal(err)
	}
	broken := 0
	err := walkPhotos(dir, func(path string, _ os.FileInfo, header map[string]string, err error) {
		got = append(got, path)
		name := filepath.Base(path)
		if err != nil {
			broken++
		} else if isFITS(path) && header["OBJECT"] != "n"+name[:3] {
			t.Errorf("%s has the header of %q", name, header["OBJECT"])
		}
	})
	if err != nil || len(want) != 300 || !reflect.DeepEqual(got, want) {
		t.Errorf("%v: %d of %d, or in another order", err, len(got), len(want))
	}
	if broken != 30 {
		t.Errorf("%d broken, want 30", broken)
	}
	if err := walkPhotos(filepath.Join(dir, "gone"), func(string, os.FileInfo, map[string]string, error) {}); err == nil {
		t.Error("a missing folder gave no error")
	}
}
