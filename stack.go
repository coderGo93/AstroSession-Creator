package main

import (
	"context"
	"errors"
	"image"
	"math"
	"math/bits"
	"os"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"sync"
)

// A quick look at how an object would be: its lights, made small, corrected
// with the flats, aligned by their stars and added together. It only reads, and
// it is for deciding if there is enough light, not for replacing PixInsight.

const (
	stackSide  = 1600
	stackBatch = 12 // photos in memory at once; the strange values of each batch are left out
	cloudy     = 4  // times dimmer than the reference; such a photo adds more noise than light
	stackFlats = 10 // of each night; more do not show in a small picture
)

// lightFrame is a photo to add, with the flats of its night.
type lightFrame struct {
	Path  string
	Flats []string
}

// stacked is the result so far. Picture is nil when only the count changed.
type stacked struct {
	Picture           *image.RGBA
	Used, Seen, Total int
}

// plane is a small photo in three colors, still with the values of the camera.
type plane struct {
	w, h int
	c    [3][]float32
	mono bool
	// Once moved: the noise of each color, compared with its stars.
	noise [3]float64
}

// stackLights adds the lights and calls show after each one.
func stackLights(ctx context.Context, lights []lightFrame, show func(stacked)) error {
	lights = spread(lights)
	ref, refStars := reference(ctx, lights)
	if err := ctx.Err(); err != nil {
		return err
	}
	if len(refStars) < minMatches {
		return errors.New("there are not enough stars to align the photos")
	}
	flats := &masterFlats{made: make(map[string]*flatOnce)}
	sum := newPile(ref)
	type result struct{ p *plane }
	work, done := make(chan lightFrame), make(chan result, 2)
	var workers sync.WaitGroup
	for range min(max(runtime.NumCPU()/2, 2), 6) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for l := range work {
				var r result
				if p, err := readSmall(l.Path); err == nil && ctx.Err() == nil && p.w == ref.w && p.h == ref.h {
					stars := findStars(p.c[1], p.w, p.h)
					if m, gain, ok := align(refStars, stars, p.w); ok && gain < cloudy {
						flats.correct(p, l.Flats)
						r.p = p.moved(m, p.laterals(stars), float32(gain))
					}
				}
				done <- r
			}
		}()
	}
	go func() {
		defer func() { close(work); workers.Wait(); close(done) }()
		for _, l := range lights {
			select {
			case work <- l:
			case <-ctx.Done():
				return
			}
		}
	}()
	s := stacked{Total: len(lights)}
	var batch []*plane
	next := stackBatch
	for r := range done {
		s.Seen++
		if ctx.Err() != nil {
			continue // let the workers end
		}
		if r.p != nil {
			batch = append(batch, r.p)
		}
		last := s.Seen == s.Total
		if len(batch) < stackBatch && !last {
			s.Picture = nil
			show(s)
			continue
		}
		s.Used += len(batch)
		sum.add(batch)
		batch = batch[:0]
		// Each picture shown has clearly less noise than the one before.
		if s.Used > 0 && (s.Used >= next || last) {
			next = s.Used * 2
			s.Picture = sum.develop()
		} else {
			s.Picture = nil
		}
		show(s)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.Used == 0 {
		return errors.New("the photos could not be aligned")
	}
	return nil
}

// spread orders the photos so that the first ones already come from all the
// nights, and two that are taken one after the other are never in a batch.
func spread(lights []lightFrame) []lightFrame {
	n := len(lights)
	width := bits.Len(uint(max(n-1, 0)))
	out := make([]lightFrame, 0, n)
	for i := 0; i < 1<<width; i++ {
		if at := int(bits.Reverse64(uint64(i)) >> (64 - width)); at < n {
			out = append(out, lights[at])
		}
	}
	return out
}

// reference is the one with most stars of the first few.
func reference(ctx context.Context, lights []lightFrame) (best *plane, stars []star) {
	type candidate struct {
		p     *plane
		stars []star
		all   float64
	}
	found := make([]candidate, min(len(lights), 5))
	var wg sync.WaitGroup
	for i := range found {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if p, err := readSmall(lights[i].Path); err == nil && ctx.Err() == nil {
				_, noise := middle(p.c[1])
				c := candidate{p: p, stars: findStars(p.c[1], p.w, p.h)}
				for _, s := range c.stars {
					c.all += min(s.flux/max(noise, 1), 1000)
				}
				found[i] = c
			}
		}()
	}
	wg.Wait()
	most := -1.0
	for _, c := range found {
		if c.p != nil && c.all > most {
			best, stars, most = c.p, c.stars, c.all
		}
	}
	return best, stars
}

