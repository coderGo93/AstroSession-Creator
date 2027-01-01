package main

import (
	"math"
	"sort"
)

// Finding the same stars in two photos. The telescope moves a little between
// photos, and turns around when the object crosses the meridian.

type star struct{ x, y, flux float64 }

const (
	keptStars  = 60
	minMatches = 10
)

// findStars returns the brightest stars of a plane, the brightest first.
func findStars(p []float32, w, h int) []star {
	found := allStars(p, w, h)
	return found[:min(len(found), keptStars)]
}

func allStars(p []float32, w, h int) []star {
	_, noise := middle(p)
	const edge = 10
	var found []star
	for y := edge; y < h-edge; y++ {
		for x := edge; x < w-edge; x++ {
			v := p[y*w+x]
			sky := (p[(y-9)*w+x] + p[(y+9)*w+x] + p[y*w+x-9] + p[y*w+x+9]) / 4
			if float64(v-sky) <= 8*noise || !isStar(p, w, x, y, sky, float32(2.5*noise)) {
				continue
			}
			var sx, sy, flux float64
			for dy := -3; dy <= 3; dy++ {
				for dx := -3; dx <= 3; dx++ {
					q := max(float64(p[(y+dy)*w+x+dx]-sky), 0)
					sx, sy, flux = sx+q*float64(dx), sy+q*float64(dy), flux+q
				}
			}
			found = append(found, star{float64(x) + sx/flux, float64(y) + sy/flux, flux})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].flux > found[j].flux })
	return found
}

// isStar is true for the highest point of something wider than a hot pixel.
func isStar(p []float32, w, x, y int, sky, above float32) bool {
	v, wide := p[y*w+x], 0
	for dy := -2; dy <= 2; dy++ {
		for dx := -2; dx <= 2; dx++ {
			q := p[(y+dy)*w+x+dx]
			if q > v || q == v && (dy < 0 || dy == 0 && dx < 0) {
				return false
			}
			if dx*dx+dy*dy <= 2 && q-sky > above {
				wide++
			}
		}
	}
	return wide >= 5
}

// motion is a turn and a shift.
type motion struct{ cos, sin, dx, dy float64 }

func (m motion) apply(x, y float64) (float64, float64) {
	return m.cos*x - m.sin*y + m.dx, m.sin*x + m.cos*y + m.dy
}

// align returns where each point of the reference is in the other photo, and
// how much dimmer it is. It fails if not enough stars agree, as with clouds or
// another field.
func align(ref, other []star, size int) (m motion, gain float64, ok bool) {
	var best motion
	matches := 0
	a, b := ref[:min(len(ref), 18)], other[:min(len(other), 22)]
	enough := max(minMatches, min(len(ref), len(other))/2)
search:
	for i := range a {
		for j := i + 1; j < len(a); j++ {
			vx, vy := a[j].x-a[i].x, a[j].y-a[i].y
			length := math.Hypot(vx, vy)
			if length < float64(size)/10 {
				continue // too close to measure the turn
			}
			for k := range b {
				for l := range b {
					ux, uy := b[l].x-b[k].x, b[l].y-b[k].y
					if k == l || math.Abs(math.Hypot(ux, uy)-length) > 1 {
						continue
					}
					m := motion{cos: vx*ux + vy*uy, sin: vx*uy - vy*ux}
					m = m.through(a[i], b[k])
					if n := len(pairs(ref, other, m, 1.5)); n > matches {
						best, matches = m, n
						if matches >= enough {
							break search
						}
					}
				}
			}
		}
	}
	for range 3 { // the best fit for all the stars that agree
		p := pairs(ref, other, best, 1.2)
		if len(p) < minMatches {
			return motion{}, 0, false
		}
		var from, to star
		gains := make([]float64, 0, len(p))
		for _, q := range p {
			gains = append(gains, q[0].flux/q[1].flux)
			from.x, from.y = from.x+q[0].x/float64(len(p)), from.y+q[0].y/float64(len(p))
			to.x, to.y = to.x+q[1].x/float64(len(p)), to.y+q[1].y/float64(len(p))
		}
		m = motion{}
		for _, q := range p {
			vx, vy, ux, uy := q[0].x-from.x, q[0].y-from.y, q[1].x-to.x, q[1].y-to.y
			m.cos, m.sin = m.cos+vx*ux+vy*uy, m.sin+vx*uy-vy*ux
		}
		best, gain = m.through(from, to), median(gains)
	}
	return best, gain, true
}

// through makes the turn valid and adds the shift that takes one point to the other.
func (m motion) through(from, to star) motion {
	l := math.Hypot(m.cos, m.sin)
	m.cos, m.sin, m.dx, m.dy = m.cos/l, m.sin/l, 0, 0
	x, y := m.apply(from.x, from.y)
	m.dx, m.dy = to.x-x, to.y-y
	return m
}

func pairs(ref, other []star, m motion, near float64) (found [][2]star) {
	for _, r := range ref {
		x, y := m.apply(r.x, r.y)
		for _, o := range other {
			if (o.x-x)*(o.x-x)+(o.y-y)*(o.y-y) < near*near {
				found = append(found, [2]star{r, o})
				break
			}
		}
	}
	return found
}

// middle returns the median of a plane and its noise, from a sample. Places
// without data are NaN.
func middle(p []float32) (median, noise float64) {
	sample := make([]float64, 0, 20000)
	for i := 0; i < len(p); i += len(p)/20000 + 1 {
		if v := float64(p[i]); !math.IsNaN(v) {
			sample = append(sample, v)
		}
	}
	if len(sample) == 0 {
		return 0, 0
	}
	sort.Float64s(sample)
	median = sample[len(sample)/2]
	for i, v := range sample {
		sample[i] = math.Abs(v - median)
	}
	sort.Float64s(sample)
	return median, 1.4826 * sample[len(sample)/2]
}
