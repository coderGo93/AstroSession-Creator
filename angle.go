package main

import (
	"fmt"
	"math"
	"strconv"
)

// The angle of the camera in the sky. After the meridian flip it is the
// opposite one, which covers the same area, so an angle and its opposite are
// the same here. 0 is unknown; the angle 0 is written 180.

const turnedFrom = 6 // degrees from which the corners are lost

func angleFrom(header map[string]string) float64 {
	if degrees, err := strconv.ParseFloat(header["ROTATOR"], 64); err == nil {
		return halfTurn(degrees)
	}
	x, errX := strconv.ParseFloat(header["CD1_1"], 64)
	y, errY := strconv.ParseFloat(header["CD2_1"], 64)
	if errX != nil || errY != nil || x == 0 && y == 0 {
		return 0
	}
	return halfTurn(math.Atan2(y, x) * 180 / math.Pi)
}

func halfTurn(degrees float64) float64 {
	degrees = math.Mod(degrees, 180)
	if degrees <= 0 {
		degrees += 180
	}
	return degrees
}

// middleAngle is the angle of most photos, 0 if none says it.
func middleAngle(all []settings) float64 {
	x, y := 0.0, 0.0
	for _, s := range all {
		if s.Angle > 0 {
			sin, cos := math.Sincos(s.Angle * math.Pi / 90) // 180 degrees make a whole turn
			x, y = x+cos, y+sin
		}
	}
	if x == 0 && y == 0 {
		return 0
	}
	return halfTurn(math.Atan2(y, x) * 90 / math.Pi)
}

// turned is how many degrees apart two angles are.
func turned(a, b float64) float64 {
	d := math.Abs(a - b)
	return min(d, 180-d)
}

// spokenAngle has the two angles that the capture program may show.
func spokenAngle(a float64) string {
	n := int(math.Round(a)) % 180
	return fmt.Sprintf("%d° or %d°", n, n+180)
}
