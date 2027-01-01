package main

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// desk is what the window does. It plans and moves with the same functions as
// the terminal; here there is only what several objects at once need. It does
// not know about the window library, so that it can be tested without it.
type desk struct {
	mu        sync.Mutex // one thing at a time
	start     string
	now       func() time.Time
	memory    memory
	talk      *dialog
	onStep    func(Step)
	gallery   gallery
	outlooks  outlooks
	onOutlook func(OutlookStep)
	onCollect func(files int)
	onNight   func(NightReport)
	judging   task
	nightsMu  sync.Mutex
	nightJobs map[string]nightJob
	known     known // for the checkup; with nightsMu
	asiair    finder
	// The collection is looked at while photos are read, so it does not use mu.
	shelf           atomic.Pointer[library] // where the objects are
	files           sync.RWMutex            // a transfer changes the library
	lib             library
	existed         bool // the library was there, so if it is not, its drive is missing
	sources         []string
	logs            logsFolder
	found           []capture
	remarks         []string // about the folders that were read
	nights          []foundNight
	future          int
	items           []*item
	parcels         []parcel // what is not of a night
	copying         task     // the second copy
	settingsProblem string   // with nightsMu
}

// gear is a program and a camera.
type gear struct{ program, camera string }

func gearOf(c capture) gear { return gear{c.Program, c.Camera} }

// item is one object of the night taken with one gear.
type item struct {
	gear    gear
	objects map[string]bool // as the files name it
	targets []target
	left    bool // the user left it out
	s       session
	p       plan
}

// newDesk makes the window the screen of the program.
func newDesk(start, memoryFile string, now func() time.Time, answer func(prompt) (string, bool)) *desk {
	d := &desk{start: start, now: now, memory: loadMemory(memoryFile), talk: &dialog{answer: answer}, onOutlook: func(OutlookStep) {}, onCollect: func(int) {}, onNight: func(NightReport) {}}
	d.talk.forget()
	screen = d.talk
	return d
}

// connected fails if the drive of the library is not there. Otherwise its
// missing folder would look like a new library.
func (d *desk) connected() error {
	d.existed = d.existed || isFolder(d.lib.Root)
	return isConnected(d.lib.Root, d.existed)
}

func isConnected(root string, existed bool) error {
	if existed && !isFolder(root) || !isFolder(filepath.Dir(root)) {
		return fmt.Errorf("the folder of your objects is not there: %s. Connect its drive and try again", root)
	}
	return nil
}

// inLibrary fails for a folder or file that is not in the library on screen. It
// does not wait for what is being read.
func (d *desk) inLibrary(path string) error {
	if lib := d.shelf.Load(); lib == nil || !contains(lib.Root, path) {
		return errors.New("that folder is not in the library")
	}
	return nil
}

// Near is the folder where the dialog to choose photos, logs or library opens:
// next to what is in use, or else where the program is.
func (d *desk) Near(what string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var places []string
	beside := func(dirs []string) {
		for _, dir := range dirs {
			places = append(places, filepath.Dir(dir))
		}
	}
	switch what {
	case "library":
		if d.lib.Root != "" {
			beside([]string{d.lib.Root})
		}
	case "spare":
		for _, drive := range spareDrives() {
			if d.lib.Root != "" && !onSameDrive(drive, d.lib.Root) {
				places = append(places, drive)
			}
		}
	case "logs":
		if d.logs.Path != "" {
			places = append(places, d.logs.Path)
		}
		places = append(places, d.sources...)
	default:
		beside(d.sources)
		for _, o := range d.memory.Recent {
			beside(o.Captures)
		}
	}
	for _, dir := range append(places, d.start) {
		if isFolder(dir) {
			return dir
		}
	}
	return ""
}

// Home is where the objects are kept.
type Home struct {
	Root     string // "" if it has to be chosen
	Searched string
}

// Open finds the library: near the program or, if not, the last one used.
func (d *desk) Open() Home {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, dir := range []string{d.start, d.memory.Library} {
		if !isFolder(dir) {
			continue
		}
		if root, isLibrary, err := rootIn(dir); err == nil && root != "" {
			d.keepIn(root, isLibrary)
			break
		}
	}
	return d.home()
}

func (d *desk) keepIn(root string, isLibrary bool) {
	d.lib, d.existed = library{Root: root, Plain: !isLibrary}, isFolder(root)
	lib := d.lib
	d.shelf.Store(&lib)
	d.items = nil
	if d.memory.Library != root {
		d.memory.Library = root
		d.memory.save()
	}
}

func (d *desk) home() Home { return Home{Root: d.lib.Root, Searched: d.start} }

func (d *desk) offers() []offer {
	return d.memory.offers(d.asiair.find(drives), append(findNINA(), findSharpCap()...), d.lib.Root)
}

