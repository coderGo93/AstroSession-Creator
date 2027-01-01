package main

import (
	"bufio"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// What the logs of a night say: how well it guided, and when it focused or
// turned around. A log that is not understood is the same as no log.

// guideStep is one correction of PHD2, in arc seconds.
type guideStep struct {
	When    time.Time
	RA, Dec float64
}

type nightEvent struct {
	When time.Time
	What string
}

// readLogs reads the logs of ASIAIR and PHD2 in a folder.
func readLogs(dir string, loc *time.Location) (steps []guideStep, events []nightEvent) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		guide, autorun := strings.HasPrefix(name, "PHD2_GuideLog"), strings.HasPrefix(name, "Autorun_Log")
		if !guide && !autorun || strings.HasSuffix(name, "_CHN.txt") { // the same in Chinese
			continue
		}
		f, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		lines := bufio.NewScanner(f)
		if guide {
			steps = append(steps, guideSteps(lines, loc)...)
		} else {
			events = append(events, autorunEvents(lines, loc)...)
		}
		f.Close()
	}
	slices.SortStableFunc(steps, func(a, b guideStep) int { return a.When.Compare(b.When) })
	slices.SortStableFunc(events, func(a, b nightEvent) int { return a.When.Compare(b.When) })
	return steps, events
}

var pixelScale = regexp.MustCompile(`Pixel scale = ([0-9.]+)`)

// guideSteps leaves out what happens while it settles after a dither.
func guideSteps(lines *bufio.Scanner, loc *time.Location) (steps []guideStep) {
	var start time.Time
	scale, settling := 0.0, false
	for lines.Scan() {
		line := lines.Text()
		switch {
		case strings.HasPrefix(line, "Guiding Begins at "):
			start, _ = time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(line[len("Guiding Begins at "):]), loc)
			scale, settling = 0, false
		case strings.HasPrefix(line, "Guiding Ends"):
			start = time.Time{}
		case strings.Contains(line, "Settling started"):
			settling = true
		case strings.Contains(line, "Settling complete"), strings.Contains(line, "Settling failed"):
			settling = false
		}
		if m := pixelScale.FindStringSubmatch(line); m != nil {
			scale, _ = strconv.ParseFloat(m[1], 64)
		}
		if start.IsZero() || settling || scale == 0 || line == "" || line[0] < '0' || line[0] > '9' {
			continue
		}
		v := strings.Split(line, ",")
		if len(v) < 7 || v[2] != `"Mount"` {
			continue
		}
		after, err1 := strconv.ParseFloat(v[1], 64)
		ra, err2 := strconv.ParseFloat(v[5], 64)
		dec, err3 := strconv.ParseFloat(v[6], 64)
		if err1 == nil && err2 == nil && err3 == nil {
			steps = append(steps, guideStep{start.Add(time.Duration(after * float64(time.Second))), ra * scale, dec * scale})
		}
	}
	return steps
}

func autorunEvents(lines *bufio.Scanner, loc *time.Location) (events []nightEvent) {
	for lines.Scan() {
		line := lines.Text()
		what := ""
		switch {
		case strings.Contains(line, "Meridian Flip succeeded"):
			what = "Meridian flip"
		case strings.Contains(line, "Auto focus succeeded"):
			what = "Focus"
		case strings.Contains(line, "[AutoFocus|End]"):
			what = "Focus failed"
		default:
			continue
		}
		if len(line) < 19 {
			continue
		}
		if when, err := time.ParseInLocation("2006/01/02 15:04:05", line[:19], loc); err == nil {
			events = append(events, nightEvent{when, what})
		}
	}
	return events
}

// guideError is the total error between two moments, as PHD2 shows it (RMS),
// or 0 with too little data.
func guideError(steps []guideStep, from, to time.Time) float64 {
	first, _ := slices.BinarySearchFunc(steps, from, func(s guideStep, t time.Time) int { return s.When.Compare(t) })
	var n, ra, dec, raa, decc float64
	for _, s := range steps[first:] {
		if s.When.After(to) {
			break
		}
		n, ra, dec, raa, decc = n+1, ra+s.RA, dec+s.Dec, raa+s.RA*s.RA, decc+s.Dec*s.Dec
	}
	if n < 5 {
		return 0
	}
	return math.Sqrt(max(raa/n-ra*ra/n/n+decc/n-dec*dec/n/n, 0))
}
