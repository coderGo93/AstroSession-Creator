package main

import (
	"math"
)

// How good each light is, from its stars. It is only advice: nothing is moved
// or left out because of it.

// quality is what is measured in a photo.
type quality struct {
	Stars int     // that can be seen
	Size  float64 // of the stars, in pixels of the small photo
	Long  float64 // how much longer than wide they are; 1 is round
	Sky   float64 // brightness
}

func measure(path string) (quality, error) {
	p, err := readSmall(path)
	if err != nil {
		return quality{}, err
	}
	v := p.c[1]
	sky, _ := middle(v)
	all := allStars(v, p.w, p.h)
	q := quality{Stars: len(all), Sky: sky}
	var sizes, longs []float64
	for _, s := range all[min(len(all)/20, 10):min(len(all), 80)] { // the first ones are burnt
		x, y := int(math.Round(s.x)), int(math.Round(s.y))
		if x < 9 || y < 9 || x >= p.w-9 || y >= p.h-9 {
			continue
		}
		if wide, long, ok := shape(v, p.w, x, y); ok {
			sizes, longs = append(sizes, wide), append(longs, long)
		}
	}
	if len(sizes) > 0 {
		q.Size, q.Long = median(sizes), median(longs)
	}
	return q, nil
}

// shape measures a star.
func shape(p []float32, w, x, y int) (wide, long float64, ok bool) {
	const r = 4
	sky := (p[(y-9)*w+x] + p[(y+9)*w+x] + p[y*w+x-9] + p[y*w+x+9]) / 4
	floor := (p[y*w+x] - sky) / 10 // less than this is sky
	var flux, sx, sy, xx, yy, xy float64
	for dy := -r; dy <= r; dy++ {
		for dx := -r; dx <= r; dx++ {
			v := float64(p[(y+dy)*w+x+dx] - sky - floor)
			if v <= 0 || dx*dx+dy*dy > r*r {
				continue
			}
			fx, fy := float64(dx), float64(dy)
			flux, sx, sy = flux+v, sx+v*fx, sy+v*fy
			xx, yy, xy = xx+v*fx*fx, yy+v*fy*fy, xy+v*fx*fy
		}
	}
	if flux <= 0 {
		return 0, 0, false
	}
	sx, sy = sx/flux, sy/flux
	xx, yy, xy = xx/flux-sx*sx, yy/flux-sy*sy, xy/flux-sx*sy
	half, turn := (xx+yy)/2, math.Hypot((xx-yy)/2, xy)
	if half-turn <= 0.01 {
		return 0, 0, false
	}
	return math.Sqrt(half), math.Sqrt((half + turn) / (half - turn)), true
}
