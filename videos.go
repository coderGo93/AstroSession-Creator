package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// Videos of planets, the Moon and the Sun. They have no lights, flats or
// nights to add up, so they only go to their folder, next to Objects:
// <program>/<camera>/Videos/<object>/<year>/<month>/<day>.

const (
	videosFolder     = "Videos"
	programSharpCap  = "SharpCap"
	programFireCapt  = "FireCapture"
	serHeaderLength  = 178
	ticksPerSecond   = 10_000_000
	ticksToUnixEpoch = 621_355_968_000_000_000 // from the year 1
)

type fileSize struct {
	Path string
	Size int64
}

// video is a recording and what was written beside it with the same name: its
// settings and its thumbnail.
type video struct {
	fileSize
	Beside                  []fileSize
	Program, Camera, Object string // "" when unknown
	Sure                    bool   // the object is of the solar system; if not, it is the name of its folder
	Taken                   time.Time
}

func isVideo(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ser", ".avi":
		return true
	}
	return false
}

func isBesideVideo(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".txt", ".jpg", ".jpeg", ".png":
		return true
	}
	return false
}

// foundFile is a file of the walk, before it is known what it is.
type foundFile struct {
	fileSize
	changed time.Time
}

// readVideos puts each video together with its files and finds what it is.
func readVideos(root string, files, others []foundFile, loc *time.Location) []video {
	byDir := make(map[string][]int)
	videos := make([]video, len(files))
	for i, f := range files {
		videos[i].fileSize = f.fileSize
		dir := filepath.Dir(f.Path)
		byDir[dir] = append(byDir[dir], i)
	}
	stem := func(path string) string {
		name := filepath.Base(path)
		return strings.TrimSuffix(name, filepath.Ext(name))
	}
	for _, f := range others {
		best, length := -1, 0
		for _, i := range byDir[filepath.Dir(f.Path)] {
			s := stem(files[i].Path)
			rest, same := strings.CutPrefix(filepath.Base(f.Path), s)
			if same && (strings.HasPrefix(rest, ".") || strings.HasPrefix(rest, "_")) && len(s) > length {
				best, length = i, len(s)
			}
		}
		if best >= 0 {
			videos[best].Beside = append(videos[best].Beside, f.fileSize)
		}
	}
	for i := range videos {
		videos[i].identify(root, files[i].changed, loc)
	}
	return videos
}

var (
	asiairVideo    = regexp.MustCompile(`^20\d{2}-\d{2}-\d{2}-\d{6}-.+-Bin\d`)
	settingsCamera = regexp.MustCompile(`^\s*\[([^\]]+)\]`)
	dateInName     = regexp.MustCompile(`\d{4}[-_]\d{2}[-_]\d{2}`)
)

func (v *video) identify(root string, changed time.Time, loc *time.Location) {
	settings := ""
	for _, f := range v.Beside {
		if strings.EqualFold(filepath.Ext(f.Path), ".txt") {
			settings = firstBytes(f.Path, 4096)
		}
	}
	if m := settingsCamera.FindStringSubmatch(settings); m != nil {
		v.Camera = strings.TrimSpace(m[1]) // ASIAIR and SharpCap begin with it
	}
	isSER := strings.EqualFold(filepath.Ext(v.Path), ".ser")
	switch {
	case asiairVideo.MatchString(filepath.Base(v.Path)):
		v.Program = programASIAIR
	case strings.Contains(settings, "FireCapture"):
		v.Program = programFireCapt
	case isSER || settings != "":
		v.Program = programSharpCap
	}
	var header time.Time
	if isSER {
		var camera string
		camera, header = readSER(v.Path, loc)
		if v.Camera == "" {
			v.Camera = camera
		}
	}
	v.Taken = changed.In(loc)
	if t, ok := timeFromName(filepath.Base(v.Path), loc); ok {
		v.Taken = t
	} else if year := header.Year(); year >= 2000 && !header.After(changed.Add(48*time.Hour)) {
		v.Taken = header
	}
	rel, err := filepath.Rel(filepath.Dir(root), v.Path)
	if err != nil {
		rel = filepath.Base(v.Path)
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	for i := len(parts) - 1; i >= 0; i-- {
		if name := solarName(parts[i]); name != "" {
			v.Object, v.Sure = name, true
			return
		}
	}
	// The name of a folder proves nothing, so it only helps the user to answer.
	for i := len(parts) - 2; i >= 1; i-- {
		switch key := folderKey(parts[i]); {
		case dateInName.MatchString(parts[i]), key == "video", key == "videos", key == "capture", key == "captures", key == "sharpcapcaptures":
		default:
			v.Object = safeFolderName(parts[i])
			return
		}
	}
}

func firstBytes(path string, most int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	data, _ := io.ReadAll(io.LimitReader(f, most))
	return string(data)
}

// readSER returns the camera and local time of the header of a SER file: 14
// letters, 7 numbers of 4 bytes, observer, camera and telescope of 40 bytes
// each, and the local and universal times.
func readSER(path string, loc *time.Location) (camera string, taken time.Time) {
	header := []byte(firstBytes(path, serHeaderLength))
	if len(header) < serHeaderLength {
		return "", taken
	}
	camera = strings.TrimSpace(string(bytes.TrimRight(header[82:122], "\x00 ")))
	if strings.ContainsFunc(camera, func(r rune) bool { return !unicode.IsPrint(r) }) {
		camera = ""
	}
	at := func(offset int) (time.Time, bool) {
		ticks := int64(binary.LittleEndian.Uint64(header[offset:])) - ticksToUnixEpoch
		return time.Unix(ticks/ticksPerSecond, 0).UTC(), ticks > 0
	}
	if t, ok := at(162); ok {
		return camera, time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, loc)
	}
	if t, ok := at(170); ok {
		return camera, t.In(loc)
	}
	return camera, time.Time{}
}