// UseLibrary keeps the objects in the library that dir has. Without one, it
// starts a new one there only if create is set; the folder itself is created
// with the first transfer.
func (d *desk) UseLibrary(dir string, create bool) (Home, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	dir = cleanPath(dir, runtime.GOOS)
	if !isFolder(dir) {
		return d.home(), fmt.Errorf("%s is not a folder", dir)
	}
	root, isLibrary, err := rootIn(dir)
	if err != nil {
		return d.home(), err
	}
	if root == "" {
		if !create {
			return Home{Searched: dir}, nil
		}
		root, isLibrary = filepath.Join(dir, libraryName), true
	}
	d.keepIn(root, isLibrary)
	return d.home(), nil
}

// Mark is a stretch of the night; Object is -1 for the flats.
type Mark struct {
	Object   int
	From, To float64
}

// Amount is a filter and exposure, or the total of a filter.
type Amount struct {
	Name, Time string
	How        string // how the photos were taken
	Count      int
	Fraction   float64
}

// Object is one line of the review.
type Object struct {
	Title, Gear, Hours, Before, To string
	Lights, Flats, Logs            int
	Left                           bool // the user left it out
	Filters                        []Amount
	Warnings, Notes                []string
}

// Review is a night, ready to be transferred.
type Review struct {
	Sources, Others []string
	Photos          int // in the folders, of any type
	Remarks         []string
	Night           string
	Nights          []string
	Current         int
	Size            string
	Hours           []string
	Marks           []Mark
	Objects         []Object
	Logs            string
	Extras          []ExtraRow
	Answered        bool // something was asked, so it can be changed
}

// Read reads the dropped folders. Without them, it uses the first place known
// to have photos.
func (d *desk) Read(paths []string) (Review, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lib.Root == "" {
		return Review{}, errors.New("choose first where your objects are kept")
	}
	if err := d.connected(); err != nil {
		return Review{}, err
	}
	if len(paths) > 0 {
		for i := range paths {
			paths[i] = cleanPath(paths[i], runtime.GOOS)
		}
		if err := d.read(offer{Captures: absolute(paths)}); err != nil {
			return Review{}, err
		}
		return d.review(0)
	}
	var other *offer // photos come first
	for _, o := range d.offers() {
		if d.read(o) != nil {
			continue
		}
		if len(d.nights) > 0 {
			return d.review(0)
		}
		if other == nil && len(d.parcels) > 0 {
			other = &o
		}
	}
	if other != nil {
		_ = d.read(*other)
	}
	return d.review(0)
}

// read replaces what was read only if every folder can be used.
func (d *desk) read(o offer) error {
	logs := logsFolder{Asked: true}
	if isFolder(o.Logs) {
		logs.Path = o.Logs
	}
	places, err := d.lib.places()
	if err != nil {
		return fmt.Errorf("could not read the library: %w", err)
	}
	var found scanResult
	var remarks []string
	seen := make(map[string]bool)
	for _, dir := range o.Captures {
		if contains(dir, d.lib.Root) {
			return errors.New("that folder contains the destination; use the one with the originals")
		}
		for _, p := range places {
			if pathsOverlap(p.Dir, dir) {
				return errors.New("those photos are already filed in your library")
			}
		}
		res, err := scanWithProgress(dir, d.now().Location())
		if err != nil {
			return fmt.Errorf("could not read the whole folder, so it was not used: %w", err)
		}
		found.add(res, seen)
		if n := len(res.Unreadable); n > 0 {
			remarks = append(remarks, fmt.Sprintf("%s could not be read and will stay where they are, such as %s", plural(n, "FITS file"), res.Unreadable[0]))
		}
		if logs.Path == "" {
			logs.Path = logsNear(dir, res.Captures)
		}
	}
	if found.Foreign > 0 {
		remarks = append(remarks, fmt.Sprintf("%s in %s", plural(found.Foreign, "photo"), foreignAdvice))
	} else if len(found.Captures)+len(found.Videos)+len(found.Seestar) == 0 && found.Ignored > 0 {
		remarks = append(remarks, fmt.Sprintf("There are no FITS photos there, only %s of other types", plural(found.Ignored, "file")))
	}
	if d.lib.Plain && len(found.Seestar) > 0 {
		remarks = append(remarks, fmt.Sprintf("%s of a Seestar stay there: they need a library in a folder named %s", plural(len(found.Seestar), "file"), libraryName))
	}
	d.sources, d.logs, d.remarks = o.Captures, logs, remarks
	d.talk.forget()
	d.use(found)
	return nil
}

