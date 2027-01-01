package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	Rejected   int
	RejectedIn map[string]int // by place and night
}

type placeTotal struct {
	Place  string
	Lights int
	Time   exposures
	Shots  []shot
	Dir    string // folder of the object
	Extra  map[time.Time]nightExtra
	// Folders with the pictures that the Seestar made.
	Pictures []string
}

// shot is a photo of the collection.
type shot struct {
	Path   string
	Night  time.Time
	Taken  time.Time // zero when unknown
	Flat   bool
	Filter string
	How    settings
	Size   int64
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

// with names the folder where the photos are: "ASIAIR, ASI2600MC Pro".
func (p placeTotal) with() string {
	program, camera, _ := strings.Cut(filepath.ToSlash(p.Place), "/")
	if camera == "" {
		return programName(program)
	}
	return programName(program) + ", " + camera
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

func (c collected) hours() (total float64) {
	for _, p := range c.Places {
		for _, seconds := range p.Time {
			total += seconds
		}
	}
	return total
}

// keptNight is what was taken in a night in one place.
type keptNight struct {
	Night                  time.Time
	Place, Dir             string
	First, Last            time.Time // zero when unknown
	Lights                 map[string][]settings
	Flats, Logs, Discarded int
	Shots                  []shot
	Rejected               []string // only of the Seestar
}

func (n *keptNight) add(s shot) {
	n.Shots = append(n.Shots, s)
	if s.Flat {
		n.Flats++
		return
	}
	n.Lights[s.Filter] = append(n.Lights[s.Filter], s.How)
	if s.Taken.IsZero() {
		return
	}
	if n.First.IsZero() || s.Taken.Before(n.First) {
		n.First = s.Taken
	}
	if end := s.Taken.Add(time.Duration(s.How.Exposure * float64(time.Second))); end.After(n.Last) {
		n.Last = end
	}
}

// eachNight returns the nights of every place, the last one first.
func (c collected) eachNight() (nights []*keptNight) {
	for _, p := range c.Places {
		in := make(map[time.Time]*keptNight)
		for _, s := range p.Shots {
			n := in[s.Night]
			if n == nil {
				extra := p.Extra[s.Night]
				n = &keptNight{Night: s.Night, Place: p.Place, Dir: extra.Dir, Logs: extra.Logs, Rejected: extra.Rejected, Discarded: c.RejectedIn[filepath.Join(p.Place, nightLabel(s.Night))], Lights: make(map[string][]settings)}
				in[s.Night] = n
				nights = append(nights, n)
			}
			n.add(s)
		}
	}
	sort.SliceStable(nights, func(i, j int) bool { return nights[i].Night.After(nights[j].Night) })
	return nights
}

// all returns the lights of the night.
func (n *keptNight) all() (all []settings) {
	for _, lights := range n.Lights {
		all = append(all, lights...)
	}
	return all
}

// mainAngles returns the camera angle of each place: the one of its night with
// more lights.
func mainAngles(nights []*keptNight) map[string]float64 {
	angles, most := make(map[string]float64), make(map[string]int)
	for _, n := range nights {
		all := n.all()
		if a := middleAngle(all); a > 0 && len(all) > most[n.Place] {
			angles[n.Place], most[n.Place] = a, len(all)
		}
	}
	return angles
}

// sameNumber returns the night folders that PixInsight would mix. Its WBPP
// script separates the nights with the keyword Night, but it only reads what
// follows in the name: Night_21 of February and of March are the same for it.
func sameNumber(nights []*keptNight) (mixed []string) {
	months := make(map[int][]string)
	for _, n := range nights {
		if n.Place == programSeestar {
			continue // without night folders
		}
		day := folderDate(n.Night)
		if month := day.Format("January 2006"); !slices.Contains(months[day.Day()], month) {
			months[day.Day()] = append(months[day.Day()], month)
		}
	}
	for day := 1; day <= 31; day++ {
		if len(months[day]) > 1 {
			mixed = append(mixed, fmt.Sprintf("Night_%02d of %s", day, strings.Join(months[day], " and ")))
		}
	}
	return mixed
}

// sinceFinal counts the nights taken after the last file of the Final folders.
// Without any, it is 0: the whole object is waiting.
func sinceFinal(places []placeTotal, nights []*keptNight) int {
	var last time.Time
	for _, p := range places {
		dir := filepath.Join(p.Dir, "Final")
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if info, err := e.Info(); err == nil && info.Mode().IsRegular() && !strings.HasPrefix(e.Name(), ".") && info.ModTime().After(last) {
				last = info.ModTime()
			}
		}
	}
	if last.IsZero() {
		return 0
	}
	newer := make(map[time.Time]bool)
	for _, n := range nights {
		if n.First.After(last) {
			newer[n.Night] = true
		}
	}
	return len(newer)
}

// nightExtra is what a night has besides photos.
type nightExtra struct {
	Dir      string
	Logs     int
	Rejected []string
}

type nightPhotos struct {
	lights map[string]string // filter in lower case -> as written
	flats  map[string]bool
}

// readCollection reads every photo header. unreadable counts the photos that
// could not be added.
func readCollection(places []place, loc *time.Location, progress func(files int)) (all []collected, unreadable int, err error) {
	byKey := make(map[string]*collected)
	nightsOf := make(map[string]map[time.Time]bool)
	rejected := make(map[string]map[string]int)
	files := 0
	// add puts together what is in several places.
	add := func(name string, total placeTotal) *collected {
		key := objectKey(name)
		c := byKey[key]
		if c == nil {
			c = &collected{Name: name}
			byKey[key] = c
			nightsOf[key] = make(map[time.Time]bool)
		}
		c.Places = append(c.Places, total)
		for _, s := range total.Shots {
			nightsOf[key][s.Night] = true
			if s.Night.After(c.Last) {
				c.Last = s.Night
			}
		}
		return c
	}
	for _, p := range places {
		if p.Program == programSeestar {
			objects, err := readSeestar(p, loc, func() { files++; progress(files) }, func() { unreadable++ })
			if err != nil {
				return nil, 0, err
			}
			for _, o := range objects {
				if len(o.total.Shots) == 0 {
					continue
				}
				add(o.name, o.total)
				for night, extra := range o.total.Extra {
					if key := objectKey(o.name); len(extra.Rejected) > 0 {
						if rejected[key] == nil {
							rejected[key] = make(map[string]int)
						}
						rejected[key][filepath.Join(p.String(), nightLabel(night))] += len(extra.Rejected)
					}
				}
			}
			continue
		}
		names, err := visibleFolders(p.Dir)
		if err != nil {
			return nil, 0, err
		}
		for _, name := range names {
			if name == "Rejected" {
				if err := countRejected(filepath.Join(p.Dir, name), p.String(), rejected); err != nil {
					return nil, 0, err
				}
				continue
			}
			dir := filepath.Join(p.Dir, name)
			years, err := visibleFolders(dir)
			if err != nil {
				return nil, 0, err
			}
			total := placeTotal{Place: p.String(), Time: make(exposures), Dir: dir, Extra: make(map[time.Time]nightExtra)}
			nights := make(map[time.Time]*nightPhotos)
			for _, year := range years {
				if !yearFolder.MatchString(year) {
					continue
				}
				err := walkPhotos(filepath.Join(dir, year), func(path string, info os.FileInfo, header map[string]string, err error) {
					kindDir := filepath.Dir(path)
					nightDir := filepath.Dir(kindDir)
					kind := filepath.Base(kindDir)
					night, ok := nightFromFolder(year, filepath.Base(filepath.Dir(nightDir)), filepath.Base(nightDir))
					if ok {
						extra := total.Extra[night]
						extra.Dir = nightDir
						if kind == "Logs" {
							extra.Logs++
						}
						total.Extra[night] = extra
					}
					if !ok || !isFITS(path) || (kind != kindLight && kind != kindFlat) {
						return
					}
					files++
					progress(files)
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
					total.Shots = append(total.Shots, shot{path, night, takenAt(header, path, loc), kind == kindFlat, filter, settingsFrom(header), info.Size()})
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
			c := add(name, total)
			var dates []time.Time
			for night := range nights {
				dates = append(dates, night)
			}
			sort.Slice(dates, func(i, j int) bool { return dates[i].After(dates[j]) })
			for _, night := range dates {
				if missing := missingFlats(nights[night].lights, nights[night].flats); len(missing) > 0 {
					c.NoFlats = append(c.NoFlats, nightLabel(night)+": "+strings.Join(missing, ", "))
				}
			}
		}
	}
	for key, c := range byKey {
		c.Nights, c.RejectedIn = len(nightsOf[key]), rejected[key]
		for _, n := range rejected[key] {
			c.Rejected += n
		}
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

func takenAt(header map[string]string, path string, loc *time.Location) time.Time {
	t, _ := captureTime(header, filepath.Base(path), loc)
	return t
}

// countRejected adds the lights of each object in a Rejected folder, by night.
func countRejected(dir, place string, byObject map[string]map[string]int) error {
	names, err := visibleFolders(dir)
	if err != nil {
		return err
	}
	for _, name := range names {
		key := objectKey(name)
		err := walkFiles(filepath.Join(dir, name), func(path string, _ os.FileInfo) {
			if isFITS(path) && filepath.Base(filepath.Dir(path)) == kindLight {
				if byObject[key] == nil {
					byObject[key] = make(map[string]int)
				}
				nightDir := filepath.Dir(filepath.Dir(path))
				month := filepath.Dir(nightDir)
				night, _ := nightFromFolder(filepath.Base(filepath.Dir(month)), filepath.Base(month), filepath.Base(nightDir))
				byObject[key][filepath.Join(place, nightLabel(night))]++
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
	all, unreadable, err := readCollection(places, time.Local, func(files int) {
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
	for _, r := range reminders(all, readCalibration(places, time.Local), time.Now()) {
		showWarning("%s", r.Text)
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
