package main

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// Two copies that protect from losing things: the settings of N.I.N.A., next to
// the photos, and the photos, on another drive. Nothing is ever deleted or
// replaced here, neither the original nor an older copy.

// ---- The settings of N.I.N.A.

const settingsFolder = "NINA settings"

// N.I.N.A. writes it each time that it opens a profile.
var lastUsed = regexp.MustCompile(`<LastUsed>[^<]*</LastUsed>`)

// keepProfiles copies the profiles, and the sequences that they use, to a new
// folder with the date, if they are not the same as in the last one.
func keepProfiles(data, root string, now time.Time) error {
	files, _ := filepath.Glob(filepath.Join(data, "Profiles", "*.profile"))
	all := make(map[string][]byte)
	var sequences []string
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		var p ninaProfile
		if err := xml.Unmarshal(content, &p); err != nil {
			return fmt.Errorf("%s is not complete: %w", filepath.Base(file), err)
		}
		all[filepath.Base(file)] = content
		sequences = append(sequences, p.Sequences, p.Templates, p.Targets)
	}
	if len(all) == 0 {
		return nil
	}
	if err := readSequences(sequences, all); err != nil {
		return err
	}
	kept := filepath.Join(root, settingsFolder)
	if last, _ := lastProfiles(root, now.Location()); last != "" && sameProfiles(filepath.Join(kept, last), all) {
		return nil
	}
	dir := filepath.Join(kept, now.Format(profilesDate))
	if _, err := os.Lstat(dir); err == nil {
		return nil // twice in a minute
	}
	partial := dir + ".partial"
	for name, content := range all {
		to := filepath.Join(partial, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(to), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(to, content, 0644); err != nil {
			return err
		}
	}
	return os.Rename(partial, dir)
}

const (
	sequencesFolder = "Sequences"
	maxSequences    = 2000
	maxSequenceSize = 20 << 20
)

// readSequences adds the sequences, templates and targets, which are JSON, or XML
// if they are old. Their folders may be anywhere, even one with much more.
func readSequences(dirs []string, all map[string][]byte) error {
	var roots []string
	for _, dir := range dirs {
		dir = filepath.Clean(strings.TrimSpace(dir))
		if !filepath.IsAbs(dir) || !isFolder(dir) || dir == filepath.Dir(dir) {
			continue
		}
		if slices.ContainsFunc(roots, func(r string) bool { return contains(r, dir) }) {
			continue
		}
		roots = append(slices.DeleteFunc(roots, func(r string) bool { return contains(dir, r) }), dir)
	}
	sort.Strings(roots)
	used := make(map[string]bool)
	for _, dir := range roots {
		name := filepath.Base(dir)
		for n := 2; used[name]; n++ {
			name = fmt.Sprintf("%s_%d", filepath.Base(dir), n)
		}
		used[name] = true
		seen, count := 0, 0
		var problem error
		err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
			if seen++; seen > 20*maxSequences || count > maxSequences {
				problem = fmt.Errorf("%s has too many files to be only for sequences", dir)
				return filepath.SkipAll
			}
			ext := strings.ToLower(filepath.Ext(path))
			if err != nil || !e.Type().IsRegular() || ext != ".json" && ext != ".xml" {
				return err
			}
			info, err := e.Info()
			if err != nil || info.Size() > maxSequenceSize {
				return err
			}
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(dir, path)
			all[strings.Join([]string{sequencesFolder, name, filepath.ToSlash(rel)}, "/")] = content
			count++
			return err
		})
		if err == nil {
			err = problem
		}
		if err != nil {
			return err
		}
	}
	return nil
}

const (
	schedulerFolder = "Target Scheduler"
	schedulerEvery  = 7 * 24 * time.Hour // it changes each night, and may be large
)

// keepScheduler copies the database of the Target Scheduler plugin, which has the
// projects and what was taken. While N.I.N.A. may be writing it, it uses the copy
// that the plugin makes when it starts.
func keepScheduler(data, root string, now time.Time) error {
	from := filepath.Join(data, "SchedulerPlugin")
	to := filepath.Join(root, settingsFolder, schedulerFolder)
	content := wholeDatabase(filepath.Join(from, "schedulerdb.sqlite"))
	if content == nil {
		backups, _ := filepath.Glob(filepath.Join(from, "schedulerdb-*-backup.sqlite"))
		sort.Strings(backups) // by date
		for i := len(backups) - 1; i >= 0 && content == nil; i-- {
			content = wholeDatabase(backups[i])
		}
	}
	if content == nil {
		return nil
	}
	kept, _ := filepath.Glob(filepath.Join(globEscape(to), "*.sqlite"))
	sort.Strings(kept)
	if len(kept) > 0 {
		last := kept[len(kept)-1]
		made, err := time.ParseInLocation(profilesDate, strings.TrimSuffix(filepath.Base(last), ".sqlite"), now.Location())
		if err == nil && now.Sub(made) < schedulerEvery {
			return nil
		}
		if old, err := os.ReadFile(last); err == nil && bytes.Equal(old, content) {
			return nil
		}
	}
	return writeWhole(filepath.Join(to, now.Format(profilesDate)+".sqlite"), content)
}

