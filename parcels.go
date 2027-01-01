package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// What is filed apart from the nights of an object: videos, bias, darks, and the
// photos of a Seestar. Each parcel is a line of the review, and goes whole.

type parcel struct {
	kind, what      string // kind is the section, and what, one of its files
	title           string // "" if the user has to say it
	hint            string // the folder it was in
	program, camera string // "" when unknown
	detail          string
	day             time.Time
	count           int
	size            int64
	off             bool // only if the user wants
	// place says where it goes. dir is the folder to open later.
	place func(object, camera string) (dir string, jobs []copyJob, err error)
	total func(dir string) string
}

const (
	kindVideos      = "Videos"
	kindCalibration = "Bias and darks"
)

// ExtraRow is a parcel in the review.
type ExtraRow struct {
	Kind, What              string
	Object, Camera, Program string
	Hint, Detail            string
	When, Size              string
	Count                   int
	Sure                    bool // if not, the user says what it is
	Off                     bool
}

// ChosenExtra is a parcel that was accepted, with what was written in it.
type ChosenExtra struct {
	N              int
	Object, Camera string
}

func (p parcel) row() ExtraRow {
	r := ExtraRow{Kind: p.kind, What: p.what, Object: p.title, Camera: cameraFolder(p.camera), Program: programName(p.program), Hint: p.hint,
		Detail: p.detail, Size: formatSize(p.size), Count: p.count, Sure: p.title != "", Off: p.off}
	if !p.day.IsZero() {
		r.When = p.day.Format("2 January 2006")
	}
	return r
}

// extraMove is an accepted parcel, ready to be moved.
type extraMove struct {
	n          int
	title, dir string
	jobs       []copyJob
	total      func(dir string) string
}

func (d *desk) extraMoves(chosen []ChosenExtra) ([]extraMove, error) {
	var moves []extraMove
	used := make(map[int]bool)
	for _, c := range chosen {
		if c.N < 0 || c.N >= len(d.parcels) || used[c.N] {
			return nil, errors.New("that is not in the review")
		}
		used[c.N] = true
		p := d.parcels[c.N]
		object, camera := p.title, p.camera
		if object == "" {
			if object = solarName(c.Object); object == "" {
				object = safeFolderName(c.Object)
			}
		}
		if cameraFolder(camera) == "" {
			camera = cameraFolder(c.Camera)
		}
		if object == "" || camera == "" {
			return nil, errors.New("write what it is, and the camera")
		}
		dir, jobs, err := p.place(object, camera)
		if err != nil {
			return nil, err
		}
		title := object
		if p.kind == kindVideos {
			title = filepath.Base(dir)
		}
		moves = append(moves, extraMove{n: c.N, title: title, dir: dir, jobs: jobs, total: p.total})
	}
	return moves, nil
}

// carryExtra does what was accepted, as carryOut does with a session.
func carryExtra(root string, m extraMove) (done bool) {
	defer stayAwake()()
	for _, j := range m.jobs {
		if err := os.MkdirAll(j.DestDir, 0755); err != nil {
			showError("Could not create the folders, so nothing was moved: %v", err)
			return false
		}
	}
	return moveFiles(root, m.jobs)
}

// cameraBase finds or names the folder of a camera in a program. A camera is the
// same with or without its brand and "Pro", if only one folder can be it. Without
// a program, it is the one that already has that camera.
func cameraBase(lib library, program, camera string) (string, error) {
	if lib.Plain {
		return lib.Root, nil
	}
	programs, err := visibleFolders(lib.Root)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	here, in, like := "", make(map[string]bool), make(map[string]bool)
	for _, p := range programs {
		if folderKey(p) == folderKey(program) {
			program = p
		}
	}
	for _, p := range programs {
		cameras, err := visibleFolders(filepath.Join(lib.Root, p))
		if err != nil {
			return "", err
		}
		for _, c := range cameras {
			if folderKey(c) == folderKey(cameraFolder(camera)) {
				if p == program {
					here = c
				}
				in[p] = true
			} else if model := cameraModel(camera); model != "" && model == cameraModel(c) {
				like[c] = true
			}
		}
	}
	if program == "" {
		if len(in) != 1 {
			return filepath.Join(lib.Root, otherProgram, cameraFolder(camera)), nil
		}
		for program = range in {
		}
	}
	name := cameraFolder(camera)
	switch {
	case here != "":
		name = here
	case len(in) > 0:
	case len(like) == 1:
		for name = range like {
		}
	}
	return filepath.Join(lib.Root, program, name), nil
}

const otherProgram = "Other"

// isFiled reports whether a video, a bias or a dark is already in its place.
func isFiled(lib library, path string) bool {
	rel, err := filepath.Rel(realPath(lib.Root), realPath(path))
	if err != nil {
		return false
	}
	parts, at := strings.Split(filepath.ToSlash(rel), "/"), 2
	if lib.Plain {
		at = 0
	}
	return parts[0] != ".." && len(parts) > at+1 && (parts[at] == videosFolder || calibrationFolder(parts[at]) != "") ||
		!lib.Plain && parts[0] == programSeestar
}

