package main

import (
	"encoding/binary"
	"errors"
	"image"
	"math"
	"os"
	"strconv"
	"strings"
)

// A quick look at a FITS photo, in color and stretched like the automatic
// stretch of PixInsight. It is for judging a photo, not for processing it.

const stretchTarget = 0.18 // brightness given to the sky

// fitsPicture makes a small picture of a photo. For thumbnails it reads only
// some of its rows, because each photo has tens of MB.
func fitsPicture(path string, side int) (*image.RGBA, error) {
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
	w, h, bits := number("NAXIS1"), number("NAXIS2"), number("BITPIX")
	if axes := number("NAXIS"); w < 2 || h < 2 || side < 1 || float64(w)*float64(h) > maxPicturePixels || axes != 2 && !(axes == 3 && number("NAXIS3") == 1) {
		return nil, errors.New("not a photo of one plane")
	}
	value, size, white := fitsSamples(bits)
	if value == nil {
		return nil, errors.New("unknown FITS format")
	}
	scale := 1.0
	zero, _ := strconv.ParseFloat(header["BZERO"], 64)
	if s, err := strconv.ParseFloat(header["BSCALE"], 64); err == nil && s != 0 {
		scale = s
	}

	// Each pixel of the result is a cell of step × step pixels of the photo.
	colors := bayerColors(header["BAYERPAT"])
	shiftX, shiftY := number("XBAYROFF")&1, number("YBAYROFF")&1
	step := (max(w, h) + side - 1) / side
	if colors != nil {
		step = max(step+step%2, 2) // whole groups of four
	}
	nw, nh := w/step, h/step
	if nw == 0 || nh == 0 {
		return nil, errors.New("the photo is too narrow")
	}
	rows := min(step, 4)
	line := make([]byte, rows*w*size)
	var channels [3][]float64
	for c := range channels {
		channels[c] = make([]float64, nw*nh)
	}
	sum, count := make([][3]float64, nw), make([][3]float64, nw)
	for y := 0; y < nh; y++ {
		if _, err := f.ReadAt(line, start+int64(y*step)*int64(w*size)); err != nil {
			return nil, errors.New("the photo is incomplete")
		}
		clear(sum)
		clear(count)
		for r := 0; r < rows; r++ {
			for x := 0; x < nw*step; x++ {
				v := value(line[(r*w+x)*size:])*scale + zero
				if math.IsNaN(v) {
					continue
				}
				c := 0
				if colors != nil {
					c = colors[((r+shiftY)&1)*2+(x+shiftX)&1]
				}
				sum[x/step][c] += v
				count[x/step][c]++
			}
		}
		for x := range sum {
			for c := range channels {
				from := c
				if colors == nil {
					from = 0
				}
				channels[c][y*nw+x] = sum[x][from] / max(count[x][from], 1)
			}
		}
	}

	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for c, values := range channels {
		curve := stretch(values, white)
		for i, v := range values {
			out.Pix[i*4+c] = uint8(curve(v)*255 + 0.5)
			out.Pix[i*4+3] = 255
		}
	}
	return out, nil
}

// fitsSamples returns how to read a value, its bytes, and the value of white,
// or 0 if it is the brightest one.
func fitsSamples(bits int) (value func([]byte) float64, size int, white float64) {
	switch bits {
	case 8:
		return func(b []byte) float64 { return float64(b[0]) }, 1, 255
	case 16:
		return func(b []byte) float64 { return float64(int16(binary.BigEndian.Uint16(b))) }, 2, 65535
	case -32:
		return func(b []byte) float64 { return float64(math.Float32frombits(binary.BigEndian.Uint32(b))) }, 4, 0
	}
	return nil, 0, 0
}

// bayerColors returns the channel of each of the four first pixels, or nil for
// a mono photo.
func bayerColors(pattern string) []int {
	pattern = strings.ToUpper(strings.TrimSpace(pattern))
	if len(pattern) != 4 || strings.Trim(pattern, "RGB") != "" {
		return nil
	}
	colors := make([]int, 4)
	for i, c := range pattern {
		colors[i] = strings.IndexRune("RGB", c)
	}
	return colors
}

// stretch returns the curve that leaves the sky at stretchTarget.
func stretch(values []float64, white float64) func(float64) float64 {
	plane := make([]float32, len(values))
	brightest := 0.0
	for i, v := range values {
		plane[i] = float32(v)
		brightest = max(brightest, v)
	}
	if white == 0 {
		white = brightest
	}
	sky, noise := middle(plane)
	return brightnessCurve(max(sky-2.8*noise, 0), sky, white, stretchTarget)
}

// brightnessCurve goes from 0 at black to 1 at white, and gives the sky the
// brightness of target. It is the midtones curve of PixInsight.
func brightnessCurve(black, sky, white, target float64) func(float64) float64 {
	if white <= black || sky <= black { // a flat color
		return func(v float64) float64 { return min(max(v/max(white, 1), 0), 1) }
	}
	tone := func(m, x float64) float64 { return (m - 1) * x / ((2*m-1)*x - m) }
	middle := tone(target, (sky-black)/(white-black))
	return func(v float64) float64 {
		x := (v - black) / (white - black)
		if x <= 0 {
			return 0
		}
		return min(tone(middle, min(x, 1)), 1)
	}
}