func (d *desk) use(res scanResult) {
	d.parcels = videoParcels(d.lib, slices.DeleteFunc(res.Videos, func(v video) bool { return isFiled(d.lib, v.Path) }))
	// In a folder of objects, one for bias would look like another object.
	isApart := func(c capture) bool { return c.Calibration != "" && !d.lib.Plain }
	d.parcels = append(d.parcels, calibrationParcels(d.lib, filter(res.Captures, func(c capture) bool { return isApart(c) && !isFiled(d.lib, c.Path) }))...)
	if !d.lib.Plain {
		d.parcels = append(d.parcels, seestarParcels(d.lib, slices.DeleteFunc(res.Seestar, func(f seestarFile) bool { return isFiled(d.lib, f.Path) }))...)
	}
	d.found, d.items = filter(res.Captures, func(c capture) bool { return !isApart(c) }), nil
	d.nights, d.future = nightsWithLights(d.found, d.now())
}

// Look reviews another night of the same folders.
func (d *desk) Look(night int) (Review, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.review(night)
}

// AskAgain forgets the answers and reviews the night again.
func (d *desk) AskAgain(night int) (Review, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.talk.forget()
	return d.review(night)
}

// UseLogs takes the logs from dir.
func (d *desk) UseLogs(dir string, night int) (Review, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if dir = cleanPath(dir, runtime.GOOS); !isFolder(dir) {
		return Review{}, fmt.Errorf("%s is not a folder", dir)
	}
	d.logs.Path = dir
	return d.review(night)
}

func (d *desk) review(night int) (Review, error) {
	if err := d.connected(); err != nil {
		return Review{}, err
	}
	r := Review{Sources: d.sources, Photos: len(d.found), Remarks: append([]string{}, d.remarks...), Logs: d.logs.Path, Current: night}
	for _, o := range d.offers() {
		if o.String() != (offer{Captures: d.sources}).String() {
			r.Others = append(r.Others, o.String())
		}
	}
	for _, p := range d.parcels {
		r.Extras = append(r.Extras, p.row())
	}
	if d.future > 0 {
		r.Remarks = append(r.Remarks, fmt.Sprintf("%s with a future date. Check the clock of the computer that took them", plural(d.future, "photo")))
	}
	d.items = nil
	if len(d.nights) == 0 {
		if len(d.found) > 0 && len(d.parcels) == 0 {
			r.Remarks = append(r.Remarks, "None of the photos is a light with a date, so there is nothing to transfer")
		}
		return r, nil
	}
	if night < 0 || night >= len(d.nights) {
		return r, errors.New("that night is not in the photos")
	}
	when := d.nights[night].Night
	for _, n := range d.nights {
		r.Nights = append(r.Nights, spokenNight(n.Night))
	}
	r.Night = spokenNight(when)

	items := d.identify(when)
	for _, it := range items {
		if it.left {
			continue
		}
		if err := d.plan(it, when); err != nil {
			return r, err
		}
	}
	d.items = items
	r.Answered = len(d.talk.answered) > 0
	d.describe(&r, when)
	return r, nil
}

func isLightOf(c capture, night time.Time) bool {
	return c.Kind == kindLight && !c.Conflict && c.Night.Equal(night)
}

// identify lists the objects of the night. Names of the same object, such as
// "M 101" and "M101", make one.
func (d *desk) identify(when time.Time) []*item {
	lights := filter(d.found, func(c capture) bool { return isLightOf(c, when) })
	var gears []gear
	seen := make(map[gear]bool)
	for _, c := range lights {
		if g := gearOf(c); !seen[g] {
			seen[g] = true
			gears = append(gears, g)
		}
	}
	var items []*item
	for _, g := range gears {
		first := len(items)
		groups := groupBy(filter(lights, func(c capture) bool { return gearOf(c) == g }), func(c capture) string { return c.Object })
		sort.SliceStable(groups, func(i, j int) bool { return groups[i].Count > groups[j].Count })
		for _, group := range groups {
			about := group.Name
			if about == "" {
				about = plural(group.Count, "light") + " without the name of the object"
			}
			d.talk.start("name\n"+group.Name, about)
			it := &item{gear: g, objects: map[string]bool{group.Name: true}}
			it.left = d.leaves(func() {
				targets, ok := []target(nil), false
				if group.Name != "" {
					targets, ok = resolveTyped(nil, group.Name)
				}
				if !ok {
					targets = askTargets(nil, nil)
				}
				it.targets = targets
			})
			if other := sameTargets(items[first:], it); other != nil {
				other.objects[group.Name] = true
				for n := range other.targets {
					for _, t := range it.targets {
						if other.targets[n].is(t.Names[0]) {
							other.targets[n].Names = append(other.targets[n].Names, t.Names...)
						}
					}
				}
				continue
			}
			items = append(items, it)
		}
	}
	// In the order of the night, as the strip shows them.
	began := make(map[*item]time.Time)
	for _, c := range lights {
		for _, it := range items {
			if it.gear == gearOf(c) && it.objects[c.Object] && !c.Taken.IsZero() && (began[it].IsZero() || c.Taken.Before(began[it])) {
				began[it] = c.Taken
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return began[items[i]].Before(began[items[j]]) })
	return items
}

func sameTargets(items []*item, it *item) *item {
	if it.left {
		return nil
	}
	for _, other := range items {
		same := !other.left && len(other.targets) == len(it.targets)
		for _, t := range it.targets {
			same = same && containsTarget(other.targets, t)
		}
		if same {
			return other
		}
	}
	return nil
}

// leaves runs a part of the planning and reports whether the user left the
// object out.
func (d *desk) leaves(f func()) (left bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, left = r.(leftOut); !left {
				panic(r)
			}
		}
	}()
	f()
	return false
}

