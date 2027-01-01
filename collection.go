package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// The "all" view: every object, in every place, with its hours and the nights
// without flats. It only reads.

type collected struct {
	Name    string
	Places  []placeTotal
	Nights  int
	Last    time.Time
	NoFlats []string
	// Lights set aside in the Rejected folder. They are not in the totals.
	Rejected int
}

type placeTotal struct {
	Place  string
	Lights int
	Time   exposures
	Shots  []shot
}

// shot is a photo of the collection.
type shot struct {
	Night  time.Time
	Flat   bool
	Filter string
	How    settings
}

const anyFilter = "*"

// lights returns how the lights of a filter were taken.
func (p placeTotal) lights(filter string) (all []settings) {
	for _, s := range p.Shots {
		if !s.Flat && (filter == anyFilter || s.Filter == filter) {
			all = append(all, s.How)
		}
	}
	return all
}

// gear says with what the photos were taken, or else what the folders say.
func (p placeTotal) gear() string {
	if with := equipment(p.lights(anyFilter)); with != "" {
		return with
	}
	return p.Place
}

// filters returns the filters, the one with more time first.
func (p placeTotal) filters() []string {
	names := make([]string, 0, len(p.Time))
	for f := range p.Time {
		names = append(names, f)
	}
	sort.Slice(names, func(i, j int) bool {
		if p.Time[names[i]] != p.Time[names[j]] {
			return p.Time[names[i]] > p.Time[names[j]]
		}
		return names[i] < names[j]
	})
	return names
}

type nightSummary struct {
	Night time.Time
	What  string
}

// eachNight tells what was taken in each night, the last one first.
func (c collected) eachNight() (nights []nightSummary) {
	what := make(map[time.Time][]string)
	for _, p := range c.Places {
		byNight := make(map[time.Time]map[string][]settings)
		flats := make(map[time.Time]int)
		for _, s := range p.Shots {
			if byNight[s.Night] == nil {
				byNight[s.Night] = make(map[string][]settings)
			}
			if s.Flat {
				flats[s.Night]++
			} else {
				byNight[s.Night][s.Filter] = append(byNight[s.Night][s.Filter], s.How)
			}
		}
		for night, filters := range byNight {
			for _, name := range p.filters() {
				if lights := filters[name]; len(lights) > 0 {
					seconds := 0.0
					for _, s := range lights {
						seconds += s.Exposure
					}
					text := fmt.Sprintf("%s %s: %s", filterName(name), formatHours(seconds), subs(lights))
					if len(c.Places) > 1 {
						text += " (" + p.Place + ")"
					}
					what[night] = append(what[night], text)
				}
			}
			if flats[night] > 0 {
				what[night] = append(what[night], plural(flats[night], "flat"))
			}
		}
	}
	for night, parts := range what {
		nights = append(nights, nightSummary{night, strings.Join(parts, ". ")})
	}
	sort.Slice(nights, func(i, j int) bool { return nights[i].Night.After(nights[j].Night) })
	return nights
}

func (c collected) hours() (total float64) {
	for _, p := range c.Places {
		for _, seconds := range p.Time {
			total += seconds
		}
	}
	return total
}

type nightPhotos struct {
	lights map[string]string // filter in lower case -> as written
	flats  map[string]bool
}

