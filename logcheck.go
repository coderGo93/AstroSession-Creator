package main

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// What went wrong in a night, as its logs tell it. ASIAIR and N.I.N.A. say what
// they did, and PHD2, which both of them use, how it guided. It only reads.

const (
	logPHD2   = "PHD2"
	logASIAIR = "ASIAIR"
	logNINA   = "N.I.N.A."
)

// logKind says who wrote a log: by its name, or else by how it begins.
func logKind(name, head string) string {
	switch {
	case strings.HasSuffix(name, "_CHN.txt"): // the same in Chinese
		return ""
	case strings.HasPrefix(name, "PHD2_GuideLog"):
		return logPHD2
	case strings.HasPrefix(name, "Autorun_Log"):
		return logASIAIR
	case ninaLog.MatchString(name):
		return logNINA
	case strings.HasPrefix(head, "PHD2 version"):
		return logPHD2
	case strings.Contains(head, "DATE|LEVEL|SOURCE|MEMBER"):
		return logNINA
	case strings.Contains(head, "[Autorun|Begin]"):
		return logASIAIR
	}
	return ""
}

// openLog opens a log that can be understood.
func openLog(path string) (f *os.File, kind string) {
	f, err := os.Open(path)
	if err != nil {
		return nil, ""
	}
	head := make([]byte, 4096)
	n, _ := io.ReadFull(f, head)
	kind = logKind(filepath.Base(path), strings.TrimPrefix(string(head[:n]), "\ufeff"))
	if _, err := f.Seek(0, io.SeekStart); err != nil || kind == "" {
		f.Close()
		return nil, ""
	}
	return f, kind
}

// datesInside is when the first and the last line with a date were written.
func datesInside(path string, loc *time.Location) (first, last time.Time) {
	f, err := os.Open(path)
	if err != nil {
		return first, last
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		m := writtenAt.FindStringSubmatch(lines.Text())
		if m == nil {
			continue
		}
		t, err := time.ParseInLocation("2006-01-02 15:04:05", m[1]+"-"+m[2]+"-"+m[3]+" "+m[4], loc)
		if err != nil {
			continue
		}
		if first.IsZero() || t.Before(first) {
			first = t
		}
		if t.After(last) {
			last = t
		}
	}
	return first, last
}

var writtenAt = regexp.MustCompile(`\b(20\d{2})[-/](\d{2})[-/](\d{2})[ T](\d{2}:\d{2}:\d{2})`)

// logFacts are the counts of one night. Times are in seconds.
type logFacts struct {
	exposed, running                float64 // lights, and since each plan began
	dithers, unsettled              int
	unsettledTime                   float64
	solves, unsolved, unsolvedStars int
	unsolvedTime                    float64
	focused, unfocused              int
	frames, dropped                 int
	why                             map[string]int // PHD2 lost the star
	steps, square                   float64
	calibration                     string // what PHD2 did not like of it
	noDarks                         bool
	errors                          map[string]int // of N.I.N.A.
	phdDithers, phdUnsettled        int
	phdUnsettledTime                float64
	fromASIAIR, fromNINA, fromPHD2  bool
}

func (f logFacts) any() bool { return f.fromASIAIR || f.fromNINA || f.fromPHD2 }

// guiding is how far the star was from its place, in arc seconds.
func (f logFacts) guiding() float64 {
	if f.steps < 50 {
		return 0
	}
	return math.Sqrt(f.square / f.steps)
}

func share(part, all int) float64 { return float64(part) / float64(max(all, 1)) }

