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
// They are part of the collection, but nothing is transferred there.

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
		err := walkPhotos(dir, func(path string, _ os.FileInfo, header map[string]string, err error) {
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
			how.Mount = "" // the name of that unit
			o.total.Shots = append(o.total.Shots, shot{path, night, taken, false, header["FILTER"], how, 0})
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
