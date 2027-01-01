package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// What is worth a look before the next night: the settings of N.I.N.A., its
// plugins, the bias and darks, and the care of the equipment. It only reads;
// what is written is when the user did something, and what not to show again.

const checksFile = "AstroSession checks.json"

// Check is one thing. Title, Now and Want are all that is seen at first.
type Check struct {
	Key, Title string
	Now, Want  string
	Where, Why string
	Copy       string   // what to paste in its place
	In         []string // the profiles, if it is not in all of them
	Open       string   // the page that solves it
}

// Care is something that only the user knows when it was done.
type Care struct {
	ID, Title, When string
	Last            string // date, or "" if it is not known
	Ago             string
	From            string // who knows the date, if it is not the user
	Open            string // the page to do it
}

// Checkup is all of it, the most important first.
type Checkup struct {
	Fix, Better, Plugins, Ignored []Check
	Nights                        []Check // from the logs
	Logs                          []LogNight
	Fine                          []string
	Installed                     []Plugin
	Care                          []Care
	Profiles                      []string
	NINA                          bool // it is in this computer
	Problem                       string
}

// Nothing of this has an official time, so it says when, and does not nag.
var cares = []Care{
	{ID: "collimation", Title: "Collimation", When: "After moving the telescope by car, or a bump."},
	{ID: "calibration", Title: "PHD2 calibration", When: "After turning the guide camera, or adding or removing the reducer."},
	{ID: "guidedarks", Title: "PHD2 darks", When: "After changing the guide camera, its binning or its gain."},
	{ID: "desiccant", Title: "Camera desiccant", When: "When it fogs or frosts inside. ZWO explains how to dry it."},
	{ID: copiedKey, Title: "Second copy of your photos", When: "After each session, on another drive.", Open: copiedKey},
	{ID: verifiedKey, Title: "Check of the second copy", When: "Twice a year. Both drives are read whole, so leave it working.", Open: copiedKey},
	{ID: settingsKey, Title: "Copy of the N.I.N.A. settings", When: "By itself, when they change: profiles, sequences and Target Scheduler. It is next to your photos, in " + settingsFolder + "."},
}

const settingsKey = "settings"

// doneChecks is what is written.
type doneChecks struct {
	Done    map[string]string `json:",omitempty"` // date of each care
	Ignored []string          `json:",omitempty"`
}

// known is what the collection says and the checkup needs.
type known struct {
	root      string
	reminders []Reminder
	sets      map[calibrationSet]time.Time
	filters   []string // as the photos name them
	last      lastNight
	lastVideo time.Time
	cameras   []string
}

func readChecks(root string) (doneChecks, error) {
	done := doneChecks{Done: make(map[string]string)}
	data, err := os.ReadFile(filepath.Join(root, checksFile))
	if os.IsNotExist(err) {
		return done, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &done)
	}
	if err != nil {
		return done, fmt.Errorf("%s could not be read, so it was not changed: %w", checksFile, err)
	}
	if done.Done == nil {
		done.Done = make(map[string]string)
	}
	return done, nil
}

// Checkup compares everything again. The collection has to be read before.
func (d *desk) Checkup() (Checkup, error) {
	lib := d.shelf.Load()
	d.nightsMu.Lock()
	k, settingsProblem := d.known, d.settingsProblem
	d.nightsMu.Unlock()
	if lib == nil || k.root != lib.Root {
		return Checkup{}, errors.New("your collection was not read yet")
	}
	c := Checkup{Problem: settingsProblem}
	done, err := readChecks(lib.Root)
	if err != nil {
		c.Problem = err.Error()
	}
	for _, r := range k.reminders {
		c.Fix = append(c.Fix, Check{Key: r.Key, Title: r.Title, Now: r.Now, Why: r.Text})
	}
	reviewDrive(&c, k, done.Done, d.now())
	if data := ninaData(); data != "" {
		c.NINA = true
		reviewNINA(&c, data, k, d.now())
	}
	reviewLogs(&c, d.loggedNights(lib.Root))
	hide := func(checks []Check) (shown []Check) {
		for _, one := range checks {
			if slices.Contains(done.Ignored, one.Key) {
				c.Ignored = append(c.Ignored, one)
			} else {
				shown = append(shown, one)
			}
		}
		return shown
	}
	c.Fix, c.Nights, c.Better, c.Plugins = hide(c.Fix), hide(c.Nights), hide(c.Better), hide(c.Plugins)
	today := d.now()
	for _, care := range cares {
		care.Last = done.Done[care.ID]
		switch care.ID {
		case "guidedarks":
			if made := guideDarks(); made.Format(time.DateOnly) > care.Last && !made.IsZero() {
				care.Last, care.From = made.Format(time.DateOnly), "Read from PHD2"
			}
		case copiedKey, verifiedKey:
			care.From = "Noted by itself"
		case settingsKey:
			care.Last, care.From = "", "Made by itself"
			if _, made := lastProfiles(lib.Root, today.Location()); !made.IsZero() {
				care.Last = made.Format(time.DateOnly)
			} else if !c.NINA {
				continue
			}
		}
		if day, err := time.ParseInLocation(time.DateOnly, care.Last, today.Location()); err == nil {
			care.Ago = ago(day, today)
		} else {
			care.Last = ""
		}
		c.Care = append(c.Care, care)
	}
	return c, nil
}