// readFacts reads the logs of a night. The same log may be with several objects.
func readFacts(dirs []string, night time.Time) logFacts {
	f := logFacts{why: make(map[string]int), errors: make(map[string]int)}
	type file struct {
		name string
		size int64
	}
	seen := make(map[file]bool)
	from, to := night.Add(12*time.Hour), night.AddDate(0, 0, 1).Add(12*time.Hour)
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	for _, dir := range dirs {
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			info, err := e.Info()
			if err != nil || !info.Mode().IsRegular() || strings.HasPrefix(e.Name(), ".") || seen[file{e.Name(), info.Size()}] {
				continue
			}
			seen[file{e.Name(), info.Size()}] = true
			if when, ok := focusTime(e.Name(), night.Location()); ok {
				if in(when) {
					f.focused++
				}
				continue
			}
			log, kind := openLog(filepath.Join(dir, e.Name()))
			if log == nil {
				continue
			}
			lines := bufio.NewScanner(log)
			lines.Buffer(nil, 1<<20)
			switch kind {
			case logPHD2:
				f.readPHD2(lines, in, night.Location())
			case logASIAIR:
				f.readASIAIR(lines, in, night.Location())
			case logNINA:
				f.readNINA(lines, in, night.Location())
			}
			log.Close()
		}
	}
	if f.dithers == 0 { // N.I.N.A. does not say how they ended, but PHD2 does
		f.dithers, f.unsettled, f.unsettledTime = f.phdDithers, f.phdUnsettled, f.phdUnsettledTime
	}
	return f
}

func (f *logFacts) readPHD2(lines *bufio.Scanner, in func(time.Time) bool, loc *time.Location) {
	scale, last, began := 0.0, 0.0, 0.0
	on, settling, inside := false, false, false
	for lines.Scan() {
		line := strings.TrimSpace(lines.Text())
		switch {
		case strings.HasPrefix(line, "Guiding Begins at "):
			start, err := time.ParseInLocation("2006-01-02 15:04:05", line[len("Guiding Begins at "):], loc)
			on, settling, last, scale = err == nil && in(start), false, 0, 0
			f.fromPHD2 = f.fromPHD2 || on
		case strings.HasPrefix(line, "Guiding Ends"):
			on = false
		case !on:
		case line == "Equipment Profile =": // the PHD2 inside an ASIAIR, where it cannot be changed
			inside = true
		case strings.HasPrefix(line, "Camera ="):
			f.noDarks = !inside && strings.Contains(line, "no dark, no defect map")
		case strings.Contains(line, "Settling started"):
			settling, began = true, last
			f.phdDithers++
		case strings.Contains(line, "Settling complete"):
			settling = false
		case strings.Contains(line, "Settling failed"):
			settling = false
			f.phdUnsettled++
			f.phdUnsettledTime += max(last-began, 0)
		case line != "" && line[0] >= '0' && line[0] <= '9':
			v := strings.Split(line, ",")
			if len(v) < 7 {
				continue
			}
			last, _ = strconv.ParseFloat(v[1], 64)
			f.frames++
			if v[2] == `"DROP"` {
				f.dropped++
				f.why[strings.Trim(v[len(v)-1], `"`)]++
				continue
			}
			ra, err1 := strconv.ParseFloat(v[5], 64)
			dec, err2 := strconv.ParseFloat(v[6], 64)
			if v[2] == `"Mount"` && !settling && scale > 0 && err1 == nil && err2 == nil {
				f.steps++
				f.square += (ra*ra + dec*dec) * scale * scale
			}
		default:
			if m := pixelScale.FindStringSubmatch(line); m != nil {
				scale, _ = strconv.ParseFloat(m[1], 64)
			}
			if _, issue, ok := strings.Cut(line, "Last Cal Issue = "); ok {
				f.calibration, _, _ = strings.Cut(issue, ",") // the one in use at the end
			}
		}
	}
}

var (
	lightTaken = regexp.MustCompile(`Exposure ([0-9.]+)(m?s) image`)
	starsSeen  = regexp.MustCompile(`Star number = (\d+)`)
)

