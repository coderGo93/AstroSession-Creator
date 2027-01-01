package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"image"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const fieldW, fieldH = 640, 480

// field is a made up sky: stars, a galaxy fainter than the noise of a photo, a
// lens that darkens the corners and a speck of dust.
type field struct{ stars [][3]float64 }

func newField() field {
	r := rand.New(rand.NewSource(7))
	var f field
	for range 70 {
		f.stars = append(f.stars, [3]float64{r.Float64()*600 - 300, r.Float64()*440 - 220, 3000 + r.Float64()*25000})
	}
	return f
}

func shade(x, y float64) float64 {
	dx, dy := (x-320)/400, (y-240)/400
	s := 1 - 0.5*(dx*dx+dy*dy)
	if math.Hypot(x-480, y-120) < 20 {
		s *= 0.8
	}
	return s
}

// write makes a photo of the field, turned and moved.
func (f field) write(t *testing.T, path string, seed int64, turn, dx, dy, clear float64, trail bool, cards ...string) {
	t.Helper()
	r := rand.New(rand.NewSource(seed))
	light := make([]float64, fieldW*fieldH)
	cos, sin := math.Cos(turn), math.Sin(turn)
	place := func(x, y float64) (float64, float64) { return 320 + cos*x - sin*y + dx, 240 + sin*x + cos*y + dy }
	gx, gy := place(-60, 40)
	for y := range fieldH {
		for x := range fieldW {
			d := math.Hypot(float64(x)-gx, float64(y)-gy)
			light[y*fieldW+x] = 1000 + clear*35*math.Exp(-d*d/2/25/25)
			if trail && math.Abs(float64(y)-100-float64(x)/4) < 2 {
				light[y*fieldW+x] += 4000
			}
		}
	}
	for _, s := range f.stars {
		sx, sy := place(s[0], s[1])
		for y := int(sy) - 9; y <= int(sy)+9; y++ {
			for x := int(sx) - 9; x <= int(sx)+9; x++ {
				if x >= 0 && y >= 0 && x < fieldW && y < fieldH {
					d := math.Hypot(float64(x)-sx, float64(y)-sy)
					light[y*fieldW+x] += clear * s[2] * math.Exp(-d*d/2/1.8/1.8)
				}
			}
		}
	}
	data := make([]byte, 0, len(light)*2)
	for i, v := range light {
		v = 500 + v*shade(float64(i%fieldW), float64(i/fieldW)) + r.NormFloat64()*60
		data = binary.BigEndian.AppendUint16(data, uint16(int(min(max(v, 0), 65535))-32768))
	}
	writeFITS(t, path, string(data), append([]string{"BITPIX  = 16", "NAXIS   = 2", fmt.Sprintf("NAXIS1  = %d", fieldW), fmt.Sprintf("NAXIS2  = %d", fieldH), "BZERO   = 32768", "BAYERPAT= 'RGGB'"}, cards...)...)
}

func writeFlat(t *testing.T, path string) {
	t.Helper()
	data := make([]byte, 0, fieldW*fieldH*2)
	for i := range fieldW * fieldH {
		data = binary.BigEndian.AppendUint16(data, uint16(int(30000*shade(float64(i%fieldW), float64(i/fieldW)))-32768))
	}
	writeFITS(t, path, string(data), "BITPIX  = 16", "NAXIS   = 2", fmt.Sprintf("NAXIS1  = %d", fieldW), fmt.Sprintf("NAXIS2  = %d", fieldH), "BZERO   = 32768", "BAYERPAT= 'RGGB'")
}

func around(p *image.RGBA, x, y, size int) float64 {
	sum, n := 0, 0
	for dy := -size; dy <= size; dy++ {
		for dx := -size; dx <= size; dx++ {
			i := p.PixOffset(x+dx, y+dy)
			sum += int(p.Pix[i]) + int(p.Pix[i+1]) + int(p.Pix[i+2])
			n += 3
		}
	}
	return float64(sum) / float64(n)
}