func ago(day, now time.Time) string {
	switch days := int(now.Sub(day).Hours() / 24); {
	case days < 1:
		return "Today"
	case days < 60:
		return plural(days, "day") + " ago"
	case days < 730:
		return plural(int(float64(days)/30.44), "month") + " ago"
	default:
		return plural(days/365, "year") + " ago"
	}
}

// guideDarks is when the dark library of PHD2 was last made in this computer.
// PHD2 keeps it in darks_defects, of its local data (GetDarksDir, myframe.cpp).
func guideDarks() (last time.Time) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return last
	}
	files, _ := filepath.Glob(filepath.Join(local, "phd2", "darks_defects", "PHD2_dark_lib*.fit"))
	for _, file := range files {
		if info, err := os.Stat(file); err == nil && info.ModTime().After(last) {
			last = info.ModTime()
		}
	}
	return last
}

// Done saves when something was done, as 2026-12-31, or "" to forget it.
func (d *desk) Done(id, day string) error {
	if id == copiedKey || id == verifiedKey || id == settingsKey || !slices.ContainsFunc(cares, func(c Care) bool { return c.ID == id }) {
		return errors.New("that is not in the list")
	}
	if day != "" {
		if _, err := time.Parse(time.DateOnly, day); err != nil || day > d.now().Format(time.DateOnly) {
			return errors.New("the date has to be today or before")
		}
	}
	return d.changeChecks(func(c *doneChecks) {
		if c.Done[id] = day; day == "" {
			delete(c.Done, id)
		}
	})
}

// Ignore hides a check until what it says changes, or shows it again.
func (d *desk) Ignore(key string, on bool) error {
	return d.changeChecks(func(c *doneChecks) {
		c.Ignored = slices.DeleteFunc(c.Ignored, func(k string) bool { return k == key })
		if on {
			c.Ignored = append(c.Ignored, key)
			sort.Strings(c.Ignored)
		}
	})
}

func (d *desk) changeChecks(change func(*doneChecks)) error {
	lib := d.shelf.Load()
	if lib == nil {
		return errors.New("choose first where your objects are kept")
	}
	if err := isConnected(lib.Root, true); err != nil {
		return err
	}
	d.nightsMu.Lock()
	defer d.nightsMu.Unlock()
	done, err := readChecks(lib.Root)
	if err != nil {
		return err // never over something that is not understood
	}
	change(&done)
	data, err := json.MarshalIndent(done, "", "  ")
	if err != nil {
		return err
	}
	return writeWhole(filepath.Join(lib.Root, checksFile), data)
}

// photoFilters lists the names of the filters as the photos have them.
func photoFilters(all []collected) (names []string) {
	for _, o := range all {
		for _, p := range o.Places {
			if p.Place == programSeestar {
				continue
			}
			for _, s := range p.Shots {
				if name := strings.TrimSpace(s.Filter); name != "" && !slices.Contains(names, name) {
					names = append(names, name)
				}
			}
		}
	}
	sort.Strings(names)
	return names
}

func cameraNames(places []place) (names []string) {
	for _, p := range places {
		if p.Camera != "" && !slices.Contains(names, p.Camera) {
			names = append(names, p.Camera)
		}
	}
	return names
}