func (f *logFacts) readASIAIR(lines *bufio.Scanner, in func(time.Time) bool, loc *time.Location) {
	var plan, dither, solve time.Time
	lights, exposed := false, 0.0
	for lines.Scan() {
		line := lines.Text()
		if len(line) < 20 {
			continue
		}
		when, err := time.ParseInLocation("2006/01/02 15:04:05", line[:19], loc)
		if err != nil || !in(when) {
			continue
		}
		f.fromASIAIR = true
		switch {
		case strings.Contains(line, "[Autorun|Begin]"):
			plan, lights, exposed = when, false, 0
		case strings.Contains(line, "light frames"):
			lights = true
		case strings.Contains(line, "flat frames"):
			lights = false
		case strings.Contains(line, "[Autorun|End]"):
			if exposed > 0 && !plan.IsZero() {
				f.running += when.Sub(plan).Seconds()
				f.exposed += exposed
			}
			plan, exposed = time.Time{}, 0
		case strings.Contains(line, "Dither Settle"):
			dither = when
			f.dithers++
		case strings.Contains(line, "Settle Done"):
			dither = time.Time{}
		case strings.Contains(line, "Settle Timeout"), strings.Contains(line, "Settle failed"):
			if !dither.IsZero() {
				f.unsettled++
				f.unsettledTime += when.Sub(dither).Seconds()
			}
			dither = time.Time{}
		case strings.Contains(line, "Plate Solve failed"):
			f.solves++
			f.unsolved++
			if !solve.IsZero() {
				f.unsolvedTime += when.Sub(solve).Seconds()
			}
			if m := starsSeen.FindStringSubmatch(line); m != nil {
				n, _ := strconv.Atoi(m[1])
				f.unsolvedStars = max(f.unsolvedStars, n)
			}
		case strings.Contains(line, "Solve succeeded"):
			f.solves++
		case strings.HasSuffix(strings.TrimSpace(line), "Plate Solve"):
			solve = when
		case strings.Contains(line, "Auto focus succeeded") && strings.Contains(line, "[AutoFocus|End]"):
			f.focused++
		case strings.Contains(line, "[AutoFocus|End]"):
			f.unfocused++
		case lights:
			if m := lightTaken.FindStringSubmatch(line); m != nil && m[2] == "s" {
				seconds, _ := strconv.ParseFloat(m[1], 64)
				exposed += seconds
			}
		}
	}
}

func (f *logFacts) readNINA(lines *bufio.Scanner, in func(time.Time) bool, loc *time.Location) {
	for lines.Scan() {
		v := strings.SplitN(lines.Text(), "|", 6)
		if len(v) < 6 || len(v[0]) < 19 {
			continue // the rest of an error
		}
		when, err := time.ParseInLocation("2006-01-02T15:04:05", v[0][:19], loc)
		if err != nil || !in(when) {
			continue
		}
		f.fromNINA = true
		text := strings.TrimSpace(v[5])
		switch {
		case strings.HasPrefix(text, "Platesolve successful"):
			f.solves++
		case strings.HasPrefix(text, "Platesolve failed"):
			f.solves++
			f.unsolved++
		case strings.Contains(text, "AutoFocus did not complete successfully"):
			f.unfocused++
		case v[1] == "ERROR" || strings.Contains(text, "disconnected!"):
			f.errors[plainError(text)]++
		}
	}
}

// plainError leaves only what is the same each time that it happens.
func plainError(text string) string {
	text, _, _ = strings.Cut(text, " at ")
	text = someNumber.ReplaceAllString(text, "#")
	if r := []rune(text); len(r) > 120 {
		text = strings.TrimSpace(string(r[:120])) + "…"
	}
	return text
}

var someNumber = regexp.MustCompile(`\d+([.,:]\d+)*`)

// LogNight is a night in the checkup.
type LogNight struct {
	When, Objects, Guide string
	Used                 string // how much of the time was light
}

// loggedNight is a night with one equipment and what its logs say.
type loggedNight struct {
	night   time.Time
	objects []string
	facts   logFacts
}

const nightsToRead = 5

// loggedNights reads the last nights that have logs, the newest first.
func (d *desk) loggedNights(root string) (nights []loggedNight) {
	type key struct{ night, equipment string }
	type found struct {
		loggedNight
		dirs []string
	}
	all := make(map[key]*found)
	d.nightsMu.Lock()
	for _, job := range d.nightJobs {
		if len(job.lights) == 0 || !isFolder(filepath.Join(job.dir, "Logs")) {
			continue
		}
		rel, err := filepath.Rel(root, job.dir)
		if err != nil {
			continue
		}
		equipment, inside, ok := strings.Cut(filepath.ToSlash(rel), "/"+objectsFolder+"/")
		if !ok {
			equipment, inside = "", filepath.ToSlash(rel)
		}
		night := job.lights[0].Night
		k := key{night.Format(time.DateOnly), equipment}
		if all[k] == nil {
			all[k] = &found{loggedNight: loggedNight{night: night}}
		}
		object, _, _ := strings.Cut(inside, "/")
		all[k].objects = append(all[k].objects, object)
		all[k].dirs = append(all[k].dirs, filepath.Join(job.dir, "Logs"))
	}
	d.nightsMu.Unlock()
	keys := make([]key, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].night != keys[j].night {
			return keys[i].night > keys[j].night
		}
		return keys[i].equipment < keys[j].equipment
	})
	for _, k := range keys {
		if len(nights) == nightsToRead {
			break
		}
		n := all[k]
		sort.Strings(n.objects)
		sort.Strings(n.dirs)
		if n.facts = readFacts(n.dirs, n.night); n.facts.any() {
			nights = append(nights, n.loggedNight)
		}
	}
	return nights
}

