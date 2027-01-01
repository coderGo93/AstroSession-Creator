package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The Seestar keeps each object in a folder, with all its nights together:
// Subs/<object>_sub has the photos and Subs/<object>, the picture it made.
// They are part of the collection. What comes from a Seestar goes there as it is,
// and nothing else does.

const programSeestar = "Seestar"

// collectionPlaces are those with objects, and the Seestar.
func (l library) collectionPlaces() ([]place, error) {
	places, err := l.places()
	if dir := filepath.Join(l.Root, programSeestar, "Subs"); err == nil && !l.Plain && isFolder(dir) {
		places = append(places, place{Program: programSeestar, Dir: dir})
	}
	return places, err
}

var seestarFolder = regexp.MustCompile(`^(.+?)(_sub\d*|_\d+)?$`)

// seestarObject is what the Seestar has of an object.
type seestarObject struct {
	name  string
	seen  map[string]bool // names of the lights
	total placeTotal
}

// readSeestar reads the photos of a Subs folder.
func readSeestar(p place, loc *time.Location, progress func(), unreadable func()) ([]*seestarObject, error) {
	names, err := visibleFolders(p.Dir)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]*seestarObject)
	var all []*seestarObject
	for _, folder := range names {
		name := seestarFolder.FindStringSubmatch(folder)[1]
		if strings.HasPrefix(name, "Solar") || strings.HasPrefix(name, "Lunar") || strings.HasPrefix(name, "Scenery") {
			continue // videos and pictures, without hours
		}
		dir := filepath.Join(p.Dir, folder)
		o := byName[name]
		if o == nil {
			o = &seestarObject{name, make(map[string]bool), placeTotal{Place: p.String(), Time: make(exposures), Extra: make(map[time.Time]nightExtra)}}
			byName[name] = o
			all = append(all, o)
		}
		o.total.Pictures = append(o.total.Pictures, dir)
		err := walkPhotos(dir, func(path string, info os.FileInfo, header map[string]string, err error) {
			if !isFITS(path) || !strings.HasPrefix(filepath.Base(path), "Light_") {
				return // what was made from them
			}
			inside := filepath.Base(filepath.Dir(path))
			progress()
			if err != nil {
				unreadable()
				return
			}
			taken := takenAt(header, path, loc)
			if taken.IsZero() {
				unreadable()
				return
			}
			night := nightOf(taken)
			extra := o.total.Extra[night]
			if extra.Dir == "" {
				extra.Dir = dir
			}
			if strings.EqualFold(inside, "Rejected") {
				extra.Rejected = append(extra.Rejected, path)
				o.total.Extra[night] = extra
				return
			}
			// Copies of the same photo in two folders are one: the name has
			// the object and the second it was taken.
			if o.seen[filepath.Base(path)] {
				return
			}
			o.seen[filepath.Base(path)] = true
			o.total.Extra[night] = extra
			if o.total.Dir == "" {
				o.total.Dir = dir
			}
			how := settingsFrom(header)
			how.Mount, how.Program = "", "" // the name of that unit, and its own
			o.total.Shots = append(o.total.Shots, shot{path, night, taken, false, header["FILTER"], how, info.Size()})
			o.total.Lights++
			o.total.Time[header["FILTER"]] += how.Exposure
		})
		if err != nil {
			return nil, err
		}
	}
	for _, o := range all { // set aside in one folder and kept in another
		for night, extra := range o.total.Extra {
			extra.Rejected = slices.DeleteFunc(extra.Rejected, func(path string) bool {
				name := filepath.Base(path)
				again := o.seen[name]
				o.seen[name] = true
				return again
			})
			o.total.Extra[night] = extra
		}
	}
	return all, nil
}

func isSeestarWorks(dir string) bool { return strings.EqualFold(filepath.Base(dir), seestarWorks) }

var (
	seestarEnding = regexp.MustCompile(`(?i)_(sub\d*|\d+|videos?|photos?)$`)
	// The Sun, the Moon and the scenery have no FITS that says who made them.
	seestarMedia = regexp.MustCompile(`(?i)_(video|photo)s?$`)
	seestarClip  = regexp.MustCompile(`^20\d{2}-\d{2}-\d{2}-\d{6}-`)
)

// pickSeestar finds all that a Seestar made, from the photos that say it: what is
// in their folders, and in those of the same object. The others are returned.
func pickSeestar(photos []capture, videos, others []foundFile, loc *time.Location) (found []seestarFile, restVideos, restOthers []foundFile) {
	beside := make(map[string]string) // folder, as its object, to the name of the object
	key := func(dir string) string {
		return filepath.Join(filepath.Dir(dir), folderKey(seestarEnding.ReplaceAllString(filepath.Base(dir), "")))
	}
	for _, c := range photos {
		dir := filepath.Dir(c.Path)
		f := seestarFile{fileSize: fileSize{c.Path, c.Size}, folder: filepath.Base(dir), light: strings.HasPrefix(filepath.Base(c.Path), "Light_"), taken: c.Taken}
		f.object = seestarEnding.ReplaceAllString(f.folder, "")
		// Photos that were put in another folder go by what they say.
		if object := safeFolderName(c.Object); object != "" && !strings.HasPrefix(folderKey(f.object), folderKey(object)) {
			if f.folder, f.object = object, object; f.light {
				f.folder += "_sub"
			}
		} else {
			beside[key(dir)] = f.object
		}
		found = append(found, f)
	}
	pick := func(files []foundFile) (rest []foundFile) {
		for _, file := range files {
			dir := filepath.Dir(file.Path)
			folder := filepath.Base(dir)
			object, ours := beside[key(dir)]
			if !ours && seestarMedia.MatchString(folder) && seestarClip.MatchString(filepath.Base(file.Path)) {
				object, ours = seestarEnding.ReplaceAllString(folder, ""), true
			}
			if !ours {
				rest = append(rest, file)
				continue
			}
			taken, _ := timeFromName(filepath.Base(file.Path), loc)
			found = append(found, seestarFile{fileSize: file.fileSize, folder: folder, object: object, taken: taken})
		}
		return rest
	}
	restVideos, restOthers = pick(videos), pick(others)
	return found, restVideos, restOthers
}