// plan finds the folder and the files of an item. It changes nothing.
func (d *desk) plan(it *item, when time.Time) (err error) {
	d.talk.start(fmt.Sprintf("plan\n%v\n%v\n%s", when, it.gear, sessionFolder(it.targets)), sessionFolder(it.targets))
	// Only what can belong to it, so that the engine has less to ask.
	captures := filter(d.found, func(c capture) bool {
		return gearOf(c) == it.gear && !(isLightOf(c, when) && !it.objects[c.Object])
	})
	it.left = d.leaves(func() {
		if it.s, err = newSession(nil, d.lib, captures, d.sources, when, it.targets); err != nil {
			return
		}
		d.talk.messages = nil
		logs := d.logs
		it.p = makePlan(nil, it.s, &logs)
		for _, m := range d.talk.problems() { // those that no question showed
			it.p.Warnings = append(it.p.Warnings, warning{Text: m.Text})
		}
	})
	lights := 0
	for _, j := range it.p.Jobs {
		if filepath.Base(j.DestDir) == kindLight {
			lights++
		}
	}
	it.left = it.left || lights == 0 // an answer discarded them
	return err
}

// describe fills in what the page shows of the items.
func (d *desk) describe(r *Review, when time.Time) {
	how := make(map[string]settings)
	for _, c := range d.found {
		how[c.Path] = c.How
	}
	files := make(map[string]int64)
	for _, it := range d.items {
		o := Object{Left: it.left, Title: d.title(it), Gear: gearName(it.gear)}
		if it.left {
			r.Objects = append(r.Objects, o)
			continue
		}
		details := make(map[string]detail)
		seconds := 0.0
		var used []settings
		for _, j := range it.p.Jobs {
			files[j.Src] = j.Size
			switch filepath.Base(j.DestDir) {
			case kindLight:
				o.Lights++
				used = append(used, how[j.Src])
				seconds += j.Exposure
				t := details[j.Label]
				details[j.Label] = detail{t.Count + 1, t.Seconds + j.Exposure}
			case kindFlat:
				o.Flats++
			default:
				o.Logs++
			}
		}
		labels := make([]string, 0, len(details))
		for label := range details {
			labels = append(labels, label)
		}
		sort.Strings(labels)
		for _, label := range labels {
			o.Filters = append(o.Filters, Amount{Name: label, Time: formatHours(details[label].Seconds), Count: details[label].Count})
		}
		o.Hours, o.To = formatHours(seconds), it.s.CapturePath
		if with := equipment(used); with != "" {
			o.Gear = with
		}
		o.Before = nightsBefore(it.s)
		for _, c := range destinationCautions(it.s, it.p.Jobs) {
			if strings.HasPrefix(c, "NEW folder") {
				o.Notes = append(o.Notes, c)
			} else {
				o.Warnings = append(o.Warnings, c)
			}
		}
		for _, w := range it.p.Warnings {
			text := w.Text
			if len(w.Files) > 0 {
				text += " " + w.Files[0]
				if more := len(w.Files) - 1; more > 0 {
					text += fmt.Sprintf(" and %d more", more)
				}
			}
			o.Warnings = append(o.Warnings, text)
		}
		o.Notes = append(o.Notes, it.p.Notes...)
		r.Objects = append(r.Objects, o)
	}
	var size int64
	for _, s := range files {
		size += s
	}
	r.Size = formatSize(size)
	stray := filter(d.found, func(c capture) bool {
		for _, it := range d.items {
			if it.gear == gearOf(c) {
				return false
			}
		}
		return c.Kind == kindFlat && c.Night.Equal(when)
	})
	if len(stray) > 0 {
		r.Remarks = append(r.Remarks, fmt.Sprintf("%s left out: they are from another camera or program", plural(len(stray), "flat")))
	}
	r.Hours, r.Marks = d.strip(when)
}

func (d *desk) title(it *item) string {
	if it.s.TargetRoot != "" {
		return filepath.Base(it.s.TargetRoot)
	}
	if len(it.targets) > 0 {
		return sessionFolder(it.targets)
	}
	for name := range it.objects {
		return displayName(name)
	}
	return ""
}