// logRule finds one thing in a night, and says it for all those that have it.
type logRule struct {
	key, title string
	found      func(logFacts) bool
	now        func(all logFacts, nights int) string
	why        func(all logFacts) string
}

func lost(seconds float64) string {
	if seconds < 60 {
		return ""
	}
	return ", " + formatHours(seconds) + " lost"
}

// The limits without a source are ours: what stands out and is worth a look.
var logRules = []logRule{
	{"settle", "Settling after a dither",
		func(f logFacts) bool { return f.unsettled >= 5 && share(f.unsettled, f.dithers) >= .2 },
		func(f logFacts, _ int) string {
			return fmt.Sprintf("Failed %d of %d%s", f.unsettled, f.dithers, lost(f.unsettledTime))
		},
		func(logFacts) string {
			return "The star did not calm down in time, so each photo waited until the limit. Look first at the PHD2 calibration, then at wind, cables and balance. If the guiding is good, the limit may be too strict."
		}},
	// PHD2 itself judges its calibration, in scope.cpp.
	{"calibration", "PHD2 calibration",
		func(f logFacts) bool { return calibrationIssues[f.calibration] != "" },
		func(_ logFacts, nights int) string { return "Doubtful in " + plural(nights, "night") },
		func(f logFacts) string {
			return "PHD2 says: " + calibrationIssues[f.calibration] + " Clear it and calibrate again, near the meridian and the celestial equator."
		}},
	{"solve", "Plate solving",
		func(f logFacts) bool { return f.unsolved >= 3 && share(f.unsolved, f.solves) >= .5 },
		func(f logFacts, _ int) string {
			return fmt.Sprintf("Failed %d of %d%s", f.unsolved, f.solves, lost(f.unsolvedTime))
		},
		func(f logFacts) string {
			if f.unsolvedStars >= 30 {
				return fmt.Sprintf("It failed even with %d stars in the photo, so it may not be clouds. Look at the focal length in the settings: it changes with the reducer.", f.unsolvedStars)
			}
			return "Look at the focus, the exposure and the focal length in the settings."
		}},
	{"star", "Guide star",
		func(f logFacts) bool { return f.dropped >= 50 && share(f.dropped, f.frames) >= .03 },
		func(f logFacts, _ int) string {
			return fmt.Sprintf("Lost in %.0f%% of its photos", 100*share(f.dropped, f.frames))
		},
		func(f logFacts) string {
			reason, most := "", 0
			for why, n := range f.why {
				if n > most || n == most && why < reason {
					reason, most = why, n
				}
			}
			if strings.Contains(reason, "mass changed") {
				return "PHD2 says: " + reason + ". Thin clouds do it. With a clear sky, raise the star mass tolerance."
			}
			return "PHD2 says: " + reason + ". Usually clouds, dew, or the focus of the guide camera."
		}},
	{"focus", "Focus",
		func(f logFacts) bool { return f.unfocused > 0 },
		func(f logFacts, _ int) string {
			return fmt.Sprintf("Failed %d of %d", f.unfocused, f.unfocused+f.focused)
		},
		func(logFacts) string {
			return "The focuser went back to where it was. Look at the step size and the exposure, and if there were clouds."
		}},
	{"darks", "PHD2 darks",
		func(f logFacts) bool { return f.noDarks },
		func(_ logFacts, nights int) string { return "Not in use" },
		func(logFacts) string {
			return "PHD2 guided without darks nor a bad pixel map, and may take a hot pixel for a star. They are in its Darks menu."
		}},
	{"errors", "Errors of N.I.N.A.",
		func(f logFacts) bool { return len(f.errors) > 0 },
		func(f logFacts, nights int) string {
			sum := 0
			for _, n := range f.errors {
				sum += n
			}
			return fmt.Sprintf("%d in %s", sum, plural(nights, "night"))
		},
		func(f logFacts) string {
			all := make([]string, 0, len(f.errors))
			for text := range f.errors {
				all = append(all, text)
			}
			sort.Slice(all, func(i, j int) bool {
				if f.errors[all[i]] != f.errors[all[j]] {
					return f.errors[all[i]] > f.errors[all[j]]
				}
				return all[i] < all[j]
			})
			for i := range all {
				all[i] = fmt.Sprintf("%d × %s", f.errors[all[i]], all[i])
			}
			text := strings.Join(all[:min(len(all), 3)], "; ")
			if len(all) > 3 {
				text += fmt.Sprintf("; and %d more kinds in the log", len(all)-3)
			}
			return text
		}},
}