// fileKey tells if a file that was filed by hand is the same one. Its content is
// compared later, before the original leaves.
type fileKey struct {
	name string
	size int64
}

var addedNumber = regexp.MustCompile(`_\d+$`)

// filesUnder lists the files of some folders and where they are. One that got a
// number, because there was another with its name, also counts with its own.
func filesUnder(dirs ...string) map[fileKey]string {
	all := make(map[fileKey]string)
	for _, dir := range dirs {
		_ = walkFiles(dir, func(path string, info os.FileInfo) {
			all[fileKey{info.Name(), info.Size()}] = filepath.Dir(path)
			ext := filepath.Ext(path)
			plain := fileKey{addedNumber.ReplaceAllString(strings.TrimSuffix(info.Name(), ext), "") + ext, info.Size()}
			if _, there := all[plain]; !there {
				all[plain] = filepath.Dir(path)
			}
		})
	}
	return all
}

// ---- Videos

// videoParcels puts together those of an object in a night with a camera.
func videoParcels(lib library, all []video) (parcels []parcel) {
	index := make(map[string]int)
	sets := make([][]video, 0)
	for _, v := range all {
		day := videoDay(v.Object, v.Taken)
		key := strings.Join([]string{v.Program, v.Camera, v.Object, day.Format(time.DateOnly)}, "\x00")
		i, there := index[key]
		if !there {
			i = len(parcels)
			index[key] = i
			p := parcel{kind: kindVideos, what: "video", program: v.Program, camera: v.Camera, day: day, off: v.Program == "",
				total: func(dir string) string { return plural(countVideos(dir).count, "video") }}
			if v.Sure {
				p.title = v.Object
			} else {
				p.hint = v.Object
			}
			parcels, sets = append(parcels, p), append(sets, nil)
		}
		sets[i] = append(sets[i], v)
		parcels[i].count++
		parcels[i].size += v.Size
	}
	for i := range parcels {
		program, videos := parcels[i].program, sets[i]
		parcels[i].place = func(object, camera string) (string, []copyJob, error) {
			dir, err := videosDir(lib, program, camera, object)
			if err != nil {
				return "", nil, err
			}
			var jobs []copyJob
			for _, v := range videos {
				// A name that was just written may change the day.
				day := videoDay(object, v.Taken)
				to := filepath.Join(dir, day.Format("2006"), day.Format("January"), day.Format("02"))
				// The video goes last: while it is in the source, it is offered again.
				for _, f := range append(append([]fileSize{}, v.Beside...), v.fileSize) {
					jobs = append(jobs, copyJob{Src: f.Path, DestDir: to, Size: f.Size})
				}
			}
			return dir, jobs, nil
		}
	}
	sort.SliceStable(parcels, func(i, j int) bool {
		if !parcels[i].day.Equal(parcels[j].day) {
			return parcels[i].day.After(parcels[j].day)
		}
		return parcels[i].title+parcels[i].hint < parcels[j].title+parcels[j].hint
	})
	return parcels
}

// ---- Bias and darks

const (
	biasFrames = "bias"
	darkFrames = "darks"
	// After this time without photos, the next ones are another set.
	betweenSets = 6 * time.Hour
)

// calibrationFrom returns the kind that the header says, or "" for the rest. The
// name of the folder is not enough: these are kept for months.
func calibrationFrom(imageType string) string {
	t := strings.ToLower(strings.TrimSpace(imageType))
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(t, "frame"), "field"))
	switch t {
	case "bias", "zero":
		return biasFrames
	case "dark":
		return darkFrames
	}
	return ""
}

// calibrationFolder is the kind that a folder next to Objects keeps, or "".
func calibrationFolder(name string) string {
	switch lower := strings.ToLower(name); {
	case strings.HasPrefix(lower, "bias"):
		return biasFrames
	case strings.HasPrefix(lower, "dark"):
		return darkFrames
	}
	return ""
}

// calibrationDir is the folder for the bias or darks of a camera. They serve with
// any program, so it prefers where that camera already has them.
func calibrationDir(lib library, program, camera, kind string) (string, error) {
	base, err := cameraBase(lib, program, camera)
	if err != nil {
		return "", err
	}
	bases := []string{base}
	for _, dir := range foldersLike(lib.Root, filepath.Join("*", "*")) {
		if folderKey(filepath.Base(dir)) == folderKey(filepath.Base(base)) {
			bases = append(bases, dir)
		}
	}
	for _, dir := range bases {
		names, err := visibleFolders(dir)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		best := ""
		for _, name := range names {
			if calibrationFolder(name) == kind && (best == "" || len(name) < len(best)) {
				best = name
			}
		}
		if best != "" {
			return filepath.Join(dir, best), nil
		}
	}
	return filepath.Join(base, map[string]string{biasFrames: "Bias", darkFrames: "Darks"}[kind]), nil
}