func gearName(g gear) string {
	var parts []string
	for _, s := range []string{programName(g.program), cameraFolder(g.camera)} {
		if s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, ", ")
}

// nightsBefore tells how many other nights the object has. This one may be
// there already, after a transfer that was interrupted.
func nightsBefore(s session) string {
	here, err := filepath.Rel(s.TargetRoot, s.CapturePath)
	count := 0
	for i, f := range s.Folders {
		nights, listErr := countNights(f.Dir)
		if listErr != nil && i == 0 {
			continue // a new object
		}
		for _, n := range nights {
			if i > 0 || err != nil || n.Folder != filepath.ToSlash(here) {
				count++
			}
		}
	}
	if count == 0 {
		return ""
	}
	return plural(count, "night")
}

// strip places the photos of the night from 18:00 to 09:00, or as far as they
// need.
func (d *desk) strip(when time.Time) (hours []string, marks []Mark) {
	var shots []capture
	for _, c := range d.found {
		if c.Night.Equal(when) && !c.Conflict && !c.Taken.IsZero() && (c.Kind == kindLight || c.Kind == kindFlat) {
			shots = append(shots, c)
		}
	}
	if len(shots) == 0 {
		return nil, nil
	}
	sort.SliceStable(shots, func(i, j int) bool { return shots[i].Taken.Before(shots[j].Taken) })
	day := shots[0].Taken
	if day.Hour() < 12 {
		day = day.AddDate(0, 0, -1)
	}
	at := func(hour int) time.Time {
		return time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, day.Location())
	}
	from, to := 18, 33
	for shots[0].Taken.Before(at(from)) {
		from -= 3
	}
	for !shots[len(shots)-1].Taken.Before(at(to)) {
		to += 3
	}
	for h := from; h <= to; h += 3 {
		hours = append(hours, fmt.Sprintf("%02d:00", h%24))
	}
	place := func(t time.Time) float64 {
		return min(float64(t.Sub(at(from)))/float64(at(to).Sub(at(from))), 1)
	}
	for _, c := range shots {
		who := -1
		if c.Kind == kindLight {
			for i, it := range d.items {
				if it.gear == gearOf(c) && it.objects[c.Object] {
					who = i
				}
			}
		}
		begin, end := place(c.Taken), place(c.Taken.Add(time.Duration(max(c.Exposure, 60)*float64(time.Second))))
		if n := len(marks); n > 0 && marks[n-1].Object == who && begin-marks[n-1].To < 0.012 {
			marks[n-1].To = max(marks[n-1].To, end)
			continue
		}
		marks = append(marks, Mark{who, begin, end})
	}
	return hours, marks
}

// spokenNight is "11 to 12 March 2026".
func spokenNight(night time.Time) string {
	end := folderDate(night)
	if night.Month() == end.Month() {
		return fmt.Sprintf("%d to %d %s %d", night.Day(), end.Day(), end.Month(), end.Year())
	}
	return fmt.Sprintf("%d %s to %d %s %d", night.Day(), night.Month(), end.Day(), end.Month(), end.Year())
}

// batch returns the plans of the chosen items, in order. A flat or a log is
// shared by the objects of the night: every one gets a copy, and the original
// leaves with the last, if nothing that stays in the source needs it.
func (d *desk) batch(chosen []int) ([]*item, error) {
	var items []*item
	used := make(map[int]bool)
	for _, n := range chosen {
		if n < 0 || n >= len(d.items) || used[n] || d.items[n].left {
			return nil, errors.New("that object is not in the review")
		}
		used[n] = true
		it := *d.items[n]
		it.p.Jobs = append([]copyJob{}, it.p.Jobs...)
		items = append(items, &it)
	}
	if len(items) == 0 {
		return nil, errors.New("choose at least one object")
	}
	when := items[0].s.Night
	staying := filter(d.found, func(c capture) bool {
		if c.Kind != kindLight || c.Conflict || c.Night.IsZero() {
			return false
		}
		for _, it := range items {
			if c.Night.Equal(when) && it.gear == gearOf(c) && it.objects[c.Object] {
				return false
			}
		}
		return true
	})
	nightOfFile := make(map[string]time.Time)
	for _, c := range d.found {
		nightOfFile[c.Path] = c.Night
	}
	last := make(map[string]int)
	for i, it := range items {
		for _, j := range it.p.Jobs {
			last[j.Src] = i
		}
	}
	for i, it := range items {
		for n := range it.p.Jobs {
			j := &it.p.Jobs[n]
			kind := filepath.Base(j.DestDir)
			if kind == kindLight {
				j.Keep = false
				continue
			}
			j.Keep = j.Stay || last[j.Src] != i
			for _, c := range staying {
				switch kind {
				case kindFlat:
					j.Keep = j.Keep || gearOf(c) == it.gear && (c.Night.Equal(when) || c.Night.Equal(nightOfFile[j.Src]))
				default:
					j.Keep = j.Keep || c.Night.Equal(when)
				}
			}
		}
	}
	return items, nil
}

