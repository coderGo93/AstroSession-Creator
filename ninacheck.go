package main

import (
	_ "embed"
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Compares the profiles and plugins of N.I.N.A. with what the photos need and
// with its documentation. It never writes them: N.I.N.A. keeps the profile in
// use open and saves it again by itself, so a change from here would be lost.

// readProfiles reads the profiles that are in use, the last used first.
func readProfiles(data string) (profiles []ninaProfile, unread int) {
	files, _ := filepath.Glob(filepath.Join(data, "Profiles", "*.profile"))
	for _, file := range files {
		var p ninaProfile
		if text, err := os.ReadFile(file); err != nil || xml.Unmarshal(text, &p) != nil {
			unread++
			continue
		}
		profiles = append(profiles, p)
	}
	sort.SliceStable(profiles, func(i, j int) bool { return profiles[i].LastUsed > profiles[j].LastUsed })
	return profiles, unread
}

// number reads one of the numbers of a profile. NaN is how N.I.N.A. writes that
// there is none.
func number(text string) (float64, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	return n, err == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// finding is a check of one profile, before joining those that are equal.
type finding struct {
	Check
	serious bool
	fine    bool
}

var (
	nameRatio   = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])f/?(\d+(?:\.\d+)?)(?:[^0-9.]|$)`)
	nameReducer = regexp.MustCompile(`(?i)(?:^|[^0-9.])(0\.\d+)x`)
	modelNumber = regexp.MustCompile(`\d{3,}`)
)

// reducerIn is the reducer that the name of a profile says, or 0.
func reducerIn(name string) float64 {
	if m := nameReducer.FindStringSubmatch(name); m != nil {
		n, _ := number(m[1])
		return n
	}
	return 0
}

// cameraOf is the camera of a profile, as the library names it, or "" if it
// cannot be told. Those that are not ZWO are known by their photos.
func cameraOf(p ninaProfile, known []string) string {
	if strings.Contains(strings.ToUpper(p.Camera), "ASI") && modelNumber.MatchString(p.Camera) {
		name, _, _ := strings.Cut(p.Camera, " #") // an alias goes after it
		return cameraFolder(name)
	}
	best := ""
	for _, name := range known {
		if model := cameraModel(name); len(model) > 3 && len(name) > len(best) && strings.Contains(folderKey(p.Camera), model) {
			best = name
		}
	}
	return best
}

// lowNoise is the gain from which these sensors read with less noise (HCG).
// From the manuals of ZWO. The photos do not say it, so others are not checked.
var lowNoise = map[string]float64{"asi2600": 100, "asi585": 200}

func reviewProfile(p ninaProfile, all []ninaProfile, k known) (out []finding) {
	add := func(ok, serious bool, c Check) {
		out = append(out, finding{c, serious, ok})
	}
	on := func(title, value string, want, serious bool, where, why string) {
		if value == "" {
			return // an older N.I.N.A. that does not have it
		}
		words := map[bool]string{true: "On", false: "Off"}
		is := strings.EqualFold(value, "true")
		add(is == want, serious, Check{Title: title, Now: words[is], Want: words[want], Where: where, Why: why})
	}
	const camera, imaging, guider = "Options › Equipment › Camera", "Options › Imaging", "Equipment › Guider"

	dir := strings.TrimSpace(p.Folder)
	add(dir != "" && isFolder(dir), true, Check{Title: "Photos folder", Now: "Not found", Where: imaging + " › Image File Path",
		Why: fmt.Sprintf("N.I.N.A. saves in %q, and it is not there. Is a drive missing?", dir)})
	if p.Format != "" {
		add(p.Format == "FITS", true, Check{Title: "Photo format", Now: p.Format, Want: "FITS", Where: imaging, Why: "This program only reads FITS, so the others would not be moved."})
	}
	if p.Format == "FITS" && p.Compression != "" {
		add(p.Compression == "NONE", true, Check{Title: "FITS compression", Now: p.Compression, Want: "None", Where: imaging, Why: "This program does not read compressed photos, so they would not be moved."})
	}

	// The telescope
	focal, hasFocal := number(p.Focal)
	hasFocal = hasFocal && focal > 0
	const telescope = "Options › Equipment › Telescope"
	focalCheck := Check{Title: "Focal length", Now: "Empty", Where: telescope, Why: "N.I.N.A. needs it to find where it points."}
	if hasFocal {
		focalCheck.Now = fmt.Sprintf("%.0f mm", focal)
		if reducer := reducerIn(p.Name); reducer > 0 {
			longest := 0.0
			for _, other := range all {
				if mm, ok := number(other.Focal); ok && reducerIn(other.Name) == 0 {
					longest = max(longest, mm)
				}
			}
			if longest > 0 && math.Abs(focal-longest) < longest/10 {
				want := fmt.Sprintf("%.0f", longest*reducer)
				focalCheck.Want, focalCheck.Copy, hasFocal = want+" mm", want, false
				focalCheck.Why = fmt.Sprintf("The profile says it has a %gx reducer, but the focal length is the one without it.", reducer)
			}
		}
	}
	add(hasFocal, true, focalCheck)
	if m := nameRatio.FindStringSubmatch(p.Name); m != nil {
		want, _ := number(m[1])
		if ratio, ok := number(p.Ratio); ok && want > 0 {
			add(math.Abs(ratio-want) < want/10, true, Check{Title: "Focal ratio", Now: fmt.Sprintf("f/%g", ratio), Want: fmt.Sprintf("f/%g", want), Copy: m[1], Where: telescope, Why: "It is not the one in the name of the profile."})
		}
	}

	// The camera
	cam := cameraOf(p, k.cameras)
	gain, hasGain := number(p.Gain)
	offset, hasOffset := number(p.Offset)
	hasGain, hasOffset = hasGain && gain >= 0, hasOffset && offset >= 0 // -1 is none
	if cam != "" && (hasGain || hasOffset) {
		var near calibrationSet
		var newest time.Time
		any, same := false, false
		for set, taken := range k.sets {
			if set.camera != folderKey(cam) || set.kind != "bias" {
				continue
			}
			any = true
			same = same || (!hasGain || set.gain == fmt.Sprintf("%.0f", gain)) && (!hasOffset || set.offset == "" || set.offset == fmt.Sprintf("%.0f", offset))
			if taken.After(newest) {
				near, newest = set, taken
			}
		}
		if any {
			const why = "Your newest bias have another value, so they would not match. Use this one, or take new bias."
			if hasGain {
				now := fmt.Sprintf("%.0f", gain)
				add(same || now == near.gain, true, Check{Title: cam + " gain", Now: now, Want: near.gain, Copy: near.gain, Where: camera, Why: why})
			}
			if hasOffset && near.offset != "" {
				now := fmt.Sprintf("%.0f", offset)
				add(same || now == near.offset, true, Check{Title: cam + " offset", Now: now, Want: near.offset, Copy: near.offset, Where: camera, Why: why})
			}
		}
	}
	for model, from := range lowNoise {
		if hasGain && strings.HasPrefix(folderKey(cam), model) {
			add(gain == 0 || gain >= from, false, Check{Title: cam + " low noise", Now: fmt.Sprintf("Gain %.0f", gain), Want: fmt.Sprintf("%.0f or more", from), Where: camera,
				Why: "From there this sensor reads with less noise. Changing it needs new bias."})
		}
	}

	// The filters
	offsets, names := false, make(map[string]bool)
	for _, f := range p.Filters {
		offsets = offsets || strings.TrimSpace(f.Offset) != "0" && f.Offset != ""
		name := strings.TrimSpace(f.Name)
		if name == "" || names[name] {
			continue
		}
		names[name] = true
		for _, photo := range k.filters {
			if commonFilter(photo) == commonFilter(name) && !slices.Contains(k.filters, name) {
				add(false, false, Check{Title: "Filter name", Now: name, Want: photo, Copy: photo, Where: "Options › Equipment › Filter Wheel",
					Why: "Your other photos call it that. PixInsight joins photos by the name of the filter."})
				break
			}
		}
	}
	if len(p.Filters) > 1 && strings.EqualFold(p.UseOffsets, "true") {
		add(offsets, true, Check{Title: "Focus of each filter", Now: "All are 0", Where: "Options › Equipment › Filter Wheel",
			Why: "The filter offsets are on but were not measured, so the focus does not move between filters. Measure them or turn them off."})
	}

	// Pointing, guiding and focus
	if p.Solver == "ASTAP" {
		add(isFile(strings.TrimSpace(p.ASTAP)), true, Check{Title: "ASTAP", Now: "Not found", Where: "Options › Plate Solving", Why: "N.I.N.A. uses it to center the object. Install it with a star database, or choose where it is."})
	}
	if attempts, ok := number(p.Attempts); ok {
		add(attempts >= 2, false, Check{Title: "Attempts to center", Now: fmt.Sprintf("%.0f", attempts), Want: "3", Copy: "3", Where: "Options › Plate Solving", Why: "With one, a passing cloud ends it."})
	}
	lat, okLat := number(p.Latitude)
	long, okLong := number(p.Longitude)
	if okLat && okLong {
		add(lat != 0 || long != 0, true, Check{Title: "Your location", Now: "Empty", Where: "Options › General", Why: "The heights, the twilight and the meridian flip depend on it."})
	}
	horizon := strings.TrimSpace(p.Horizon)
	if horizon != "" {
		add(isFile(horizon), true, Check{Title: "Horizon file", Now: "Not found", Where: "Options › General", Why: fmt.Sprintf("It was in %s.", horizon)})
	} else {
		add(false, false, Check{Title: "Horizon", Now: "None", Where: "Options › General", Why: "With your walls and trees, N.I.N.A. knows when an object is hidden."})
	}
	const flip = imaging + " › Auto Meridian Flip"
	on("Center after the flip", p.Recenter, true, true, flip, "Without it, the object can end in another place of the photo.")
	on("Focus after the flip", p.FocusAfterFlip, true, false, flip, "The mirror of some telescopes moves when they change sides.")
	on("Use side of pier", p.SideOfPier, true, false, flip, "It avoids a flip that is not needed. Try it in daylight: the mount has to report its side well.")
	if pixels, ok := number(p.Dither); ok {
		add(pixels > 0, true, Check{Title: "Dither", Now: "0 pixels", Where: guider, Why: "Moving a little between photos removes hot pixels and lines when stacking."})
	}
	on("Dither only in RA", p.DitherRA, false, false, guider, "It is only for mounts that do not guide well in declination.")
	if p.Backlash != "" {
		add(p.Backlash == "OVERSHOOT", false, Check{Title: "Backlash method", Now: "Absolute", Want: "Overshoot", Where: "Options › Autofocus", Why: "The documentation recommends it for most telescopes. Disconnect the focuser to change it."})
		in, _ := number(p.BacklashIn)
		back, _ := number(p.BacklashOut)
		if p.Backlash == "OVERSHOOT" {
			add(in == 0 || back == 0, true, Check{Title: "Backlash in and out", Now: fmt.Sprintf("%.0f and %.0f", in, back), Want: "One of them 0", Where: "Options › Autofocus", Why: "Overshoot always ends in the same direction, so only one is used."})
		}
	}
	return out
}

// The official list of plugins, as it was when this version was made. See
// catalog/plugins.py.
//
//go:embed catalog/plugins.tsv
var pluginTable string

// Plugin is one that is installed.
type Plugin struct {
	Name, What string
	Note       string // why it may not be needed
	Updated    string // month of its last version
}

type pluginInfo struct {
	name, group, only, what string
	updated                 time.Time
}

// plugins is by name, only with letters and numbers.
var plugins = sync.OnceValue(func() map[string]pluginInfo {
	all := make(map[string]pluginInfo)
	for _, line := range strings.Split(pluginTable, "\n") {
		cells := strings.Split(strings.TrimRight(line, "\r"), "\t")
		if len(cells) < 5 || cells[0] == "" || cells[0][0] == '#' || cells[4] == "" {
			continue
		}
		updated, _ := time.Parse(time.DateOnly, cells[1])
		all[bare(cells[0])] = pluginInfo{cells[0], cells[2], cells[3], cells[4], updated}
	}
	return all
})

// Those worth having with most equipments, all of them kept up to date. file is
// how its program is named, if it was copied by hand.
var advised = []struct {
	name, file string
	needed     bool
}{
	{"Hocus Focus", "hocusfocus", true},
	{"Three Point Polar Alignment", "pluginspolaralignment", true},
	{"Touch 'N' Stars", "touchnstars", false},
	{"Ground Station", "groundstation", false},
	{"Target Scheduler", "targetscheduler", false},
	{"Livestack", "livestack", false},
	{"Horizon Creator", "horizoncreator", false},
	{"Orbitals", "orbitals", false},
}

// quietFor is how long a plugin can be without a new version before saying it.
// It may still work: some have nothing left to change.
const quietFor = 2 * 365 * 24 * time.Hour

func bare(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(s))
}

// installedPlugins lists the plugins, which are in Plugins/<version of
// N.I.N.A.>/<plugin>, each with its files. It uses the newest version.
func installedPlugins(data string) map[string][]string {
	dir := filepath.Join(data, "Plugins")
	versions, _ := visibleFolders(dir)
	sort.Slice(versions, func(i, j int) bool { return slices.Compare(versionOf(versions[i]), versionOf(versions[j])) > 0 })
	found := make(map[string][]string)
	if len(versions) == 0 {
		return found
	}
	top := filepath.Join(dir, versions[0])
	entries, _ := os.ReadDir(top)
	for _, e := range entries {
		if !e.IsDir() {
			if name, isPlugin := strings.CutSuffix(strings.ToLower(e.Name()), ".dll"); isPlugin {
				found[name] = []string{bare(name)}
			}
			continue
		}
		inside, _ := os.ReadDir(filepath.Join(top, e.Name()))
		for _, file := range inside { // without files, it was removed
			found[e.Name()] = append(found[e.Name()], bare(file.Name()))
		}
	}
	return found
}

func versionOf(name string) (parts []int) {
	for _, part := range strings.Split(name, ".") {
		n, err := strconv.Atoi(part)
		if err != nil {
			return nil
		}
		parts = append(parts, n)
	}
	return parts
}

// reviewPlugins says what each installed plugin is for, and which are missing.
func reviewPlugins(c *Checkup, installed map[string][]string, now time.Time) (missing []finding, has map[string]bool) {
	table := plugins()
	has = make(map[string]bool)
	groups := make(map[string][]string)
	var mine []pluginInfo
	for folder, files := range installed {
		info, ok := table[bare(folder)]
		for _, a := range advised {
			if !ok && slices.ContainsFunc(append(files, bare(folder)), func(f string) bool { return strings.Contains(f, a.file) }) {
				info, ok = table[bare(a.name)], true
			}
		}
		if !ok {
			info = pluginInfo{name: folder}
		}
		if has[info.name] {
			continue
		}
		has[info.name] = true
		mine = append(mine, info)
		if info.group != "" {
			groups[info.group] = append(groups[info.group], info.name)
		}
	}
	sort.Slice(mine, func(i, j int) bool { return strings.ToLower(mine[i].name) < strings.ToLower(mine[j].name) })
	for _, info := range mine {
		p := Plugin{Name: info.name, What: info.what}
		if !info.updated.IsZero() {
			p.Updated = info.updated.Format("Jan 2006")
		}
		others := slices.DeleteFunc(slices.Clone(groups[info.group]), func(name string) bool { return name == info.name })
		sort.Strings(others)
		switch {
		case info.what == "":
			p.Note = "Not in the official list"
		case info.only != "":
			p.Note = "Only for " + info.only
		case !info.updated.IsZero() && now.Sub(info.updated) > quietFor:
			p.Note = "No updates since " + info.updated.Format("2006")
		case len(others) > 0:
			p.Note = "Similar to " + strings.Join(others, " and ")
		}
		c.Installed = append(c.Installed, p)
	}
	for _, a := range advised {
		info := table[bare(a.name)]
		one := Check{Key: a.name, Title: a.name, Now: "Not installed", Where: "Plugins › Available", Why: info.what}
		switch {
		case a.needed:
			missing = append(missing, finding{one, false, has[a.name] || len(groups[info.group]) > 0})
		case has[a.name] || info.what == "" || info.group != "" && len(groups[info.group]) > 0: // one like it is enough
		default:
			c.Plugins = append(c.Plugins, one)
		}
	}
	return missing, has
}

func reviewNINA(c *Checkup, data string, k known, now time.Time) {
	all, unread := readProfiles(data)
	if unread > 0 {
		c.Problem = strings.TrimSpace(c.Problem + " " + plural(unread, "profile") + " of N.I.N.A. could not be read.")
	}
	var used []ninaProfile
	for _, p := range all {
		// The one that N.I.N.A. makes at first, and nobody filled in.
		if _, hasFocal := number(p.Focal); !hasFocal && (p.Camera == "" || p.Camera == "No_Device") {
			continue
		}
		used = append(used, p)
		c.Profiles = append(c.Profiles, p.Name)
	}
	missing, has := reviewPlugins(c, installedPlugins(data), now)
	var found []finding
	join := func(f finding, profile string) {
		f.Key = strings.Join([]string{f.Title, f.Now, f.Want}, "|")
		if f.fine {
			f.Key = f.Title
		}
		for i := range found {
			if found[i].Key == f.Key && found[i].Why == f.Why && found[i].fine == f.fine {
				if profile != "" {
					found[i].In = append(found[i].In, profile)
				}
				return
			}
		}
		if profile != "" {
			f.In = []string{profile}
		}
		found = append(found, f)
	}
	for _, p := range used {
		for _, f := range reviewProfile(p, used, k) {
			join(f, p.Name)
		}
		if has["Hocus Focus"] {
			chosen := strings.Contains(p.Plugged.Inner, "HocusFocusStarDetection") && strings.Contains(p.Plugged.Inner, "HocusFocusVMFactory")
			join(finding{Check{Title: "Hocus Focus", Now: "Not in use", Where: "Options › Imaging › Image Options",
				Why: "It is installed, but it has to be chosen in Auto Focus and in Star Detector."}, true, chosen}, p.Name)
		}
	}
	for _, f := range missing {
		join(f, "")
	}
	wrong := make(map[string]bool)
	for _, f := range found {
		if len(f.In) == len(used) {
			f.In = nil // in all of them
		}
		switch {
		case f.fine:
			continue
		case f.serious:
			c.Fix = append(c.Fix, f.Check)
		default:
			c.Better = append(c.Better, f.Check)
		}
		wrong[f.Title] = true
	}
	for _, f := range found {
		if f.fine && !wrong[f.Title] && !slices.Contains(c.Fine, f.Title) {
			c.Fine = append(c.Fine, f.Title)
		}
	}
	sort.Strings(c.Fine)
}
