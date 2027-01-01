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
}

type placeTotal struct {
	Place  string
	Lights int
	Time   exposures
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
	files := 0
	for _, p := range places {
		names, err := visibleFolders(p.Dir)
		if err != nil {
			return nil, 0, err
		}
		for _, name := range names {
			if name == "Rejected" {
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
		c.Nights = len(nightsOf[key])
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
		if p.Place != "" {
			lines = append(lines, "", p.Place+"  "+paint(dim, fmt.Sprintf("%d lights", p.Lights)))
		}
		filters := make([]string, 0, len(p.Time))
		for f := range p.Time {
			filters = append(filters, f)
		}
		sort.Slice(filters, func(i, j int) bool {
			if p.Time[filters[i]] != p.Time[filters[j]] {
				return p.Time[filters[i]] > p.Time[filters[j]]
			}
			return filters[i] < filters[j]
		})
		for _, f := range filters {
			lines = append(lines, fmt.Sprintf("%-12s %s %8s", clip(filterName(f), 12), gauge(p.Time[f]/max(longest, 1), 28), formatHours(p.Time[f])))
		}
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