// Missing returns the space that the chosen objects lack, or "".
func (d *desk) Missing(chosen []int, extras ...ChosenExtra) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	items, moves, err := d.accepted(chosen, extras)
	if err != nil {
		return "", err
	}
	return d.missing(items, moves), nil
}

// accepted returns the plans of what was chosen, of objects and of the rest.
func (d *desk) accepted(chosen []int, extras []ChosenExtra) (items []*item, moves []extraMove, err error) {
	if len(chosen) > 0 || len(extras) == 0 {
		if items, err = d.batch(chosen); err != nil {
			return nil, nil, err
		}
	}
	moves, err = d.extraMoves(extras)
	return items, moves, err
}

func (d *desk) missing(items []*item, moves []extraMove) string {
	var jobs []copyJob
	for _, it := range items {
		jobs = append(jobs, it.p.Jobs...)
	}
	for _, m := range moves {
		jobs = append(jobs, m.jobs...)
	}
	if short := missingSpace(session{CapturePath: d.lib.Root}, jobs); short > 0 {
		return formatSize(short)
	}
	return ""
}

// Step is the progress of a transfer.
type Step struct {
	Object   int     // the extras follow the objects
	Fraction float64 // of all of it
	Text     string
	Done     bool // this object
}

// Arrived is an object that was transferred.
type Arrived struct{ Title, Total string }

// Result is how a transfer ended.
type Result struct {
	OK       bool
	Arrived  []Arrived
	Files    int
	Left     int      // lights that are still in the source
	Rest     []string // and what else, such as "2 videos"
	Spare    string   // the second copy, if its drive is here
	Folder   string
	Problems []string
	Drives   []string // that can be ejected, as the system names them
}

// Transfer moves the chosen objects one after another, and stops at the first
// one with a problem.
func (d *desk) Transfer(chosen []int, extras ...ChosenExtra) (Result, error) {
	d.StopReading()
	d.files.Lock()
	defer d.files.Unlock()
	d.mu.Lock()
	defer d.mu.Unlock()
	items, moves, err := d.accepted(chosen, extras)
	if err != nil {
		return Result{}, err
	}
	if err := d.connected(); err != nil {
		return Result{}, err
	}
	if short := d.missing(items, moves); short != "" {
		return Result{}, fmt.Errorf("not enough space: %s are missing on the destination drive. Nothing was moved", short)
	}
	// Each part is an object of the night, or a parcel.
	type part struct {
		row, files    int
		size          int64
		title, folder string
		run           func() bool
		total         func() string
	}
	var parts []part
	var total, before int64
	add := func(p part, jobs []copyJob) {
		p.files = len(jobs)
		for _, j := range jobs {
			p.size += j.Size
		}
		total += p.size
		parts = append(parts, p)
	}
	for i, it := range items {
		add(part{row: chosen[i], title: filepath.Base(it.s.TargetRoot), folder: it.s.CapturePath,
			run: func() bool { return carryOut(it.s, it.p) }, total: func() string { return totalOf(it.s) }}, it.p.Jobs)
	}
	for _, m := range moves {
		add(part{row: len(d.items) + m.n, title: m.title, folder: m.dir,
			run: func() bool { return carryExtra(d.lib.Root, m) }, total: func() string { return m.total(m.dir) }}, m.jobs)
	}
	d.items = nil // this review is over, whatever happens
	step := func(s Step) {
		if d.onStep != nil {
			d.onStep(s)
		}
	}
	reading := d.talk.onProgress
	defer func() { d.talk.onProgress = reading }()
	out := Result{OK: true}
	for _, p := range parts {
		d.talk.start("", "")
		d.talk.onProgress = func(fraction float64, text string) {
			if text == removingText {
				fraction = 1
			}
			step(Step{p.row, (float64(before) + fraction*float64(p.size)) / float64(max(total, 1)), text, false})
		}
		if err := d.connected(); err != nil { // creating its folders would hide that it is gone
			showError("%v", err)
			out.OK = false
		} else {
			out.OK = p.run()
			d.existed = d.existed || out.OK
		}
		d.talk.onProgress = reading
		out.Problems = append(out.Problems, d.troubles()...)
		if !out.OK {
			break
		}
		before += p.size
		out.Files += p.files
		out.Folder = p.folder
		out.Arrived = append(out.Arrived, Arrived{p.title, p.total()})
		step(Step{p.row, float64(before) / float64(max(total, 1)), "", true})
	}
	if len(out.Arrived) > 0 {
		d.memory.remember(offer{d.sources, d.logs.Path})
	}
	for _, drive := range externalDrives(append([]string{d.lib.Root}, d.sources...)) {
		out.Drives = append(out.Drives, driveName(drive))
	}
	d.talk.start("", "")
	d.use(rescan(d.sources, d.now().Location()))
	for _, n := range d.nights {
		for _, g := range n.Objects {
			out.Left += g.Count
		}
	}
	rest := make(map[string]int)
	for _, p := range d.parcels {
		if !p.off {
			rest[p.what] += p.count
		}
	}
	for what, n := range rest {
		out.Rest = append(out.Rest, plural(n, what))
	}
	sort.Strings(out.Rest)
	if spare := d.memory.Spare; spare != "" && isFolder(spare) {
		out.Spare = spare
	}
	return out, nil
}