func calibrationParcels(lib library, all []capture) (parcels []parcel) {
	all = append([]capture{}, all...)
	sort.SliceStable(all, func(i, j int) bool { return all[i].Taken.Before(all[j].Taken) })
	type group struct{ program, camera, kind string }
	open := make(map[group]int) // the set that is still growing
	last := make(map[group]time.Time)
	var sets [][]capture
	for _, c := range all {
		g := group{c.Program, c.Camera, c.Calibration}
		i, there := open[g]
		if !there || c.Taken.Sub(last[g]) > betweenSets {
			i = len(parcels)
			open[g] = i
			p := parcel{kind: kindCalibration, what: map[string]string{biasFrames: "bias photo", darkFrames: "dark photo"}[g.kind], title: map[string]string{biasFrames: "Bias", darkFrames: "Darks"}[g.kind],
				program: c.Program, camera: c.Camera, day: c.Taken, total: func(string) string { return "" }}
			parcels, sets = append(parcels, p), append(sets, nil)
		}
		last[g] = c.Taken
		sets[i] = append(sets[i], c)
		parcels[i].count++
		parcels[i].size += c.Size
	}
	for i := range parcels {
		photos, program, day := sets[i], parcels[i].program, parcels[i].day
		kind := photos[0].Calibration
		var how []string
		told := make(map[string]bool)
		for _, c := range photos {
			set := calibrationSet{kind: kind, gain: c.How.Gain, offset: c.How.Offset, temp: c.How.Temp, exposure: c.How.Exposure}
			if c.How.Gain != "" && !told[set.String()] {
				told[set.String()] = true
				how = append(how, set.String())
			}
		}
		if parcels[i].detail = strings.Join(how[:min(len(how), 3)], "; "); len(how) > 3 {
			parcels[i].detail += fmt.Sprintf(" and %d more", len(how)-3)
		}
		parcels[i].place = func(_, camera string) (string, []copyJob, error) {
			dir, err := calibrationDir(lib, program, camera, kind)
			if err != nil {
				return "", nil, err
			}
			to := filepath.Join(dir, day.Format("2 Jan 2006"))
			if day.IsZero() {
				to = filepath.Join(dir, "No date")
			}
			names, _ := visibleFolders(dir)
			for _, name := range names {
				if strings.EqualFold(name, filepath.Base(to)) {
					to = filepath.Join(dir, name)
				}
			}
			there := filesUnder(dir)
			var jobs []copyJob
			for _, c := range photos {
				j := copyJob{Src: c.Path, DestDir: to, Size: c.Size}
				if filed := there[fileKey{filepath.Base(c.Path), c.Size}]; filed != "" {
					j.DestDir = filed
				}
				jobs = append(jobs, j)
			}
			return to, jobs, nil
		}
	}
	return parcels
}

// ---- The Seestar

// seestarFile is a file that a Seestar made, and the folder where it keeps it.
type seestarFile struct {
	fileSize
	folder, object string
	light          bool
	taken          time.Time
}

// seestarWorks is the folder of its photos, in its own memory.
const seestarWorks = "MyWorks"

// seestarParcels makes one of each object. Those that are still in the Seestar
// are only copied: there are reports of one that could not save after deleting
// its files from a computer. So what was copied before is not offered again.
func seestarParcels(lib library, all []seestarFile) (parcels []parcel) {
	if len(all) == 0 {
		return nil
	}
	subs := filepath.Join(lib.Root, programSeestar, "Subs")
	there := filesUnder(subs)
	index := make(map[string]int)
	var jobs [][]copyJob
	// The lights go last: while they are in the source, the rest is offered again.
	sort.SliceStable(all, func(i, j int) bool { return !all[i].light && all[j].light })
	for _, f := range all {
		filed := there[fileKey{filepath.Base(f.Path), f.Size}]
		inside := strings.Contains(filepath.ToSlash(f.Path), "/"+seestarWorks+"/")
		if inside && filed != "" {
			continue
		}
		i, there := index[f.object]
		if !there {
			i = len(parcels)
			index[f.object] = i
			p := parcel{kind: programSeestar, what: "Seestar file", title: f.object, program: programSeestar, camera: programSeestar, total: func(string) string { return "" }}
			if inside {
				p.detail = "copied; they also stay in the Seestar"
			}
			parcels, jobs = append(parcels, p), append(jobs, nil)
		}
		to := filepath.Join(subs, f.folder)
		if filed != "" {
			to = filed
		}
		jobs[i] = append(jobs[i], copyJob{Src: f.Path, DestDir: to, Size: f.Size, Keep: inside})
		p := &parcels[i]
		p.count++
		p.size += f.Size
		if day := nightOf(f.taken); !f.taken.IsZero() && day.After(p.day) {
			p.day = day
		}
	}
	for i := range parcels {
		parcels[i].place = func(string, string) (string, []copyJob, error) {
			return jobs[i][len(jobs[i])-1].DestDir, jobs[i], nil
		}
	}
	return parcels
}
