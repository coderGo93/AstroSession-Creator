package main

import (
	"image"
	"math"
	"slices"
	"sort"
)

// From the sum of the photos to a picture: cut the edges, flatten the sky,
// balance the colors with the stars, and brighten.

const (
	skyBrightness = 0.10
	saturation    = 1.7
)

func (s *pile) develop() *image.RGBA {
	x0, y0, x1, y1 := s.covered()
	w, h := x1-x0, y1-y0
	var p [3][]float32
	rough := 0.0
	for c := range p {
		if s.mono && c > 0 {
			p[c] = p[0]
			continue
		}
		v := make([]float32, w*h)
		for y := range h {
			for x := range w {
				i := (y+y0)*s.w + x + x0
				v[y*w+x] = float32(s.sum[c][i] / max(s.weight[c][i], 1e-12))
			}
		}
		rough = max(rough, flattenSky(v, w, h))
		p[c] = v
	}
	gain := [3]float64{1, 1, 1}
	if !s.mono {
		stars := findStars(p[1], w, h)
		for _, c := range []int{0, 2} {
			gain[c] = whiteGain(p[c], p[1], stars, w)
		}
	}
	return brighten(p, gain, rough, w, h)
}

// covered is the part that most photos have.
func (s *pile) covered() (x0, y0, x1, y1 int) {
	x1, y1 = s.w, s.h
	enough := 0.7 * slices.Max(s.count)
	missing := func(x0, y0, x1, y1 int) float64 {
		n := 0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				if s.count[y*s.w+x] < enough {
					n++
				}
			}
		}
		return float64(n) / float64((x1-x0)*(y1-y0))
	}
	for x1-x0 > s.w/2 && y1-y0 > s.h/2 {
		sides := [4]float64{missing(x0, y0, x0+1, y1), missing(x1-1, y0, x1, y1), missing(x0, y0, x1, y0+1), missing(x0, y1-1, x1, y1)}
		worst := 0
		for i, m := range sides {
			if m > sides[worst] {
				worst = i
			}
		}
		if sides[worst] == 0 {
			break
		}
		switch worst {
		case 0:
			x0++
		case 1:
			x1--
		case 2:
			y0++
		case 3:
			y1--
		}
	}
	return
}

// flattenSky removes the glow of cities and the Moon, which changes slowly, and
// returns how uneven the sky still is. Tiles with the object are left out.
func flattenSky(v []float32, w, h int) float64 {
	type point struct {
		terms [6]float64
		v     float64
	}
	terms := func(x, y int) [6]float64 {
		a, b := float64(x)/float64(w)*2-1, float64(y)/float64(h)*2-1
		return [6]float64{1, a, b, a * a, a * b, b * b}
	}
	size := max(min(w, h)/26, 8)
	var all []point
	for y := 0; y+size <= h; y += size {
		for x := 0; x+size <= w; x += size {
			if t := tile(v, w, x, y, size, 0.4); !math.IsNaN(t) {
				all = append(all, point{terms(x+size/2, y+size/2), t})
			}
		}
	}
	if len(all) < 30 {
		return 0
	}
	var k [6]float64
	value := func(t [6]float64) (z float64) {
		for i := range t {
			z += k[i] * t[i]
		}
		return z
	}
	rough, used := 0.0, all
	for range 12 {
		k = solve(func(add func([6]float64, float64)) {
			for _, p := range used {
				add(p.terms, p.v)
			}
		})
		var off []float64
		for _, p := range used {
			off = append(off, math.Abs(p.v-value(p.terms)))
		}
		sort.Float64s(off)
		rough = 1.4826 * off[len(off)/2]
		var next []point
		for _, p := range all {
			if d := p.v - value(p.terms); d < 1.8*rough && d > -3*rough {
				next = append(next, p)
			}
		}
		if len(next) < len(all)/3 || len(next) == len(used) {
			break
		}
		used = next
	}
	for y := range h {
		for x := range w {
			v[y*w+x] -= float32(value(terms(x, y)))
		}
	}
	return rough
}

// solve is a fit by least squares.
func solve(each func(add func([6]float64, float64))) (k [6]float64) {
	var a [6][7]float64
	each(func(t [6]float64, v float64) {
		for i := range t {
			for j := range t {
				a[i][j] += t[i] * t[j]
			}
			a[i][6] += t[i] * v
		}
	})
	for i := range a {
		top := i
		for j := i + 1; j < 6; j++ {
			if math.Abs(a[j][i]) > math.Abs(a[top][i]) {
				top = j
			}
		}
		a[i], a[top] = a[top], a[i]
		if a[i][i] == 0 {
			return [6]float64{}
		}
		for j := range a {
			if j != i {
				f := a[j][i] / a[i][i]
				for l := i; l < 7; l++ {
					a[j][l] -= f * a[i][l]
				}
			}
		}
	}
	for i := range k {
		k[i] = a[i][6] / a[i][i]
	}
	return k
}

// whiteGain makes most stars white.
func whiteGain(v, green []float32, stars []star, w int) float64 {
	var ratio []float64
	for _, s := range stars {
		mine, _, _ := centroid(v, w, int(s.x+0.5), int(s.y+0.5), 0)
		his, _, _ := centroid(green, w, int(s.x+0.5), int(s.y+0.5), 0)
		if mine > 0 && his > 0 {
			ratio = append(ratio, his/mine)
		}
	}
	if len(ratio) < minMatches {
		return 1
	}
	slices.Sort(ratio)
	return min(max(ratio[len(ratio)/2], 0.3), 3)
}

// brighten shows the faint parts without burning the bright ones, and keeps the
// colors while doing so.
func brighten(p [3][]float32, gain [3]float64, rough float64, w, h int) *image.RGBA {
	light := make([]float32, w*h)
	for i := range light {
		light[i] = float32((float64(p[0][i])*gain[0] + float64(p[1][i])*gain[1] + float64(p[2][i])*gain[2]) / 3)
	}
	sky, noise := middle(light)
	sorted := make([]float32, 0, len(light)/7+1)
	for i := 0; i < len(light); i += 7 {
		sorted = append(sorted, light[i])
	}
	slices.Sort(sorted)
	white := float64(sorted[int(float64(len(sorted)-1)*0.9995)])
	black := sky - 2.8*max(noise, rough)
	curve := brightnessCurve(black, sky, white, skyBrightness)
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range light {
		l := float64(light[i])
		bright := curve(l)
		scale := 0.0
		if l > black {
			scale = bright / (l - black)
		}
		color := scale * saturation * (1 - bright*bright*bright) // burnt stars are white
		for c := range 3 {
			v := bright + (float64(p[c][i])*gain[c]-l)*color
			out.Pix[i*4+c] = uint8(min(max(v, 0), 1)*255 + 0.5)
		}
		out.Pix[i*4+3] = 255
	}
	return out
}
