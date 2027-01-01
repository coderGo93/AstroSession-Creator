package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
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

// isPhoneVideo is for the format of the Seestar, which no camera program uses.
func isPhoneVideo(path string) bool { return strings.EqualFold(filepath.Ext(path), ".mp4") }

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

// videosDir finds or names the folder of an object.
func videosDir(lib library, program, camera, object string) (string, error) {
	base, err := cameraBase(lib, program, camera)
	if err != nil {
		return "", err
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

// KeptVideos are the videos of an object in the collection.
type KeptVideos struct {
	Name, With, Size, Folder string
	Count, Days              int
	Pictures                 []Picture // the thumbnails that came with them
}

// keptVideos is what a folder has.
type keptVideos struct {
	count, days int
	size        int64
	last        time.Time
	thumbnails  []picture
}

func countVideos(dir string) (k keptVideos) {
	in := make(map[string]bool)
	_ = walkFiles(dir, func(path string, info os.FileInfo) {
		if strings.HasSuffix(path, "_thn.jpg") {
			k.thumbnails = append(k.thumbnails, newPicture(path, info))
		}
		if !isVideo(path) && !isPhoneVideo(path) {
			return
		}
		k.count++
		k.size += info.Size()
		in[filepath.Dir(path)] = true
		if info.ModTime().After(k.last) {
			k.last = info.ModTime()
		}
	})
	k.days = len(in)
	return k
}

// readKeptVideos lists the videos of the library. It only reads.
func readKeptVideos(lib library, offer func([]picture)) (all []KeptVideos, last time.Time) {
	pattern := filepath.Join("*", "*", videosFolder, "*")
	if lib.Plain {
		pattern = filepath.Join(videosFolder, "*")
	}
	dirs := foldersLike(lib.Root, pattern)
	if !lib.Plain {
		for _, dir := range foldersLike(lib.Root, filepath.Join(programSeestar, "Subs", "*")) {
			if strings.HasSuffix(dir, "_video") {
				dirs = append(dirs, dir)
			}
		}
	}
	for _, dir := range dirs {
		k := countVideos(dir)
		if k.count == 0 {
			continue
		}
		if k.last.After(last) {
			last = k.last
		}
		offer(k.thumbnails)
		one := KeptVideos{Name: filepath.Base(dir), Size: formatSize(k.size), Folder: dir, Count: k.count, Days: k.days}
		for _, p := range k.thumbnails {
			one.Pictures = append(one.Pictures, Picture(p))
		}
		if object, isSeestar := strings.CutSuffix(one.Name, "_video"); isSeestar {
			one.Name, one.With = object, programSeestar
			if name := solarName(object); name != "" {
				one.Name = name
			}
		} else if !lib.Plain {
			camera := filepath.Dir(filepath.Dir(dir))
			one.With = fmt.Sprintf("%s, %s", programName(filepath.Base(filepath.Dir(camera))), filepath.Base(camera))
		}
		all = append(all, one)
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