var solarNames = map[string]string{
	"mercury": "Mercury", "mercurio": "Mercury", "venus": "Venus", "mars": "Mars", "marte": "Mars",
	"jupiter": "Jupiter", "júpiter": "Jupiter", "jup": "Jupiter", "saturn": "Saturn", "saturno": "Saturn",
	"uranus": "Uranus", "urano": "Uranus", "neptune": "Neptune", "neptuno": "Neptune",
	"moon": "Moon", "luna": "Moon", "lunar": "Moon", "sun": "Sun", "sol": "Sun", "solar": "Sun",
}

// solarName finds the name of a planet, the Moon or the Sun among the words.
func solarName(text string) string {
	for _, word := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) }) {
		if name := solarNames[word]; name != "" {
			return name
		}
	}
	return ""
}

// videoDay is the date of its folder: the one of the evening, so that a night is
// not split at midnight. The Sun is recorded by day.
func videoDay(object string, taken time.Time) time.Time {
	if object == "Sun" {
		return time.Date(taken.Year(), taken.Month(), taken.Day(), 0, 0, 0, 0, taken.Location())
	}
	return nightOf(taken)
}

// videosDir finds or names the folder of an object. A camera is the same with
// or without "ZWO" and "Pro", if only one folder can be it.
func videosDir(lib library, program, camera, object string) (string, error) {
	base := lib.Root
	if !lib.Plain {
		programs, err := visibleFolders(lib.Root)
		if err != nil && !os.IsNotExist(err) {
			return "", err
		}
		here, same, like := "", make(map[string]bool), make(map[string]bool)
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
					same[c] = true
				} else if model := cameraModel(camera); model != "" && model == cameraModel(c) {
					like[c] = true
				}
			}
		}
		name := cameraFolder(camera)
		switch {
		case here != "":
			name = here
		case len(same) > 0:
		case len(like) == 1:
			for c := range like {
				name = c
			}
		}
		base = filepath.Join(lib.Root, program, name)
	}
	base = filepath.Join(base, videosFolder)
	names, err := visibleFolders(base)
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	for _, name := range names {
		if folderKey(name) == folderKey(object) || solarName(name) != "" && solarName(name) == solarName(object) {
			return filepath.Join(base, name), nil
		}
	}
	return filepath.Join(base, object), nil
}

// isFiledVideo reports whether a video is already in its place.
func isFiledVideo(lib library, path string) bool {
	rel, err := filepath.Rel(realPath(lib.Root), realPath(path))
	if err != nil {
		return false
	}
	parts, at := strings.Split(filepath.ToSlash(rel), "/"), 2
	if lib.Plain {
		at = 0
	}
	return parts[0] != ".." && len(parts) > at && parts[at] == videosFolder
}

// ---- In the window

// videoSet is what was recorded of an object in a night with a camera.
type videoSet struct {
	program, camera, object string
	sure                    bool
	day                     time.Time
	videos                  []video
}

// VideoRow is a line of the review.
type VideoRow struct {
	Object, Camera, Program string
	Sure                    bool // if not, Object is its folder and the user says what it is
	When, Size              string
	Count                   int
}

// ChosenVideos is a line that was accepted, with what was written in it.
type ChosenVideos struct {
	N              int
	Object, Camera string
}

// groupVideos makes the lines. unknown counts the videos of other programs.
func groupVideos(all []video) (sets []videoSet, unknown int) {
	index := make(map[string]int)
	for _, v := range all {
		if v.Program == "" {
			unknown++
			continue
		}
		day := videoDay(v.Object, v.Taken)
		key := strings.Join([]string{v.Program, v.Camera, v.Object, day.Format(time.DateOnly)}, "\x00")
		i, there := index[key]
		if !there {
			i = len(sets)
			index[key] = i
			sets = append(sets, videoSet{v.Program, v.Camera, v.Object, v.Sure, day, nil})
		}
		sets[i].videos = append(sets[i].videos, v)
	}
	sort.SliceStable(sets, func(i, j int) bool {
		if !sets[i].day.Equal(sets[j].day) {
			return sets[i].day.After(sets[j].day)
		}
		return sets[i].object < sets[j].object
	})
	return sets, unknown
}

