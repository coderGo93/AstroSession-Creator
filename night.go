package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// A night runs from noon to noon. In the code it is the day it starts; its
// folder carries the day it ends, so 11 to 12 March is Night_12.

// folderDate returns the date that names the folder of a night.
func folderDate(night time.Time) time.Time { return night.AddDate(0, 0, 1) }

// nightOf returns midnight of the day on which the night containing t started.
func nightOf(t time.Time) time.Time {
	if t.Hour() < 12 {
		t = t.AddDate(0, 0, -1)
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

// English and Spanish month abbreviations.
var monthPrefixes = map[string]time.Month{
	"jan": 1, "ene": 1, "feb": 2, "mar": 3, "apr": 4, "abr": 4, "may": 5,
	"jun": 6, "jul": 7, "aug": 8, "ago": 8, "sep": 9, "set": 9, "oct": 10,
	"nov": 11, "dec": 12, "dic": 12,
}

// parseNight returns the night whose folder has the date the user typed. Empty
// means the night that ended today. Without a year, it is the most recent such
// date; tomorrow is valid for a session finished before midnight.
func parseNight(input string, now time.Time) (time.Time, error) {
	night, err := readNight(strings.TrimSpace(input), now)
	if err == nil && night.After(now) {
		return time.Time{}, fmt.Errorf("that date is in the future: %q", input)
	}
	return night, err
}

func readNight(input string, now time.Time) (time.Time, error) {
	if input == "" {
		return time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, now.Location()), nil
	}
	if t, err := time.ParseInLocation("2006-01-02", input, now.Location()); err == nil {
		return t.AddDate(0, 0, -1), nil
	}

	parts := strings.Fields(input)
	if len(parts) != 2 && len(parts) != 3 {
		return time.Time{}, fmt.Errorf("date not understood: %q", input)
	}
	day, err := strconv.Atoi(parts[0])
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid day: %q", parts[0])
	}
	name := strings.ToLower(parts[1])
	if len(name) < 3 || monthPrefixes[name[:3]] == 0 {
		return time.Time{}, fmt.Errorf("invalid month: %q", parts[1])
	}
	month := monthPrefixes[name[:3]]

	year := now.Year()
	if len(parts) == 3 {
		if year, err = strconv.Atoi(parts[2]); err != nil || len(parts[2]) != 4 {
			return time.Time{}, fmt.Errorf("invalid year: %q", parts[2])
		}
	}
	date := time.Date(year, month, day, 0, 0, 0, 0, now.Location())
	if len(parts) == 2 && date.After(now.AddDate(0, 0, 1)) {
		date = time.Date(year-1, month, day, 0, 0, 0, 0, now.Location())
	}
	if date.Day() != day || date.Month() != month {
		return time.Time{}, fmt.Errorf("that date does not exist: %q", input)
	}
	return date.AddDate(0, 0, -1), nil
}

var stampPattern = regexp.MustCompile(`(20\d{2})-?(\d{2})-?(\d{2})[-_T ](\d{2})[-:_]?(\d{2})[-:_]?(\d{2})`)

// timeFromName reads the local date and time that capture programs put in
// file names, e.g. 20260311-213113 or 2026-03-11_203726.
func timeFromName(name string, loc *time.Location) (time.Time, bool) {
	m := stampPattern.FindStringSubmatch(name)
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.ParseInLocation("20060102150405", strings.Join(m[1:], ""), loc)
	return t, err == nil
}

// logOfNight is logCoversNight for a log that may not say its date in its name.
// Then its lines say it, because the date of a file changes when it is edited.
// others is true if it is also of another night, which still needs it.
func logOfNight(path string, modTime, night time.Time) (covers, others bool) {
	name := filepath.Base(path)
	if _, ok := timeFromName(name, night.Location()); !ok {
		if first, last := datesInside(path, night.Location()); !first.IsZero() {
			from, to := night.Add(12*time.Hour), night.AddDate(0, 0, 1).Add(12*time.Hour)
			return first.Before(to) && !last.Before(from), first.Before(from) || !last.Before(to)
		}
	}
	return logCoversNight(name, modTime, night), false
}

// logCoversNight reports whether a log belongs to the night. A log may start
// before noon and be written until dawn, so its last write also counts, unless
// it is so late that the file was clearly copied or edited afterwards.
func logCoversNight(name string, modTime, night time.Time) bool {
	start, ok := timeFromName(name, night.Location())
	if !ok {
		return nightOf(modTime.In(night.Location())).Equal(night)
	}
	end := modTime
	if end.Before(start) || end.Sub(start) > 24*time.Hour {
		end = start
	}
	from := night.Add(12 * time.Hour)
	to := night.AddDate(0, 0, 1).Add(12 * time.Hour)
	return start.Before(to) && !end.Before(from)
}