// readCollection reads every photo header. unreadable counts the photos that
// could not be added.
func readCollection(places []place, progress func(files int)) (all []collected, unreadable int, err error) {
	byKey := make(map[string]*collected)
	nightsOf := make(map[string]map[time.Time]bool)
	rejected := make(map[string]int)
	files := 0
	for _, p := range places {
		names, err := visibleFolders(p.Dir)
		if err != nil {
			return nil, 0, err
		}
		for _, name := range names {
			if name == "Rejected" {
				if err := countRejected(filepath.Join(p.Dir, name), rejected); err != nil {
					return nil, 0, err
				}
				continue
			}
			dir := filepath.Join(p.Dir, name)
			years, err := visibleFolders(dir)
			if err != nil {
				return nil, 0, err
			}
			total := placeTotal{Place: p.String(), Time: make(exposures)}
			nights := make(map[time.Time]*nightPhotos)
			for _, year := range years {
				if !yearFolder.MatchString(year) {
					continue
				}
				err := walkFiles(filepath.Join(dir, year), func(path string, _ os.FileInfo) {
					kindDir := filepath.Dir(path)
					nightDir := filepath.Dir(kindDir)
					kind := filepath.Base(kindDir)
					night, ok := nightFromFolder(year, filepath.Base(filepath.Dir(nightDir)), filepath.Base(nightDir))
					if !ok || !isFITS(path) || (kind != kindLight && kind != kindFlat) {
						return
					}
					files++
					progress(files)
					header, err := readFITSHeader(path)
					if err != nil {
						unreadable++
						return
					}
					n := nights[night]
					if n == nil {
						n = &nightPhotos{make(map[string]string), make(map[string]bool)}
						nights[night] = n
					}
					filter := header["FILTER"]
					total.Shots = append(total.Shots, shot{night, kind == kindFlat, filter, settingsFrom(header)})
					if kind == kindFlat {
						n.flats[strings.ToLower(filter)] = true
						return
					}
					n.lights[strings.ToLower(filter)] = filter
					total.Lights++
					total.Time[filter] += exposureTime(header)
				})
				if err != nil {
					return nil, 0, err
				}
			}
			if len(nights) == 0 {
				continue
			}
			key := objectKey(name)
			c := byKey[key]
			if c == nil {
				c = &collected{Name: name}
				byKey[key] = c
				nightsOf[key] = make(map[time.Time]bool)
			}
			c.Places = append(c.Places, total)
			var dates []time.Time
			for night := range nights {
				dates = append(dates, night)
			}
			sort.Slice(dates, func(i, j int) bool { return dates[i].After(dates[j]) })
			for _, night := range dates {
				nightsOf[key][night] = true
				if night.After(c.Last) {
					c.Last = night
				}
				if missing := missingFlats(nights[night].lights, nights[night].flats); len(missing) > 0 {
					c.NoFlats = append(c.NoFlats, nightLabel(night)+": "+strings.Join(missing, ", "))
				}
			}
		}
	}
	for key, c := range byKey {
		c.Nights, c.Rejected = len(nightsOf[key]), rejected[key]
		all = append(all, *c)
	}
	sort.Slice(all, func(i, j int) bool {
		if !all[i].Last.Equal(all[j].Last) {
			return all[i].Last.After(all[j].Last)
		}
		return all[i].Name < all[j].Name
	})
	return all, unreadable, nil
}

// countRejected adds the lights of each object in a Rejected folder.
func countRejected(dir string, byObject map[string]int) error {
	names, err := visibleFolders(dir)
	if err != nil {
		return err
	}
	for _, name := range names {
		key := objectKey(name)
		err := walkFiles(filepath.Join(dir, name), func(path string, _ os.FileInfo) {
			if isFITS(path) && filepath.Base(filepath.Dir(path)) == kindLight {
				byObject[key]++
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// objectKey is the same for folders of the same object, whatever name it has.
func objectKey(folder string) string {
	keys := make(map[string]bool)
	for _, name := range splitTargets(folderComment.ReplaceAllString(folder, "")) {
		if found := lookupCatalog(name); len(found) == 1 && len(found[0].IDs) > 0 {
			name = found[0].IDs[0]
		}
		keys[nameKey(name)] = true
	}
	if len(keys) == 0 {
		return normalizeName(folder)
	}
	list := make([]string, 0, len(keys))
	for k := range keys {
		list = append(list, k)
	}
	sort.Strings(list)
	return strings.Join(list, "+")
}

func showCollection(places []place) {
	live := newLiveLine()
	all, unreadable, err := readCollection(places, func(files int) {
		live.show(-1, fmt.Sprintf("Reading your collection... %d photos", files))
	})
	live.clear()
	if err != nil {
		showError("Could not read all of your collection: %v", err)
		return
	}
	lights, seconds, longest := 0, 0.0, 0.0
	for _, c := range all {
		seconds += c.hours()
		for _, p := range c.Places {
			lights += p.Lights
			for _, s := range p.Time {
				longest = max(longest, s)
			}
		}
	}
	fmt.Println()
	for _, c := range all {
		showPanel(c.Name, formatHours(c.hours())+" in "+plural(c.Nights, "night"), collectionLines(c, longest))
	}
	showOK("%d objects, %d lights, %s in total", len(all), lights, formatHours(seconds))
	if unreadable > 0 {
		showWarning("%d photos could not be read and are not in the totals", unreadable)
	}
	fmt.Println()
}

func collectionLines(c collected, longest float64) []string {
	lines := []string{paint(dim, "last: "+nightLabel(c.Last))}
	for _, p := range c.Places {
		if with := p.gear(); with != "" {
			lines = append(lines, "", with+"  "+paint(dim, plural(p.Lights, "light")))
		}
		for _, f := range p.filters() {
			lines = append(lines, fmt.Sprintf("%-14s %s %8s", clip(filterName(f), 14), gauge(p.Time[f]/max(longest, 1), 28), formatHours(p.Time[f])),
				paint(dim, "  "+subs(p.lights(f))))
		}
	}
	if c.Rejected > 0 {
		lines = append(lines, "", paint(dim, plural(c.Rejected, "rejected light")+", not counted"))
	}
	for i, night := range c.NoFlats {
		if i == 0 {
			lines = append(lines, "")
		}
		if i == 3 {
			lines = append(lines, paint(dim, fmt.Sprintf("  ... and %d more", len(c.NoFlats)-i)))
			break
		}
		lines = append(lines, paint(yellow, "!")+" no flats  "+night)
	}
	return lines
}
