package main

import (
	"bufio"
	"encoding/json"
	"fmt"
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

// readLogs reads the logs of ASIAIR, N.I.N.A. and PHD2 in a folder.
func readLogs(dir string, loc *time.Location) (steps []guideStep, events []nightEvent) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		name := e.Name()
		if e, ok := focusReport(filepath.Join(dir, name), loc); ok {
			events = append(events, e)
			continue
		}
		f, kind := openLog(filepath.Join(dir, name))
		if f == nil {
			continue
		}
		lines := bufio.NewScanner(f)
		if kind == logPHD2 {
			steps = append(steps, guideSteps(lines, loc)...)
		} else if kind == logNINA {
			events = append(events, ninaEvents(lines, loc)...)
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

var (
	ninaLog   = regexp.MustCompile(`^20\d{6}-\d{6}-\d+\.\d+.*\.log$`)                        // Logger.cs
	focusName = regexp.MustCompile(`^(20\d{2}-\d{2}-\d{2})--(\d{2}-\d{2}-\d{2})--.+\.json$`) // AutoFocusVM.cs
)

// focusTime is when N.I.N.A. finished focusing, from the name of its report.
func focusTime(name string, loc *time.Location) (time.Time, bool) {
	m := focusName.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("2006-01-02 15-04-05", m[1]+" "+m[2], loc)
	return t, err == nil
}

// focusReport reads one of the reports that N.I.N.A. writes each time that it
// focuses. HFR is the size of the stars, in pixels: the smaller, the better.
func focusReport(path string, loc *time.Location) (e nightEvent, ok bool) {
	when, ok := focusTime(filepath.Base(path), loc)
	if !ok {
		return e, false
	}
	var report struct {
		Filter               string
		CalculatedFocusPoint struct{ Value float64 }
	}
	e = nightEvent{when, "Focus"}
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &report) == nil {
		if hfr := report.CalculatedFocusPoint.Value; hfr > 0 {
			e.What += fmt.Sprintf(", HFR %.2f", hfr)
		}
		if report.Filter != "" {
			e.What += ", " + commonFilter(report.Filter)
		}
	}
	return e, true
}

// ninaEvents finds the turns and the failed focus. The good ones have a report.
func ninaEvents(lines *bufio.Scanner, loc *time.Location) (events []nightEvent) {
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line := lines.Text()
		what := ""
		switch {
		case strings.Contains(line, "Meridian Flip - Initializing Meridian Flip"):
			what = "Meridian flip"
		case strings.Contains(line, "AutoFocus did not complete successfully"):
			what = "Focus failed"
		default:
			continue
		}
		if len(line) < 19 {
			continue
		}
		if when, err := time.ParseInLocation("2006-01-02T15:04:05", line[:19], loc); err == nil {
			events = append(events, nightEvent{when, what})
		}
	}
	return events
}

// documents lists the Documents folders of Windows, where PHD2 writes.
func documents() (dirs []string) {
	for _, name := range []string{"USERPROFILE", "OneDrive"} {
		if home := os.Getenv(name); home != "" {
			dirs = append(dirs, filepath.Join(home, "Documents"))
		}
	}
	return dirs
}

// logsOfOthers finds what N.I.N.A. and PHD2 wrote that night in their own folders.
// They still use it, so the originals stay.
func logsOfOthers(s session) (jobs []copyJob) {
	if len(s.Captures) == 0 || s.Captures[0].Program == programASIAIR {
		return nil // its logs come with its photos
	}
	add := func(path string, belongs func(name string, info os.FileInfo) bool) {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && belongs(filepath.Base(path), info) {
			jobs = append(jobs, copyJob{Src: path, DestDir: filepath.Join(s.CapturePath, "Logs"), Size: info.Size(), Keep: true, Stay: true})
		}
	}
	if data := ninaData(); data != "" && s.Captures[0].Program == programNINA {
		reports, _ := filepath.Glob(filepath.Join(data, "AutoFocus", "*.json"))
		for _, path := range reports {
			add(path, func(name string, _ os.FileInfo) bool {
				when, ok := focusTime(name, s.Night.Location())
				return ok && nightOf(when).Equal(s.Night)
			})
		}
	}
	for _, dir := range documents() {
		logs, _ := filepath.Glob(filepath.Join(dir, "PHD2", "PHD2_GuideLog_*.txt"))
		for _, path := range logs {
			add(path, func(name string, info os.FileInfo) bool { return logCoversNight(name, info.ModTime(), s.Night) })
		}
	}
	return jobs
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