// oneRead: a portable drive gives a third of its speed when several photos are
// read at once (255 instead of 675 MB/s). The rest of the work is in parallel.
var oneRead sync.Mutex

// readSmall reads a photo of 16 bits, averaging its pixels in cells.
func readSmall(path string) (*plane, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	header, start, err := readHeaderOf(f)
	if err != nil {
		return nil, err
	}
	number := func(key string) int {
		n, _ := strconv.ParseFloat(header[key], 64)
		return int(n)
	}
	w, h := number("NAXIS1"), number("NAXIS2")
	if number("BITPIX") != 16 || number("NAXIS") != 2 || w < 64 || h < 64 || float64(w)*float64(h) > maxPicturePixels {
		return nil, errors.New("not a photo of 16 bits and one plane")
	}
	colors := bayerColors(header["BAYERPAT"])
	step := (max(w, h) + stackSide - 1) / stackSide
	if colors != nil {
		step = max(step+step%2, 2)
	}
	data := make([]byte, w*h*2)
	oneRead.Lock()
	_, err = f.ReadAt(data, start)
	oneRead.Unlock()
	if err != nil {
		return nil, errors.New("the photo is incomplete")
	}
	p := &plane{w: w / step, h: h / step, mono: colors == nil}
	size := p.w * p.h
	for c := range p.c {
		if p.mono && c > 0 {
			p.c[c] = p.c[0]
			continue
		}
		p.c[c] = make([]float32, size)
	}
	zero, shiftX, shiftY := number("BZERO"), number("XBAYROFF")&1, number("YBAYROFF")&1
	// A cell has its sum and its two highest values. This loop is most of the
	// work, so it has no branches.
	type cells struct{ sum, first, second []int32 }
	var row [3]cells
	var count [3]int32
	for c := range row {
		row[c] = cells{make([]int32, p.w), make([]int32, p.w), make([]int32, p.w)}
	}
	for y := 0; y < p.h; y++ {
		for c := range row {
			clear(row[c].sum)
			clear(row[c].first)
			clear(row[c].second)
			count[c] = 0
		}
		for r := 0; r < step; r++ {
			line := data[(y*step+r)*w*2:][:w*2]
			for odd := range 2 {
				c := 0
				if colors != nil {
					c = colors[((r+shiftY)&1)*2+(odd+shiftX)&1]
				}
				count[c] += int32((step - odd + 1) / 2)
				sum, first, second := row[c].sum, row[c].first[:p.w], row[c].second[:p.w]
				for x := range sum {
					s, high, next := sum[x], first[x], second[x]
					cell := line[x*step*2:][:step*2]
					for k := odd * 2; k+1 < len(cell); k += 4 {
						v := int32(int16(uint16(cell[k])<<8|uint16(cell[k+1]))) + int32(zero)
						s += v
						next = max(next, min(v, high))
						high = max(high, v)
					}
					sum[x], first[x], second[x] = s, high, next
				}
			}
		}
		for c, v := range p.planes() {
			if count[c] == 0 {
				continue
			}
			for x, s := range row[c].sum {
				high, next := row[c].first[x], row[c].second[x]
				if count[c] > 1 && high > 2*next { // a hot pixel: stars are wider
					s -= high - next
				}
				v[y*p.w+x] = float32(s) / float32(count[c])
			}
		}
	}
	return p, nil
}

// planes returns the different planes: one if the camera has no colors.
func (p *plane) planes() [][]float32 {
	if p.mono {
		return p.c[:1]
	}
	return p.c[:]
}

// moved returns the photo as seen from the reference, with the sky at zero and
// its stars as bright: exposures may differ.
func (p *plane) moved(m motion, colors [3]lateral, gain float32) *plane {
	out := &plane{w: p.w, h: p.h, mono: p.mono}
	nan := float32(math.NaN())
	for c, from := range p.planes() {
		sky, noise := middle(from)
		out.noise[c] = max(noise, 0.01) * float64(gain)
		l := colors[c]
		to := make([]float32, len(from))
		for y := 0; y < p.h; y++ {
			for x := 0; x < p.w; x++ {
				fx, fy := m.apply(float64(x), float64(y))
				fx, fy = fx+l.dx+l.scale*(fx-float64(p.w)/2), fy+l.dy+l.scale*(fy-float64(p.h)/2)
				ix, iy := int(math.Floor(fx)), int(math.Floor(fy))
				if ix < 0 || iy < 0 || ix >= p.w-1 || iy >= p.h-1 {
					to[y*p.w+x] = nan
					continue
				}
				dx, dy, i := float32(fx-float64(ix)), float32(fy-float64(iy)), iy*p.w+ix
				to[y*p.w+x] = (from[i]*(1-dx)+from[i+1]*dx)*(1-dy) + (from[i+p.w]*(1-dx)+from[i+p.w+1]*dx)*dy - float32(sky)
				to[y*p.w+x] *= gain
			}
		}
		out.c[c] = to
	}
	if p.mono {
		out.c[1], out.c[2] = out.c[0], out.c[0]
	}
	return out
}