var calibrationIssues = map[string]string{
	"Steps":     "it was done with very few steps, so it is not accurate.",
	"Angle":     "its two axes are not at a right angle, usually because of polar alignment or backlash.",
	"Rates":     "the speeds of its two axes do not match, usually because of backlash in declination.",
	"Different": "it is very different from the one before.",
}

// add joins the nights that have the same problem.
func (f logFacts) add(o logFacts) logFacts {
	f.dithers, f.unsettled, f.unsettledTime = f.dithers+o.dithers, f.unsettled+o.unsettled, f.unsettledTime+o.unsettledTime
	f.solves, f.unsolved, f.unsolvedTime = f.solves+o.solves, f.unsolved+o.unsolved, f.unsolvedTime+o.unsolvedTime
	f.unsolvedStars = max(f.unsolvedStars, o.unsolvedStars)
	f.focused, f.unfocused = f.focused+o.focused, f.unfocused+o.unfocused
	f.frames, f.dropped = f.frames+o.frames, f.dropped+o.dropped
	if f.calibration == "" {
		f.calibration = o.calibration
	}
	join := func(a, b map[string]int) map[string]int {
		sum := make(map[string]int)
		for _, m := range []map[string]int{a, b} {
			for k, n := range m {
				sum[k] += n
			}
		}
		return sum
	}
	f.why, f.errors = join(f.why, o.why), join(f.errors, o.errors)
	return f
}

// reviewLogs says what to look at, and how each of the last nights went.
func reviewLogs(c *Checkup, nights []loggedNight) {
	for _, n := range nights {
		one := LogNight{When: nightLabel(n.night), Objects: strings.Join(n.objects, ", ")}
		if g := n.facts.guiding(); g > 0 {
			one.Guide = fmt.Sprintf("%.1f″", g)
		}
		if n.facts.running > 0 {
			one.Used = formatHours(n.facts.exposed) + " of " + formatHours(n.facts.running)
		}
		c.Logs = append(c.Logs, one)
	}
	for _, rule := range logRules {
		var all logFacts
		var days []string
		newest := ""
		for _, n := range nights {
			if !rule.found(n.facts) {
				continue
			}
			all = all.add(n.facts)
			if day := n.night.AddDate(0, 0, 1).Format("2 Jan"); !slices.Contains(days, day) {
				days = append(days, day)
			}
			if newest == "" {
				newest = n.night.Format(time.DateOnly)
			}
		}
		if len(days) > 0 {
			// With the date, so that it comes back if it happens again.
			c.Nights = append(c.Nights, Check{Key: "log " + rule.key + " " + newest, Title: rule.title, Now: rule.now(all, len(days)),
				Why: rule.why(all) + " Nights that ended on " + strings.Join(days, ", ") + "."})
		}
	}
}

// logNotes are the same, in a few words, for one night.
func logNotes(dir string, night time.Time) (notes []string) {
	facts := readFacts([]string{dir}, night)
	for _, rule := range logRules {
		if rule.found(facts) {
			notes = append(notes, rule.title+": "+strings.ToLower(rule.now(facts, 1)[:1])+rule.now(facts, 1)[1:])
		}
	}
	return notes
}