// wholeDatabase returns a SQLite file, or nil if it is being written.
func wholeDatabase(path string) []byte {
	before, err := os.Stat(path)
	if err != nil {
		return nil
	}
	for _, beside := range []string{"-journal", "-wal"} {
		if info, err := os.Stat(path + beside); err == nil && info.Size() > 0 {
			return nil
		}
	}
	content, err := os.ReadFile(path)
	after, err2 := os.Stat(path)
	if err != nil || err2 != nil || !bytes.HasPrefix(content, []byte("SQLite format 3\x00")) || after.Size() != int64(len(content)) || !after.ModTime().Equal(before.ModTime()) {
		return nil
	}
	return content
}

const profilesDate = "2006-01-02 15.04"

// lastProfiles returns the newest folder with profiles.
func lastProfiles(root string, loc *time.Location) (folder string, made time.Time) {
	names, _ := visibleFolders(filepath.Join(root, settingsFolder))
	for _, name := range names {
		if t, err := time.ParseInLocation(profilesDate, name, loc); err == nil && t.After(made) {
			folder, made = name, t
		}
	}
	return folder, made
}

func sameProfiles(dir string, all map[string][]byte) bool {
	count, same := 0, true
	err := walkFiles(dir, func(path string, _ os.FileInfo) {
		count++
		rel, _ := filepath.Rel(dir, path)
		content, err := os.ReadFile(path)
		now, there := all[filepath.ToSlash(rel)]
		same = same && err == nil && there && lastUsed.ReplaceAllString(string(content), "") == lastUsed.ReplaceAllString(string(now), "")
	})
	return err == nil && same && count == len(all)
}

// KeepSettings copies the settings if this computer has N.I.N.A.
func (d *desk) KeepSettings() error {
	d.files.RLock()
	defer d.files.RUnlock()
	lib, data := d.shelf.Load(), ninaData()
	if lib == nil || data == "" || !isFolder(lib.Root) {
		return nil
	}
	d.nightsMu.Lock()
	defer d.nightsMu.Unlock()
	d.settingsProblem = ""
	err := keepProfiles(data, lib.Root, d.now())
	if err2 := keepScheduler(data, lib.Root, d.now()); err == nil {
		err = err2
	}
	if err != nil {
		d.settingsProblem = fmt.Sprintf("The settings of N.I.N.A. were not copied: %v", err)
	}
	return nil
}

// ---- The photos, on another drive

const (
	spareName = "AstroSession backup"
	copiedKey = "copy" // in the checks: when all of it was last copied
)

var spareDrives = connectedDrives

// spareFile is a file of the library and the folder of its copy.
type spareFile struct {
	src, dir string
	info     os.FileInfo
}

// worthCopying lists the folders of the library with photos: not the rest that
// a user may keep there, such as the star catalogs of PixInsight.
func worthCopying(lib library) ([]string, error) {
	if lib.Plain {
		return []string{lib.Root}, nil
	}
	programs, err := visibleFolders(lib.Root)
	if err != nil {
		return nil, err
	}
	var all []string
	for _, p := range programs {
		dir := filepath.Join(lib.Root, p)
		if strings.EqualFold(p, programSeestar) || p == settingsFolder {
			all = append(all, dir)
			continue
		}
		cameras, err := visibleFolders(dir)
		if err != nil {
			return nil, err
		}
		for _, c := range cameras {
			inside, err := visibleFolders(filepath.Join(dir, c))
			if err != nil {
				return nil, err
			}
			if slices.ContainsFunc(inside, func(name string) bool {
				return name == objectsFolder || name == videosFolder || calibrationFolder(name) != ""
			}) {
				all = append(all, filepath.Join(dir, c))
			}
		}
	}
	return all, nil
}

