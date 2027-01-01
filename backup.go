package main

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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

// keepProfiles copies the profiles to a new folder with the date, if they are
// not the same as in the last one.
func keepProfiles(data, root string, now time.Time) error {
	files, _ := filepath.Glob(filepath.Join(data, "Profiles", "*.profile"))
	profiles := make(map[string][]byte)
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if err := xml.Unmarshal(content, new(ninaProfile)); err != nil {
			return fmt.Errorf("%s is not complete: %w", filepath.Base(file), err)
		}
		profiles[filepath.Base(file)] = content
	}
	if len(profiles) == 0 {
		return nil
	}
	kept := filepath.Join(root, settingsFolder)
	if last, _ := lastProfiles(root, now.Location()); last != "" && sameProfiles(filepath.Join(kept, last), profiles) {
		return nil
	}
	dir := filepath.Join(kept, now.Format(profilesDate))
	if _, err := os.Lstat(dir); err == nil {
		return nil // twice in a minute
	}
	partial := dir + ".partial"
	if err := os.MkdirAll(partial, 0755); err != nil {
		return err
	}
	for name, content := range profiles {
		if err := os.WriteFile(filepath.Join(partial, name), content, 0644); err != nil {
			return err
		}
	}
	return os.Rename(partial, dir)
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

func sameProfiles(dir string, profiles map[string][]byte) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*.profile"))
	if len(files) != len(profiles) {
		return false
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		now, there := profiles[filepath.Base(file)]
		if err != nil || !there || lastUsed.ReplaceAllString(string(content), "") != lastUsed.ReplaceAllString(string(now), "") {
			return false
		}
	}
	return true
}

// KeepSettings copies the profiles if this computer has N.I.N.A.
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
	if err := keepProfiles(data, lib.Root, d.now()); err != nil {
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

// spareFile is a file that the second copy does not have.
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
			if isFolder(filepath.Join(dir, c, objectsFolder)) || isFolder(filepath.Join(dir, c, videosFolder)) {
				all = append(all, filepath.Join(dir, c))
			}
		}
	}
	return all, nil
}

// notCopied compares by name, size and date, as reading everything again would
// take hours. What looks different is compared by content when it is copied.
func notCopied(ctx context.Context, lib library, to string) (missing []spareFile, size int64, err error) {
	visit := func(path string, info os.FileInfo) {
		if ctx.Err() != nil || strings.HasSuffix(path, ".partial") || strings.HasSuffix(path, ".new") {
			return
		}
		rel, err := filepath.Rel(lib.Root, path)
		if err != nil {
			return
		}
		dir := filepath.Dir(filepath.Join(to, rel))
		if !hasCopy(dir, info) {
			missing = append(missing, spareFile{path, dir, info})
			size += info.Size()
		}
	}
	folders, err := worthCopying(lib)
	if err != nil {
		return nil, 0, err
	}
	for _, dir := range folders {
		if err := walkFiles(dir, visit); err != nil {
			return nil, 0, err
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
	return missing, size, ctx.Err()
}

// globEscape is for folders with brackets in their name. Windows has no escape,
// so there any letter is accepted in its place.
func globEscape(path string) string {
	return strings.NewReplacer("[", "?", "*", "?").Replace(path)
}

// hasCopy looks for the file, or for one of its later versions.
func hasCopy(dir string, info os.FileInfo) bool {
	name := info.Name()
	ext := filepath.Ext(name)
	for n := 0; ; n++ {
		as := name
		if n > 0 {
			as = fmt.Sprintf("%s_%d%s", strings.TrimSuffix(name, ext), n, ext)
		}
		there, err := os.Lstat(filepath.Join(dir, as))
		if err != nil {
			return false
		}
		// Some drives keep the time in steps of two seconds.
		if there.Mode().IsRegular() && there.Size() == info.Size() && there.ModTime().Sub(info.ModTime()).Abs() <= 2*time.Second {
			return true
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
	lib := d.shelf.Load()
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
	}
	var out SpareResult
	var bytes int64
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
		before := bytes
		err := os.MkdirAll(f.dir, 0755)
		if err == nil {
			var dest string
			var status copyStatus
			dest, status, err = transfer(f.src, f.dir, true, func(n int64) {
				bytes += n
				onStep(SpareStep{float64(bytes) / float64(max(size, 1)), transferText(i+1, len(missing), bytes, size, time.Since(began))})
			})
			if err == nil && status == alreadyThere { // so that it is not read again the next time
				_ = os.Chtimes(dest, f.info.ModTime(), f.info.ModTime())
			}
		}
		if err != nil {
			bytes = before + f.info.Size()
			out.Problems = append(out.Problems, fmt.Sprintf("%s: %v", f.src, err))
			continue
		}
		out.Files++
	}
	if len(out.Problems) == 0 {
		if err := d.changeChecks(func(c *doneChecks) { c.Done[copiedKey] = d.now().Format(time.DateOnly) }); err != nil {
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
func reviewDrive(c *Checkup, k known, copied string, now time.Time) {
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
}