func (s videoSet) row() VideoRow {
	var size int64
	for _, v := range s.videos {
		size += v.Size
	}
	return VideoRow{Object: s.object, Camera: cameraFolder(s.camera), Program: programName(s.program), Sure: s.sure,
		When: s.day.Format("2 January 2006"), Size: formatSize(size), Count: len(s.videos)}
}

// videoMove is an accepted line, ready to be moved.
type videoMove struct {
	n          int
	title, dir string // dir is the folder of the object
	jobs       []copyJob
}

func (d *desk) videoMoves(chosen []ChosenVideos) ([]videoMove, error) {
	var moves []videoMove
	used := make(map[int]bool)
	for _, c := range chosen {
		if c.N < 0 || c.N >= len(d.videos) || used[c.N] {
			return nil, errors.New("those videos are not in the review")
		}
		used[c.N] = true
		set := d.videos[c.N]
		object, camera := set.object, set.camera
		if !set.sure {
			if object = solarName(c.Object); object == "" {
				object = safeFolderName(c.Object)
			}
		}
		if cameraFolder(camera) == "" {
			camera = cameraFolder(c.Camera)
		}
		if object == "" || camera == "" {
			return nil, errors.New("write what is in the videos, and the camera")
		}
		dir, err := videosDir(d.lib, set.program, camera, object)
		if err != nil {
			return nil, err
		}
		move := videoMove{n: c.N, title: filepath.Base(dir), dir: dir}
		for _, v := range set.videos {
			// A name that was just written may change the day.
			day := videoDay(object, v.Taken)
			to := filepath.Join(dir, day.Format("2006"), day.Format("January"), day.Format("02"))
			// The video goes last: while it is in the source, it is offered again.
			for _, f := range append(append([]fileSize{}, v.Beside...), v.fileSize) {
				move.jobs = append(move.jobs, copyJob{Src: f.Path, DestDir: to, Size: f.Size})
			}
		}
		moves = append(moves, move)
	}
	return moves, nil
}

// carryVideos does what was accepted, as carryOut does with a session.
func carryVideos(root string, m videoMove) (done bool) {
	defer stayAwake()()
	for _, j := range m.jobs {
		if err := os.MkdirAll(j.DestDir, 0755); err != nil {
			showError("Could not create the folders, so nothing was moved: %v", err)
			return false
		}
	}
	return moveFiles(root, m.jobs)
}

// KeptVideos are the videos of an object in the collection.
type KeptVideos struct {
	Name, With, Size, Folder string
	Count, Days              int
}

func countVideos(dir string) (count, days int, size int64, last time.Time) {
	in := make(map[string]bool)
	_ = walkFiles(dir, func(path string, info os.FileInfo) {
		if !isVideo(path) {
			return
		}
		count++
		size += info.Size()
		in[filepath.Dir(path)] = true
		if info.ModTime().After(last) {
			last = info.ModTime()
		}
	})
	return count, len(in), size, last
}

// readKeptVideos lists the videos of the library. It only reads.
func readKeptVideos(lib library) (all []KeptVideos, last time.Time) {
	pattern := filepath.Join("*", "*", videosFolder, "*")
	if lib.Plain {
		pattern = filepath.Join(videosFolder, "*")
	}
	dirs := foldersLike(lib.Root, pattern)
	for _, dir := range dirs {
		count, days, size, newest := countVideos(dir)
		if count == 0 {
			continue
		}
		if newest.After(last) {
			last = newest
		}
		with := ""
		if !lib.Plain {
			camera := filepath.Dir(filepath.Dir(dir))
			with = fmt.Sprintf("%s, %s", programName(filepath.Base(filepath.Dir(camera))), filepath.Base(camera))
		}
		all = append(all, KeptVideos{Name: filepath.Base(dir), With: with, Size: formatSize(size), Folder: dir, Count: count, Days: days})
	}
	return all, last
}

// foldersLike lists the folders under root at a pattern of names and "*".
func foldersLike(root, pattern string) []string {
	dirs := []string{root}
	for _, part := range strings.Split(filepath.ToSlash(pattern), "/") {
		var next []string
		for _, dir := range dirs {
			names, err := visibleFolders(dir)
			if err != nil {
				continue
			}
			for _, name := range names {
				if part == "*" || part == name {
					next = append(next, filepath.Join(dir, name))
				}
			}
		}
		dirs = next
	}
	return dirs
}

// findSharpCap returns the folder that SharpCap makes on the desktop.
func findSharpCap() (dirs []string) {
	for _, name := range []string{"USERPROFILE", "OneDrive"} { // only on Windows, like SharpCap
		if home := os.Getenv(name); home != "" {
			if dir := filepath.Join(home, "Desktop", "SharpCap Captures"); isFolder(dir) {
				dirs = append(dirs, dir)
			}
		}
	}
	return dirs
}