// notCopied compares by name, size and date, as reading everything again would
// take hours. What looks different is compared by content when it is copied.
func notCopied(ctx context.Context, lib library, to string) (missing []spareFile, size int64, err error) {
	err = eachWorthCopying(ctx, lib, to, func(f spareFile) {
		if !hasCopy(f.dir, f.info) {
			missing = append(missing, f)
			size += f.info.Size()
		}
	})
	return missing, size, err
}

// eachWorthCopying goes through the files of the library and where their copy is
// or would be.
func eachWorthCopying(ctx context.Context, lib library, to string, each func(spareFile)) error {
	visit := func(path string, info os.FileInfo) {
		if ctx.Err() != nil || strings.HasSuffix(path, ".partial") || strings.HasSuffix(path, ".new") {
			return
		}
		rel, err := filepath.Rel(lib.Root, path)
		if err != nil {
			return
		}
		each(spareFile{path, filepath.Dir(filepath.Join(to, rel)), info})
	}
	folders, err := worthCopying(lib)
	if err != nil {
		return err
	}
	for _, dir := range folders {
		if err := walkFiles(dir, visit); err != nil {
			return err
		}
	}
	if !lib.Plain {
		own, _ := filepath.Glob(filepath.Join(globEscape(lib.Root), "AstroSession *"))
		for _, path := range own {
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				visit(path, info)
			}
		}
	}
	return ctx.Err()
}

// globEscape is for folders with brackets in their name. Windows has no escape,
// so there any letter is accepted in its place.
func globEscape(path string) string {
	return strings.NewReplacer("[", "?", "*", "?").Replace(path)
}

func hasCopy(dir string, info os.FileInfo) bool { return copyOf(dir, info) != "" }

// copyOf looks for the file, or for one of its later versions.
func copyOf(dir string, info os.FileInfo) string {
	name := info.Name()
	ext := filepath.Ext(name)
	for n := 0; ; n++ {
		as := name
		if n > 0 {
			as = fmt.Sprintf("%s_%d%s", strings.TrimSuffix(name, ext), n, ext)
		}
		there, err := os.Lstat(filepath.Join(dir, as))
		if err != nil {
			return ""
		}
		// Some drives keep the time in steps of two seconds.
		if there.Mode().IsRegular() && there.Size() == info.Size() && there.ModTime().Sub(info.ModTime()).Abs() <= 2*time.Second {
			return filepath.Join(dir, as)
		}
	}
}

// Spare is the state of the second copy.
type Spare struct {
	Folder    string // "" if it was never chosen or its drive is not here
	Files     int    // that it lacks
	Size      string
	Missing   string // space
	Ago, From string // the last time, and the folder with the originals
}

// spareFolder returns where the second copy is: where it was the last time, or
// else a drive that has one.
func (d *desk) spareFolder(root string) string {
	d.mu.Lock()
	known := d.memory.Spare
	d.mu.Unlock()
	if known != "" && isFolder(known) && checkSpare(known, root) == nil {
		return known
	}
	for _, drive := range spareDrives() {
		if dir := filepath.Join(drive, spareName); isFolder(dir) && checkSpare(dir, root) == nil {
			return dir
		}
	}
	return ""
}

var onSameDrive = sameDrive

func checkSpare(dir, root string) error {
	if pathsOverlap(dir, root) {
		return errors.New("that folder is the one with your photos")
	}
	if onSameDrive(dir, root) {
		return errors.New("that folder is on the same drive as your photos. If the drive fails, both are lost. Choose another drive")
	}
	return nil
}