// Eject ejects the drives of the objects and the photos once the program is
// closed, which has to be done next.
func (d *desk) Eject() error {
	d.StopReading()
	d.mu.Lock()
	defer d.mu.Unlock()
	return ejectAfterClosing(externalDrives(append([]string{d.lib.Root}, d.sources...)))
}

// troubles returns what went wrong, with the details that follow each problem.
func (d *desk) troubles() []string {
	var out []string
	inside := false
	for _, m := range d.talk.messages {
		switch m.Kind {
		case "warning", "error":
			out, inside = append(out, m.Text), true
		case "note":
			if inside {
				out = append(out, m.Text)
			}
		default:
			inside = false
		}
	}
	return out
}

// totalOf is what the object has now, in every place.
func totalOf(s session) string {
	sum := 0.0
	if all, err := existingExposures(s.Folders, nil); err == nil {
		for _, seconds := range all {
			sum += seconds
		}
	}
	nights := 0
	for _, f := range s.Folders {
		list, err := countNights(f.Dir)
		if err != nil {
			return ""
		}
		nights += len(list)
	}
	if sum == 0 {
		return plural(nights, "night")
	}
	return formatHours(sum) + " in " + plural(nights, "night")
}

// Kept is an object of the collection.
type Kept struct {
	Name, Hours, Last string
	Size              string // of its lights and flats
	Bytes             int64
	Seconds           float64
	Nights            int
	Setups            []Setup
	EachNight         []KeptNight
	NoFlats           []string
	Rejected          int
	New               int      // nights after the last finished picture
	Renamed           []string // filters with several names
	Goal              float64  // hours
	Note, AstroBin    string
	Foldered          int      // nights with their own folder
	Mixed             []string // nights that PixInsight would take as the same
	Folders           []string
	Pictures          []Picture
	Preview           *Outlook // nil with too few lights
}

// Setup is a program and camera with which an object was photographed.
type Setup struct {
	Gear, Guide string
	Scales      string // focal lengths, if they are different
	With, Hours string // the program and camera of its folder, and what it has
	Bytes       int64
	Seconds     float64
	Nights      int
	Angle       string // of the camera, to repeat it
	Filters     []Amount
}

type KeptNight struct {
	Key                                  string // to ask for its photos
	When, Place, Hours, From, To, Folder string
	Size                                 string
	Filters                              []Amount
	Flats, Logs, Rejected                int
	Angle                                string
	Turned                               int // degrees from the other nights, if they are many
}

type Picture struct{ ID, Name, Path string }

// Collection is everything the user has.
type Collection struct {
	Root, Hours string
	Size        string
	Lights      int
	Unreadable  int
	Problem     string // with the notes
	Calibration []Reminder
	Objects     []Kept
	Videos      []KeptVideos
}