func TestStackLights(t *testing.T) {
	dir, f := t.TempDir(), newField()
	flat := filepath.Join(dir, "flat.fit")
	writeFlat(t, flat)
	var lights []lightFrame
	for i := range 26 {
		path := filepath.Join(dir, fmt.Sprintf("%02d.fit", i))
		turn, clear := 0.06*float64(i%3), 1.0
		if i >= 13 {
			turn += math.Pi // after crossing the meridian
		}
		if i == 9 || i == 20 {
			clear = 0 // clouds
		}
		f.write(t, path, int64(i), turn, float64(i%5)*3-6, float64(i%4)*2-3, clear, i%6 == 2)
		lights = append(lights, lightFrame{path, []string{flat}})
	}
	before := tree(t, dir)
	var steps []stacked
	if err := stackLights(context.Background(), lights, func(s stacked) {
		if s.Picture != nil {
			steps = append(steps, s)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if len(steps) < 2 {
		t.Fatalf("%d pictures, want several that improve", len(steps))
	}
	last := steps[len(steps)-1]
	if last.Used != 24 || last.Seen != 26 || last.Total != 26 {
		t.Errorf("used %d of %d seen, %d in total; want 24 without the clouds", last.Used, last.Seen, last.Total)
	}
	if !reflect.DeepEqual(tree(t, dir), before) {
		t.Error("it changed the folder")
	}

	// Where the reference has the center of the field is not known, but the
	// galaxy is the only wide light.
	p := last.Picture
	w, h := p.Rect.Dx(), p.Rect.Dy()
	var values []float64
	brightest := 0.0
	for y := 14; y < h-14; y += 4 {
		for x := 14; x < w-14; x += 4 {
			v := around(p, x, y, 8)
			values = append(values, v)
			brightest = max(brightest, v)
		}
	}
	sky := median(values)
	if sky < 10 || sky > 60 {
		t.Errorf("the sky is %.0f", sky)
	}
	if brightest < sky*2 {
		t.Errorf("the galaxy does not show: %.0f over a sky of %.0f", brightest, sky)
	}
	for _, c := range [][2]int{{12, 12}, {w - 13, 12}, {12, h - 13}, {w - 13, h - 13}} {
		var spots []float64 // a star may be in one of them
		for dy := -8; dy <= 8; dy += 4 {
			for dx := -8; dx <= 8; dx += 4 {
				spots = append(spots, around(p, c[0]+dx, c[1]+dy, 2))
			}
		}
		if v := median(spots); v < sky*0.5 || v > sky*2.5 {
			t.Errorf("the corner %v is %.0f with a sky of %.0f", c, v, sky)
		}
	}
}

func TestFlatsRemoveTheShadows(t *testing.T) {
	dir, light := t.TempDir(), field{} // only sky
	photo, flat := filepath.Join(dir, "a.fit"), filepath.Join(dir, "flat.fit")
	light.write(t, photo, 1, 0, 0, 0, 0, false)
	writeFlat(t, flat)
	uneven := func(flats []string) (least, most float64) { // light of some places, compared with the center
		p, err := readSmall(photo)
		if err != nil {
			t.Fatal(err)
		}
		f := &masterFlats{made: make(map[string]*flatOnce)}
		f.correct(p, flats)
		at := func(x, y int) float64 { return tile(p.c[1], p.w, x/2, y/2, 16, 0.5) - 500 }
		corner, other, dust, center := at(0, 0), at(600, 440), at(465, 105), at(320, 240)
		return min(corner, other, dust) / center, max(corner, other, dust) / center
	}
	if least, _ := uneven(nil); least > 0.85 {
		t.Fatalf("the photo has no shadows to remove: %.2f", least)
	}
	if least, most := uneven([]string{flat}); least < 0.96 || most > 1.04 {
		t.Errorf("with flats the light goes from %.2f to %.2f", least, most)
	}
}

func TestStackLightsGivesUp(t *testing.T) {
	dir, f := t.TempDir(), newField()
	var clear, clouds []lightFrame
	for i := range 6 {
		a, b := filepath.Join(dir, fmt.Sprintf("a%d.fit", i)), filepath.Join(dir, fmt.Sprintf("b%d.fit", i))
		f.write(t, a, int64(i), 0, float64(i), 0, 1, false)
		f.write(t, b, int64(i), 0, 0, 0, 0, false)
		clear, clouds = append(clear, lightFrame{Path: a}), append(clouds, lightFrame{Path: b})
	}
	none := func(stacked) {}
	if err := stackLights(context.Background(), clear, none); err != nil {
		t.Errorf("good photos without flats: %v", err)
	}
	if err := stackLights(context.Background(), clouds, none); err == nil {
		t.Error("only clouds gave no error")
	}
	if err := stackLights(context.Background(), []lightFrame{{Path: filepath.Join(dir, "gone.fit")}}, none); err == nil {
		t.Error("a missing photo gave no error")
	}
	ctx, stop := context.WithCancel(context.Background())
	stop()
	if err := stackLights(ctx, clear, func(stacked) { t.Error("showed something after stopping") }); err != context.Canceled {
		t.Errorf("stopped: %v", err)
	}
}

func TestSpreadKeepsAll(t *testing.T) {
	for _, n := range []int{0, 1, 2, 3, 12, 264} {
		var in []lightFrame
		for i := range n {
			in = append(in, lightFrame{Path: fmt.Sprint(i)})
		}
		seen := map[string]bool{}
		for _, l := range spread(in) {
			seen[l.Path] = true
		}
		if len(seen) != n || len(spread(in)) != n {
			t.Errorf("%d became %d", n, len(seen))
		}
	}
}

func TestWindowPreview(t *testing.T) {
	d, f := newDrive(t), newField()
	night := filepath.Join(d.root, filepath.FromSlash(asiair+"M101/2026/Mar/Night_17"))
	for i := range 5 {
		f.write(t, filepath.Join(night, "Lights", fmt.Sprintf("%d.fit", i)), int64(i), 0, float64(i), 0, 1, false, "FILTER  = 'RGB'", "EXPTIME = 180")
	}
	f.write(t, filepath.Join(night, "Lights", "ha.fit"), 9, 0, 0, 0, 1, false, "FILTER  = 'Ha'", "EXPTIME = 300")
	before := tree(t, d.root)
	w, _ := d.window("")
	steps := make(chan OutlookStep, 20)
	w.onOutlook = func(s OutlookStep) { steps <- s }
	object := func() Kept { return must[Collection](t)(w.Collection()).Objects[0] }

	o := object()
	if o.Preview == nil || o.Preview.Picture != nil || o.Preview.Total != 5 || o.Preview.What != "RGB lights" {
		t.Fatalf("before: %+v", o.Preview)
	}
	if err := w.Preview("M102"); err == nil {
		t.Error("previewed an object that is not there")
	}
	if err := w.Preview(o.Name); err != nil {
		t.Fatal(err)
	}
	var last OutlookStep
	for !last.Done {
		select {
		case last = <-steps:
		case <-time.After(20 * time.Second):
			t.Fatal("it did not finish")
		}
	}
	if last.Problem != "" || last.Used != 5 || last.Picture == nil {
		t.Fatalf("last: %+v", last)
	}
	if data, err := w.gallery.get(context.Background(), last.Picture.ID, 200); err != nil || !bytes.HasPrefix(data, []byte("\xff\xd8")) {
		t.Errorf("picture: %v", err)
	}
	w.StopPreview()
	if !reflect.DeepEqual(tree(t, d.root), before) {
		t.Error("the preview changed the library")
	}

	if o = object(); o.Preview.Picture == nil || o.Preview.Used != 5 {
		t.Errorf("it was not kept: %+v", o.Preview)
	} else if _, err := w.gallery.get(context.Background(), o.Preview.Picture.ID, 200); err != nil {
		t.Errorf("the one kept: %v", err)
	}
	f.write(t, filepath.Join(night, "Lights", "new.fit"), 8, 0, 0, 0, 1, false, "FILTER  = 'RGB'", "EXPTIME = 180")
	if o = object(); o.Preview.Picture != nil {
		t.Error("a new photo did not make the old preview useless")
	}

	if err := w.Preview(o.Name); err != nil { // stopping closes all the photos
		t.Fatal(err)
	}
	w.StopPreview()
	select {
	case <-w.outlooks.done:
	default:
		t.Error("it is still reading after stopping")
	}
	for len(steps) > 0 {
		if s := <-steps; s.Done {
			t.Error("it went on to the end")
		}
	}
	if err := os.Rename(d.root, d.root+" gone"); err != nil {
		t.Errorf("the drive is still in use: %v", err)
	}
	if kept := tree(t, filepath.Dir(w.memory.path)); !strings.Contains(strings.Join(kept, " "), ".preview") || strings.Contains(strings.Join(kept, " "), ".new") {
		t.Errorf("kept: %q", kept)
	}
}

func TestPileUsesEachPhotoByItsNoise(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	const side, trail = 200, 50 // one photo has a satellite in a row
	var batch []*plane
	for k := range stackBatch {
		noise := 1.0
		if k == 4 {
			noise = 5 // thin clouds
		}
		v := make([]float32, side*side)
		for i := range v {
			v[i] = float32(10 + r.NormFloat64()*noise)
			if k == 7 && i/side == trail {
				v[i] += 100
			}
		}
		batch = append(batch, &plane{w: side, h: side, mono: true, c: [3][]float32{v, v, v}, noise: [3]float64{noise, noise, noise}})
	}
	p := newPile(batch[0])
	p.add(batch)
	sum, squares, row := 0.0, 0.0, 0.0
	for i := range p.count {
		v := p.sum[0][i]/p.weight[0][i] - 10
		sum += v
		squares += v * v
		if i/side == trail {
			row += v / side
		}
	}
	// The best possible is 0.30; the plain average gives 0.50.
	if noise := math.Sqrt(squares / side / side); noise > 0.32 {
		t.Errorf("the noise is %.3f", noise)
	}
	if mean := sum / side / side; math.Abs(mean) > 0.01 {
		t.Errorf("the light changed by %.3f", mean)
	}
	if math.Abs(row) > 0.15 {
		t.Errorf("the satellite left %.2f", row)
	}
}