// UseSpare chooses where the second copy goes. It creates nothing.
func (d *desk) UseSpare(dir string) error {
	lib := d.shelf.Load()
	if lib == nil {
		return errors.New("choose first where your objects are kept")
	}
	if !isFolder(dir) {
		return fmt.Errorf("%s is not a folder", dir)
	}
	if err := checkSpare(dir, lib.Root); err != nil {
		return err
	}
	if filepath.Base(dir) != spareName {
		dir = filepath.Join(dir, spareName)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.memory.Spare = dir
	d.memory.save()
	return nil
}

// Spare compares the second copy with the library. It only reads.
func (d *desk) Spare() (Spare, error) {
	d.files.RLock()
	defer d.files.RUnlock()
	lib := d.shelf.Load()
	if lib == nil {
		return Spare{}, errors.New("choose first where your objects are kept")
	}
	if err := isConnected(lib.Root, true); err != nil {
		return Spare{}, err
	}
	s := Spare{From: lib.Root}
	if done, err := readChecks(lib.Root); err == nil {
		if day, err := time.ParseInLocation(time.DateOnly, done.Done[copiedKey], d.now().Location()); err == nil {
			s.Ago = ago(day, d.now())
		}
	}
	if s.Folder = d.spareFolder(lib.Root); s.Folder == "" {
		d.mu.Lock()
		chosen := d.memory.Spare
		d.mu.Unlock()
		if chosen == "" || !isFolder(filepath.Dir(chosen)) || checkSpare(filepath.Dir(chosen), lib.Root) != nil {
			return s, nil
		}
		s.Folder = chosen // the first time
	}
	missing, size, err := notCopied(context.Background(), *lib, s.Folder)
	if err != nil {
		return s, fmt.Errorf("could not read everything: %w", err)
	}
	s.Files, s.Size = len(missing), formatSize(size)
	if free, ok := freeSpace(filepath.Dir(s.Folder)); ok && size > free {
		s.Missing = formatSize(size - free)
	}
	return s, nil
}

// SpareStep is the progress of the copy.
type SpareStep struct {
	Fraction float64
	Text     string
}

// SpareResult is how it ended.
type SpareResult struct {
	Files    int
	Stopped  bool
	Problems []string
}

// StopSpare stops the copy after the file that it is copying.
func (d *desk) StopSpare() { d.copying.halt() }

// CopySpare copies what is missing. Each file is read back and compared.
func (d *desk) CopySpare(onStep func(SpareStep)) (out SpareResult, err error) {
	done := make(chan struct{})
	d.copying.start(func(ctx context.Context) {
		defer close(done)
		out, err = d.copySpare(ctx, onStep)
	})
	<-done
	return out, err
}

func (d *desk) copySpare(ctx context.Context, onStep func(SpareStep)) (SpareResult, error) {
	d.files.RLock()
	defer d.files.RUnlock()
	defer stayAwake()()
	lib, isNew := d.shelf.Load(), false
	if lib == nil {
		return SpareResult{}, errors.New("choose first where your objects are kept")
	}
	d.mu.Lock()
	to := d.memory.Spare
	d.mu.Unlock()
	if found := d.spareFolder(lib.Root); found != "" {
		to = found
	}
	if to == "" || !isFolder(filepath.Dir(to)) {
		return SpareResult{}, errors.New("the drive of the second copy is not connected")
	}
	if err := checkSpare(filepath.Dir(to), lib.Root); err != nil {
		return SpareResult{}, err
	}
	missing, size, err := notCopied(ctx, *lib, to)
	if ctx.Err() != nil {
		return SpareResult{Stopped: true}, nil
	}
	if err != nil {
		return SpareResult{}, fmt.Errorf("could not read everything, so nothing was copied: %w", err)
	}
	if free, ok := freeSpace(filepath.Dir(to)); ok && size > free {
		return SpareResult{}, fmt.Errorf("not enough space: %s are missing on that drive. Nothing was copied", formatSize(size-free))
	}
	if err := os.Mkdir(to, 0755); err != nil && !os.IsExist(err) {
		return SpareResult{}, err
	} else if err == nil {
		isNew = true
	}
	var out SpareResult
	var read int64
	began := time.Now()
	for i, f := range missing {
		if ctx.Err() != nil {
			out.Stopped = true
			return out, nil
		}
		// Creating the folders would hide that a drive is gone.
		if !isFolder(to) || !isFolder(lib.Root) {
			out.Problems = append(out.Problems, "A drive was disconnected. Connect it and try again: it goes on with what is missing.")
			return out, nil
		}
		before := read
		err := os.MkdirAll(f.dir, 0755)
		if err == nil {
			var dest string
			var status copyStatus
			dest, status, err = transfer(f.src, f.dir, true, func(n int64) {
				read += n
				onStep(SpareStep{float64(read) / float64(max(size, 1)), transferText(i+1, len(missing), read, size, time.Since(began))})
			})
			if err == nil && status == alreadyThere { // so that it is not read again the next time
				_ = os.Chtimes(dest, f.info.ModTime(), f.info.ModTime())
			}
		}
		if err != nil {
			read = before + f.info.Size()
			out.Problems = append(out.Problems, fmt.Sprintf("%s: %v", f.src, err))
			continue
		}
		out.Files++
	}
	if len(out.Problems) == 0 {
		if err := d.changeChecks(func(c *doneChecks) {
			c.Done[copiedKey] = d.now().Format(time.DateOnly)
			if isNew { // all of it was just read back
				c.Done[verifiedKey] = c.Done[copiedKey]
			}
		}); err != nil {
			out.Problems = append(out.Problems, fmt.Sprintf("Everything was copied, but the date was not saved: %v", err))
		}
	}
	return out, nil
}

// ---- What the checkup says of the drive and the last night

// lastNight is what the collection knows of the last night, for the checkup.
type lastNight struct {
	night   time.Time
	noFlats []string // filters without any flat
	each    int64    // bytes of a usual night
}

const usualNights = 10

func readLastNight(all []collected) (last lastNight) {
	size := make(map[time.Time]int64)
	for _, o := range all {
		for _, p := range o.Places {
			for _, s := range p.Shots {
				if p.Place == programSeestar {
					continue
				}
				size[s.Night] += s.Size
				if !s.Flat && s.Night.After(last.night) {
					last.night = s.Night
				}
			}
		}
	}
	nights := make([]time.Time, 0, len(size))
	for n := range size {
		nights = append(nights, n)
	}
	sort.Slice(nights, func(i, j int) bool { return nights[i].After(nights[j]) })
	nights = nights[:min(len(nights), usualNights)]
	for _, n := range nights {
		last.each += size[n] / int64(len(nights))
	}
	// A flat is for all the objects of that night with the same camera.
	lights, flats := make(map[string]map[string]string), make(map[string]map[string]bool)
	for _, o := range all {
		for _, p := range o.Places {
			for _, s := range p.Shots {
				if p.Place == programSeestar || !s.Night.Equal(last.night) {
					continue
				}
				if lights[p.Place] == nil {
					lights[p.Place], flats[p.Place] = make(map[string]string), make(map[string]bool)
				}
				if key := strings.ToLower(s.Filter); s.Flat {
					flats[p.Place][key] = true
				} else {
					lights[p.Place][key] = s.Filter
				}
			}
		}
	}
	for place := range lights {
		last.noFlats = append(last.noFlats, missingFlats(lights[place], flats[place])...)
	}
	sort.Strings(last.noFlats)
	return last
}

// flatsInTime is how long a reminder of flats can help. Later, the camera was
// probably moved.
const flatsInTime = 4 * 24 * time.Hour

// reviewDrive adds what the drive and the last night need.
func reviewDrive(c *Checkup, k known, done map[string]string, now time.Time) {
	copied := done[copiedKey]
	if k.last.night.IsZero() && k.lastVideo.IsZero() {
		return
	}
	date := k.last.night.Format(time.DateOnly)
	if len(k.last.noFlats) > 0 && now.Sub(k.last.night) < flatsInTime {
		c.Fix = append(c.Fix, Check{Key: "flats " + date, Title: "Flats of the last night", Now: "None for " + strings.Join(k.last.noFlats, ", "),
			Why: "Take them before you turn the camera or change the focus. Without them, the dust and the dark corners stay in the picture."})
	}
	if free, ok := freeSpace(k.root); ok && k.last.each > 0 {
		left := int(free / k.last.each)
		check := Check{Key: "space", Title: "Space on the drive", Now: "About " + plural(left, "night"),
			Why: fmt.Sprintf("%s are free, and your last nights used about %s each.", formatSize(free), formatSize(k.last.each))}
		switch {
		case left < 5:
			check.Key = "space for few" // hiding the other one does not hide this
			c.Fix = append(c.Fix, check)
		case left < 15:
			c.Better = append(c.Better, check)
		default:
			c.Fine = append(c.Fine, fmt.Sprintf("Space on the drive, about %d nights", min(left, 1000)))
		}
	}
	switch {
	case copied == "":
		c.Fix = append(c.Fix, Check{Key: "second copy", Title: "Second copy of your photos", Now: "None", Open: copiedKey,
			Why: "The originals leave the source when you transfer, so this drive has the only ones."})
	case copied <= date || copied < k.lastVideo.Format(time.DateOnly):
		c.Better = append(c.Better, Check{Key: "second copy since " + copied, Title: "Second copy of your photos", Now: "There are newer photos", Open: copiedKey,
			Why: "Connect the other drive, and only what is missing is copied."})
	default:
		c.Fine = append(c.Fine, "Second copy of your photos")
	}
	if copied == "" {
		return
	}
	checked := Check{Key: "check of the copy " + done[verifiedKey], Title: "Check of the second copy", Now: "Never", Open: copiedKey,
		Why: "A file can be damaged with the years without changing its date. This reads both drives and compares them."}
	if day, err := time.ParseInLocation(time.DateOnly, done[verifiedKey], now.Location()); err == nil {
		if now.Sub(day) < oldCheck {
			c.Fine = append(c.Fine, checked.Title)
			return
		}
		checked.Now = ago(day, now)
	}
	c.Better = append(c.Better, checked)
}
