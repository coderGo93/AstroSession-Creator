package main

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// When to take bias and darks again. A camera that is cooled gives the same
// ones for months, so they are kept next to Objects, in folders that begin
// with Bias or Dark, and used with every object. Here they are only
// read; parcels.go files the new ones.

// oldCalibration is when it reminds to take them again. There is no official
// time: some people do it every three months, and others when something changes.
const oldCalibration = 182 * 24 * time.Hour

// Reminder is about the bias or the darks of a camera.
type Reminder struct {
	Text       string
	Missing    bool // there are none for what was photographed
	Title, Now string
	Key        string // the same until something changes
}

// calibrationSet is photos that can be used together.
type calibrationSet struct {
	camera, kind string
	gain, offset string
	// Only of darks: a bias is so short that it does not get warm.
	temp     string
	exposure float64
}

func (c calibrationSet) String() string {
	parts := []string{"gain " + c.gain}
	if c.offset != "" {
		parts = append(parts, "offset "+c.offset)
	}
	if c.kind == "darks" {
		parts = append(parts, c.temp+" °C", formatSeconds(c.exposure))
	}
	return strings.Join(parts, ", ")
}

// calibrationPlaces adds the cameras that have bias or darks, but no objects yet.
func (l library) calibrationPlaces(places []place) []place {
	if l.Plain {
		return places
	}
	all := append([]place{}, places...)
	for _, dir := range foldersLike(l.Root, filepath.Join("*", "*")) {
		p := place{filepath.Base(filepath.Dir(dir)), filepath.Base(dir), filepath.Join(dir, objectsFolder)}
		if p.Program != programSeestar && !isFolder(p.Dir) {
			all = append(all, p)
		}
	}
	return all
}

// readCalibration returns when each set was last taken.
func readCalibration(places []place, loc *time.Location) map[calibrationSet]time.Time {
	sets := make(map[calibrationSet]time.Time)
	for _, p := range places {
		if p.Camera == "" {
			continue // the Seestar, or a folder that is not a library
		}
		beside := filepath.Dir(p.Dir)
		names, _ := visibleFolders(beside)
		for _, name := range names {
			if calibrationFolder(name) == "" {
				continue
			}
			// What cannot be read only means no reminder.
			_ = walkPhotos(filepath.Join(beside, name), func(path string, _ os.FileInfo, header map[string]string, err error) {
				if err != nil || !isFITS(path) {
					return
				}
				how := settingsFrom(header)
				c := calibrationSet{camera: folderKey(p.Camera), gain: how.Gain, offset: how.Offset}
				switch kind := strings.ToLower(header["IMAGETYP"]); {
				case strings.Contains(kind, "flat"):
					return
				case strings.Contains(kind, "bias"):
					c.kind = "bias"
				case strings.Contains(kind, "dark"):
					c.kind, c.temp, c.exposure = "darks", how.Temp, how.Exposure
				default:
					return
				}
				if taken := takenAt(header, path, loc); taken.After(sets[c]) {
					sets[c] = taken
				}
			})
		}
	}
	return sets
}

// reminders compares them with the last night of each camera. Who has no bias
// does not use them, and is not told to; with bias of one camera, the others
// need theirs. Some cameras need darks and others do not.
func reminders(all []collected, sets map[calibrationSet]time.Time, now time.Time) (out []Reminder) {
	type cam struct {
		name string
		last time.Time
		how  []settings
	}
	cameras := make(map[string]*cam)
	var order []string
	for _, o := range all {
		for _, p := range o.Places {
			_, name := filepath.Split(p.Place)
			if p.Place == programSeestar {
				continue
			}
			key := folderKey(name)
			c := cameras[key]
			if c == nil {
				c = &cam{name: name}
				cameras[key] = c
				order = append(order, key)
			}
			for _, s := range p.Shots {
				if s.Flat || s.How.Gain == "" || s.How.Temp == "" {
					continue // without cooling, those of another night are of no use
				}
				if s.Night.After(c.last) {
					c.last, c.how = s.Night, nil
				}
				if s.Night.Equal(c.last) {
					c.how = append(c.how, s.How)
				}
			}
		}
	}
	for _, key := range order {
		c := cameras[key]
		for _, kind := range []string{"bias", "darks"} {
			uses := false
			for set := range sets {
				uses = uses || set.kind == kind && (kind == "bias" || set.camera == key)
			}
			if !uses {
				continue
			}
			told := make(map[calibrationSet]bool)
			for _, how := range c.how {
				want := calibrationSet{camera: key, kind: kind, gain: how.Gain, offset: how.Offset}
				if kind == "darks" {
					want.temp, want.exposure = how.Temp, how.Exposure
				}
				if told[want] {
					continue
				}
				told[want] = true
				taken, ok := sets[want]
				switch age := now.Sub(taken); {
				case !ok:
					out = append(out, Reminder{fmt.Sprintf("%s: you have no %s like your last lights (%s).", c.name, kind, want), true, c.name + " " + kind, "Missing", fmt.Sprintf("%s %s %s", c.name, kind, want)})
				case age > oldCalibration:
					months := int(math.Round(age.Hours() / 24 / 30.44))
					out = append(out, Reminder{fmt.Sprintf("%s: your %s are from %s, %d months ago. It may be time for new ones (%s).", c.name, kind, taken.Format("2 Jan 2006"), months, want), false, c.name + " " + kind, plural(months, "month") + " old", fmt.Sprintf("%s %s %s %s", c.name, kind, want, taken.Format(time.DateOnly))})
				}
			}
		}
	}
	return out
}
