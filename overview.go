package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"time"
)

// What the user already has, and what the photos say was captured.

var nightName = regexp.MustCompile(`^Night_(\d{2})$`)

// nightFromFolder reads folders such as 2026, Mar and Night_12.
func nightFromFolder(year, month, night string) (time.Time, bool) {
	m := nightName.FindStringSubmatch(night)
	y, err := strconv.Atoi(year)
	if m == nil || err != nil {
		return time.Time{}, false
	}
	day, _ := strconv.Atoi(m[1])
	for n, name := range monthNames {
		if name == month {
			return time.Date(y, time.Month(n), day-1, 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

// showOverview prints one line per place. It reads folder names only.
func showOverview(places []place) {
	for _, p := range places {
		objects, nights, last, err := summarize(p.Dir)
		if err != nil {
			showWarning("Could not read all of %s: %v", p.Dir, err)
			continue
		}
		text := fmt.Sprintf("%-26s %s, %s", p.String(), plural(objects, "object"), plural(nights, "night"))
		if nights > 0 {
			text += "   last: " + nightLabel(last)
		}
		showNote("%s", text)
	}
}

// summarize counts the objects of a folder and its different nights.
func summarize(dir string) (objects, nights int, last time.Time, err error) {
	names, err := visibleFolders(dir)
	if err != nil {
		return 0, 0, last, err
	}
	seen := make(map[time.Time]bool)
	for _, name := range names {
		if name == "Rejected" {
			continue
		}
		inside, err := visibleFolders(filepath.Join(dir, name))
		if err != nil {
			return 0, 0, last, err
		}
		isObject := false
		for _, year := range inside {
			isObject = isObject || year == "PixInsight"
			if !yearFolder.MatchString(year) {
				continue
			}
			isObject = true
			monthDirs, err := visibleFolders(filepath.Join(dir, name, year))
			if err != nil {
				return 0, 0, last, err
			}
			for _, month := range monthDirs {
				nightDirs, err := visibleFolders(filepath.Join(dir, name, year, month))
				if err != nil {
					return 0, 0, last, err
				}
				for _, n := range nightDirs {
					night, ok := nightFromFolder(year, month, n)
					if !ok {
						continue
					}
					seen[night] = true
					if night.After(last) {
						last = night
					}
				}
			}
		}
		if isObject {
			objects++
		}
	}
	return objects, len(seen), last, nil
}

// showObject prints the nights that the user already has of an object.
func showObject(folders []objectFolder) {
	for _, f := range folders {
		nights, err := countNights(f.Dir)
		if err != nil {
			showWarning("Could not read all of %s: %v", f.Dir, err)
			continue
		}
		lights := 0
		var lines []string
		for i := len(nights) - 1; i >= 0; i-- { // the most recent first
			lights += nights[i].Lights
			lines = append(lines, fmt.Sprintf("  %-20s Lights %4d   Flats %4d", nights[i].Folder, nights[i].Lights, nights[i].Flats))
		}
		showNote("You have %s and %s in %s", plural(len(nights), "night"), plural(lights, "light"), f)
		showSome(lines)
	}
}

// foundNight is a night with lights among the captures.
type foundNight struct {
	Night   time.Time
	Objects []group
}

// nightsWithLights lists the nights that can be transferred, the most recent
// first, and counts the lights dated in the future.
func nightsWithLights(captures []capture, now time.Time) (nights []foundNight, future int) {
	byNight := make(map[time.Time][]capture)
	for _, c := range captures {
		switch {
		case c.Kind != kindLight || c.Conflict || c.Night.IsZero():
		case c.Night.After(now):
			future++
		default:
			byNight[c.Night] = append(byNight[c.Night], c)
		}
	}
	for night, lights := range byNight {
		nights = append(nights, foundNight{night, groupBy(lights, func(c capture) string { return c.Object })})
	}
	sort.Slice(nights, func(i, j int) bool { return nights[i].Night.After(nights[j].Night) })
	return nights, future
}

// objectsOf returns the objects that the photos of a night name, with the most
// photographed one first.
func objectsOf(nights []foundNight, night time.Time) []group {
	var named []group
	for _, n := range nights {
		if !n.Night.Equal(night) {
			continue
		}
		for _, g := range n.Objects {
			if g.Name != "" {
				named = append(named, g)
			}
		}
	}
	sort.SliceStable(named, func(i, j int) bool { return named[i].Count > named[j].Count })
	return named
}
