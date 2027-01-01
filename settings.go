package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// settings is how a photo was taken, as its header says. Empty or 0 is unknown.
type settings struct {
	Program, Camera string
	Mount           string // TELESCOP: ASIAIR writes the mount there, N.I.N.A. the telescope
	Guide           string
	Focal           float64 // mm
	Exposure        float64 // seconds
	Gain, Temp      string
	Offset          string
	Angle           float64 // see angle.go
}

func settingsFrom(header map[string]string) settings {
	s := settings{
		Program:  programFromHeader(header),
		Camera:   header["INSTRUME"],
		Mount:    header["TELESCOP"],
		Guide:    header["GUIDECAM"],
		Exposure: exposureTime(header),
		Gain:     wholeNumber(header["GAIN"]),
		Offset:   wholeNumber(header["OFFSET"]),
		Temp:     wholeNumber(header["SET-TEMP"]),
		Angle:    angleFrom(header),
	}
	if mm, err := strconv.ParseFloat(header["FOCALLEN"], 64); err == nil && mm > 0 {
		s.Focal = mm
	}
	return s
}

// wholeNumber makes "100" and "100." the same.
func wholeNumber(text string) string {
	n, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return ""
	}
	return strconv.Itoa(int(math.Round(n)))
}

// equipment says with what the photos were taken, the most used first.
func equipment(all []settings) string {
	var parts []string
	for _, of := range []func(settings) string{
		func(s settings) string { return programName(s.Program) },
		func(s settings) string { return cameraFolder(s.Camera) },
		func(s settings) string { return s.Mount },
	} {
		if names := mostUsed(all, of); len(names) > 0 {
			parts = append(parts, strings.Join(names, " and "))
		}
	}
	// It is measured in each photo, so it changes a little between them.
	low, high := 0.0, 0.0
	for _, s := range all {
		if s.Focal > 0 {
			if low == 0 || s.Focal < low {
				low = s.Focal
			}
			high = max(high, s.Focal)
		}
	}
	switch {
	case high == 0:
	case high-low <= high/50:
		parts = append(parts, fmt.Sprintf("%.0f mm", (low+high)/2))
	case len(focals(all)) > 1:
		parts = append(parts, strings.Join(focals(all), " and "))
	default:
		parts = append(parts, fmt.Sprintf("%.0f to %.0f mm", low, high))
	}
	return strings.Join(parts, ", ")
}

// focals returns the focal lengths that are clearly different, as with and
// without a reducer: photos at different scales cannot share their flats.
func focals(all []settings) (different []string) {
	var mm []float64
	for _, s := range all {
		if s.Focal > 0 {
			mm = append(mm, s.Focal)
		}
	}
	sort.Float64s(mm)
	for first, i := 0, 1; i <= len(mm); i++ {
		if i == len(mm) || mm[i] > mm[i-1]*1.1 {
			different = append(different, fmt.Sprintf("%.0f mm", mm[(first+i-1)/2]))
			first = i
		}
	}
	return different
}

// subs says how the photos of a filter were taken: "95 × 300s, gain 100, -5 °C".
func subs(all []settings) string {
	counts := make(map[string]int)
	for _, s := range all {
		counts[formatSeconds(s.Exposure)]++
	}
	var parts []string
	for _, exposure := range mostUsed(all, func(s settings) string { return formatSeconds(s.Exposure) }) {
		parts = append(parts, fmt.Sprintf("%d × %s", counts[exposure], exposure))
	}
	if gains := mostUsed(all, func(s settings) string { return s.Gain }); len(gains) > 0 {
		parts = append(parts, "gain "+strings.Join(gains, " and "))
	}
	if temps := mostUsed(all, func(s settings) string { return s.Temp }); len(temps) > 0 {
		parts = append(parts, strings.Join(temps, " and ")+" °C")
	}
	return strings.Join(parts, ", ")
}

func formatSeconds(seconds float64) string {
	if seconds <= 0 {
		return "unknown exposure"
	}
	return strconv.FormatFloat(math.Round(seconds*10)/10, 'f', -1, 64) + "s"
}

// mostUsed returns the different values that are not empty.
func mostUsed(all []settings, of func(settings) string) []string {
	counts := make(map[string]int)
	var values []string
	for _, s := range all {
		v := of(s)
		if v == "" {
			continue
		}
		if counts[v] == 0 {
			values = append(values, v)
		}
		counts[v]++
	}
	sort.SliceStable(values, func(i, j int) bool { return counts[values[i]] > counts[values[j]] })
	return values
}

func programName(program string) string {
	switch program {
	case programASIAIR:
		return "ASIAIR"
	case programNINA:
		return "N.I.N.A."
	}
	return program
}