// lateral is how a color is moved from the green one: a shift, by the air, and a
// scale around the center, by the lenses.
type lateral struct{ dx, dy, scale float64 }

// laterals measures it with the stars. It changes along the night, so each photo
// has its own.
func (p *plane) laterals(stars []star) (all [3]lateral) {
	if p.mono {
		return all
	}
	green, greenNoise := middle(p.c[1])
	for _, c := range []int{0, 2} {
		sky, noise := middle(p.c[c])
		type point struct{ x, y, dx, dy float64 }
		var points []point
		for _, s := range stars[:min(len(stars), 40)] {
			x, y := int(s.x+0.5), int(s.y+0.5)
			mine, mx, my := centroid(p.c[c], p.w, x, y, sky+4*noise)
			his, hx, hy := centroid(p.c[1], p.w, x, y, green+4*greenNoise)
			if mine > 0 && his > 0 {
				points = append(points, point{s.x - float64(p.w)/2, s.y - float64(p.h)/2, mx - hx, my - hy})
			}
		}
		if len(points) < minMatches {
			continue
		}
		var l lateral
		for range 5 {
			var dx, dy, scale []float64
			for _, q := range points {
				dx, dy = append(dx, q.dx-l.scale*q.x), append(dy, q.dy-l.scale*q.y)
			}
			l.dx, l.dy = median(dx), median(dy)
			for _, q := range points {
				if r := q.x*q.x + q.y*q.y; r > float64(p.w*p.w)/64 { // the center says nothing
					scale = append(scale, ((q.dx-l.dx)*q.x+(q.dy-l.dy)*q.y)/r)
				}
			}
			if len(scale) >= minMatches {
				l.scale = min(max(median(scale), -0.01), 0.01)
			}
		}
		all[c] = l
	}
	return all
}

func median(v []float64) float64 {
	slices.Sort(v)
	return v[len(v)/2]
}

// centroid returns the light above a level around a point, and where its center is.
func centroid(v []float32, w, x, y int, level float64) (light, dx, dy float64) {
	for j := -4; j <= 4; j++ {
		for i := -4; i <= 4; i++ {
			q := max(float64(v[(y+j)*w+x+i])-level, 0)
			light, dx, dy = light+q, dx+q*float64(i), dy+q*float64(j)
		}
	}
	if light > 0 {
		dx, dy = dx/light, dy/light
	}
	return light, dx, dy
}

// masterFlats keeps the average flat of each night, made when first needed.
type masterFlats struct {
	mu   sync.Mutex
	made map[string]*flatOnce
}

type flatOnce struct {
	once sync.Once
	flat *plane
}

// correct removes the shadows of the lens and the dust. Without flats, or with
// some of another size, the photo stays as it is.
func (f *masterFlats) correct(p *plane, paths []string) {
	if len(paths) == 0 {
		return
	}
	f.mu.Lock()
	o := f.made[paths[0]]
	if o == nil {
		o = new(flatOnce)
		f.made[paths[0]] = o
	}
	f.mu.Unlock()
	o.once.Do(func() { o.flat = averageFlat(paths) })
	flat := o.flat
	if flat == nil || flat.w != p.w || flat.h != p.h || flat.mono != p.mono {
		return
	}
	for c, v := range p.planes() {
		dark := darkLevel(v, flat.c[c], p.w, p.h)
		for i := range v {
			v[i] = (v[i]-dark)/max(flat.c[c][i], 0.05) + dark
		}
	}
}

// averageFlat is 1 at its median.
func averageFlat(paths []string) *plane {
	paths = paths[:min(len(paths), stackFlats)]
	read := make([]*plane, len(paths))
	var wg sync.WaitGroup
	for i, path := range paths {
		wg.Add(1)
		go func() {
			defer wg.Done()
			p, err := readSmall(path)
			if err != nil {
				return
			}
			for _, v := range p.planes() {
				if !normalize(v) {
					return
				}
			}
			read[i] = p
		}()
	}
	wg.Wait()
	var sum *plane
	for _, p := range read {
		switch {
		case p == nil || sum != nil && (p.w != sum.w || p.h != sum.h || p.mono != sum.mono):
		case sum == nil:
			sum = p
		default:
			for c, v := range p.planes() {
				for i := range v {
					sum.c[c][i] += v[i]
				}
			}
		}
	}
	if sum != nil {
		for _, v := range sum.planes() {
			normalize(v)
		}
	}
	return sum
}