// Collection reads the whole library and changes nothing.
func (d *desk) Collection() (Collection, error) {
	d.files.RLock() // the photos of a transfer can still be read meanwhile, not moved
	defer d.files.RUnlock()
	lib := d.shelf.Load()
	if lib == nil {
		return Collection{}, errors.New("choose first where your objects are kept")
	}
	c := Collection{Root: lib.Root}
	if err := isConnected(lib.Root, true); err != nil && isConnected(lib.Root, false) != nil {
		return c, err
	}
	places, err := lib.collectionPlaces()
	if err != nil {
		return c, err
	}
	nightJobs := make(map[string]nightJob)
	notes, err := readNotes(lib.Root)
	if err != nil {
		c.Problem = err.Error()
	}
	jobs := make(map[string]outlookJob)
	all, unreadable, err := readCollection(places, d.now().Location(), func(files int) {
		if files%25 == 0 {
			d.onCollect(files)
		}
	})
	if err != nil {
		return c, err
	}
	c.Unreadable = unreadable
	sets := readCalibration(lib.calibrationPlaces(places), d.now().Location())
	c.Calibration = reminders(all, sets, d.now())
	longest, sum := 1.0, 0.0
	var bytes int64
	for _, o := range all {
		sum += o.hours()
		for _, p := range o.Places {
			for _, seconds := range p.Time {
				longest = max(longest, seconds)
			}
		}
	}
	for _, o := range all {
		k := Kept{Name: o.Name, Seconds: o.hours(), Hours: formatHours(o.hours()), Last: nightLabel(o.Last), Nights: o.Nights, NoFlats: o.NoFlats, Rejected: o.Rejected}
		nights := o.eachNight()
		angles := mainAngles(nights)
		n := notes[objectKey(o.Name)]
		k.Goal, k.Note, k.AstroBin = n.Goal, n.Text, astroBin(nights)
		k.New, k.Mixed, k.Renamed = sinceFinal(o.Places, nights), sameNumber(nights), renamedFilters(o.Places)
		for _, p := range o.Places {
			c.Lights += p.Lights
			setup := Setup{Gear: p.gear(), With: p.with()}
			seen := make(map[time.Time]bool)
			for _, s := range p.Shots {
				setup.Bytes += s.Size
				if !s.Flat {
					seen[s.Night] = true
					setup.Seconds += s.How.Exposure
				}
			}
			setup.Hours, setup.Nights = formatHours(setup.Seconds), len(seen)
			if guides := mostUsed(p.lights(anyFilter), func(s settings) string { return cameraFolder(s.Guide) }); len(guides) > 0 {
				setup.Guide = strings.Join(guides, " and ")
			}
			if scales := focals(p.lights(anyFilter)); len(scales) > 1 {
				setup.Scales = strings.Join(scales, " and ")
			}
			if a := angles[p.Place]; a > 0 {
				setup.Angle = spokenAngle(a)
			}
			for _, name := range p.filters() {
				setup.Filters = append(setup.Filters, Amount{Name: commonFilter(name), Time: formatHours(p.Time[name]), Fraction: p.Time[name] / longest, How: subs(p.lights(name))})
			}
			k.Setups = append(k.Setups, setup)
			k.Bytes += setup.Bytes
		}
		for _, p := range o.Places {
			k.Folders = append(k.Folders, p.Dir)
			pictures := finalPictures(p.Dir)
			for _, dir := range p.Pictures {
				pictures = append(pictures, picturesIn(dir)...)
			}
			d.gallery.offer(pictures)
			for _, pic := range pictures {
				k.Pictures = append(k.Pictures, Picture(pic))
			}
		}
		k.Preview = d.outlook(o, lib.Root, jobs)
		for _, n := range nights {
			night := KeptNight{When: nightLabel(n.Night), Folder: n.Dir, Flats: n.Flats, Logs: n.Logs, Rejected: n.Discarded}
			night.Key = n.Dir
			if n.Place == programSeestar {
				night.Key += "|" + n.Night.Format(time.DateOnly) // a folder has several nights
			} else {
				k.Foldered++
			}
			job := nightJob{dir: n.Dir, rejected: n.Rejected}
			var size int64
			for _, s := range n.Shots {
				size += s.Size
				if s.Flat {
					job.flats = append(job.flats, s)
				} else {
					job.lights = append(job.lights, s)
				}
			}
			nightJobs[night.Key] = job
			night.Size = formatSize(size)
			if a := middleAngle(n.all()); a > 0 {
				night.Angle = spokenAngle(a)
				if off := turned(a, angles[n.Place]); off >= turnedFrom {
					night.Turned = int(math.Round(off))
				}
			}
			if len(o.Places) > 1 {
				night.Place = n.Place
			}
			if !n.First.IsZero() {
				night.From, night.To = n.First.Format("15:04"), n.Last.Format("15:04")
			}
			total := 0.0
			for name, lights := range n.Lights {
				seconds := 0.0
				for _, s := range lights {
					seconds += s.Exposure
				}
				total += seconds
				night.Filters = append(night.Filters, Amount{Name: commonFilter(name), Time: formatHours(seconds), Count: len(lights), How: subs(lights)})
			}
			sort.Slice(night.Filters, func(i, j int) bool { return night.Filters[i].Name < night.Filters[j].Name })
			night.Hours = formatHours(total)
			k.EachNight = append(k.EachNight, night)
		}
		k.Size = formatSize(k.Bytes)
		bytes += k.Bytes
		c.Objects = append(c.Objects, k)
	}
	c.Hours, c.Size = formatHours(sum), formatSize(bytes)
	var lastVideo time.Time
	c.Videos, lastVideo = readKeptVideos(*lib, d.gallery.offer)
	d.nightsMu.Lock()
	d.nightJobs = nightJobs
	d.known = known{lib.Root, c.Calibration, sets, photoFilters(all), readLastNight(all), lastVideo, cameraNames(places)}
	d.nightsMu.Unlock()
	d.outlooks.mu.Lock()
	d.outlooks.jobs = jobs
	d.outlooks.mu.Unlock()
	return c, nil
}

// Show opens a folder of the library in Finder or Explorer.
func (d *desk) Show(path string) error {
	if err := d.inLibrary(path); err != nil {
		return err
	}
	return openFolder(path)
}