func normalize(v []float32) bool {
	m, _ := middle(v)
	if m <= 0 {
		return false
	}
	for i := range v {
		v[i] /= float32(m)
	}
	return true
}

// darkLevel is the value that the camera gives without light. The sky follows
// the flat above that level, so a line through both gives it.
func darkLevel(light, flat []float32, w, h int) float32 {
	const size = 32
	var xs, ys []float64
	for y := 0; y+size <= h; y += size {
		for x := 0; x+size <= w; x += size {
			xs = append(xs, tile(flat, w, x, y, size, 0.5))
			ys = append(ys, tile(light, w, x, y, size, 0.4))
		}
	}
	// The slope that half of the pairs of tiles are above and half below: the
	// object and the lights of a city do not change it much.
	var slopes []float64
	for i := range xs {
		for j := i + 1; j < len(xs); j += 7 {
			if d := xs[j] - xs[i]; math.Abs(d) > 0.05 {
				slopes = append(slopes, (ys[j]-ys[i])/d)
			}
		}
	}
	sky, _ := middle(light)
	if len(slopes) < 50 {
		return 0
	}
	sort.Float64s(slopes)
	slope := min(max(slopes[len(slopes)/2], 0), sky)
	return float32(sky - slope)
}

// tile returns a value of a square, in order: 0.5 is the median.
func tile(p []float32, w, x, y, size int, order float64) float64 {
	each := max(size/8, 1) // some 64 points are enough
	in := make([]float64, 0, 128)
	for dy := 0; dy < size; dy += each {
		for dx := 0; dx < size; dx += each {
			if v := float64(p[(y+dy)*w+x+dx]); !math.IsNaN(v) {
				in = append(in, v)
			}
		}
	}
	if len(in) < 20 {
		return math.NaN()
	}
	slices.Sort(in)
	return in[int(float64(len(in)-1)*order)]
}

// pile is the sum of the batches.
type pile struct {
	w, h   int
	mono   bool
	sum    [3][]float64
	weight [3][]float64
	count  []float64 // photos in each point
}

func newPile(p *plane) *pile {
	s := &pile{w: p.w, h: p.h, mono: p.mono, count: make([]float64, p.w*p.h)}
	for c := range p.planes() {
		s.sum[c], s.weight[c] = make([]float64, p.w*p.h), make([]float64, p.w*p.h)
	}
	return s
}

const rejectAt = 3 // times the usual difference

// add puts a batch in. In each point it leaves out what is far from the median:
// satellites, planes and hot pixels. The rest counts by how clear it is, which
// is the signal squared over the noise squared, as in Zackay and Ofek (2017)
// when the noise comes from the sky.
func (s *pile) add(batch []*plane) {
	if len(batch) == 0 {
		return
	}
	parts := runtime.NumCPU()
	var wg sync.WaitGroup
	for part := range parts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			values, sorted, off := make([]float32, len(batch)), make([]float32, 0, len(batch)), make([]float32, 0, len(batch))
			from, to := part*len(s.count)/parts, (part+1)*len(s.count)/parts
			for c := range batch[0].planes() {
				weights, usual := make([]float64, len(batch)), make([]float32, len(batch))
				for k, p := range batch {
					weights[k], usual[k] = 1/(p.noise[c]*p.noise[c]), float32(p.noise[c])
				}
				for i := from; i < to; i++ {
					sorted = sorted[:0]
					for k, p := range batch {
						v := p.c[c][i]
						values[k] = v
						if v == v {
							sorted = insert(sorted, v)
						}
					}
					n := len(sorted)
					if n == 0 {
						continue
					}
					center := (sorted[(n-1)/2] + sorted[n/2]) / 2
					off = off[:0]
					for _, v := range sorted {
						off = insert(off, max(v-center, center-v))
					}
					spread := 1.4826 * off[n/2]
					total, weight := 0.0, 0.0
					for k, v := range values {
						// With two there is no telling which one is wrong.
						if v == v && (n < 3 || max(v-center, center-v) <= rejectAt*max(spread, usual[k])) {
							total += float64(v) * weights[k]
							weight += weights[k]
						}
					}
					s.sum[c][i] += total
					s.weight[c][i] += weight
					if c == 0 {
						s.count[i] += float64(n)
					}
				}
			}
		}()
	}
	wg.Wait()
}

// insert keeps a short list in order, faster than sorting it.
func insert(sorted []float32, v float32) []float32 {
	sorted = append(sorted, v)
	i := len(sorted) - 1
	for i > 0 && sorted[i-1] > v {
		sorted[i] = sorted[i-1]
		i--
	}
	sorted[i] = v
	return sorted
}
