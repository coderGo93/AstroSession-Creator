package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Photo is one of the photos of a night, to look at it in the window.
type Photo struct {
	ID, Name, Path, Kind, Time, How string
	taken                           int64
}

const kindRejected = "Rejected"

// Photos lists the photos of a night folder of the collection: lights, those
// set aside, and flats. It only reads their headers.
func (d *desk) Photos(night string) ([]Photo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lib.Root == "" || !contains(d.lib.Root, night) {
		return nil, errors.New("that folder is not in the library")
	}
	objects := night
	for range 4 { // <object>/<year>/<month>/<night>
		objects = filepath.Dir(objects)
	}
	rel, err := filepath.Rel(objects, night)
	if err != nil {
		return nil, err
	}
	photos := []Photo{}
	var pictures []picture
	// The folder of the rejected ones may be written in another way.
	rejected := ""
	name, inside, _ := strings.Cut(rel, string(filepath.Separator))
	if names, err := visibleFolders(filepath.Join(objects, "Rejected")); err == nil {
		for _, n := range names {
			if dir := filepath.Join(objects, "Rejected", n, inside, kindLight); objectKey(n) == objectKey(name) && isFolder(dir) {
				rejected = dir
			}
		}
	}
	for _, group := range []struct{ kind, dir string }{
		{kindLight, filepath.Join(night, kindLight)},
		{kindRejected, rejected},
		{kindFlat, filepath.Join(night, kindFlat)},
	} {
		if !isFolder(group.dir) {
			continue
		}
		first := len(photos)
		err := walkPhotos(group.dir, func(path string, info os.FileInfo, header map[string]string, err error) {
			if !isFITS(path) {
				return
			}
			pic := newPicture(path, info)
			p := Photo{ID: pic.ID, Name: pic.Name, Path: path, Kind: group.kind}
			if err == nil {
				how := settingsFrom(header)
				p.How = filterName(header["FILTER"]) + " " + formatSeconds(how.Exposure)
				if t := takenAt(header, path, d.now().Location()); !t.IsZero() {
					p.Time, p.taken = t.Format("15:04"), t.UnixNano()
				}
			}
			photos = append(photos, p)
			pictures = append(pictures, pic)
		})
		if err != nil {
			return nil, err
		}
		group := photos[first:]
		sort.SliceStable(group, func(i, j int) bool { return group[i].taken < group[j].taken })
	}
	d.gallery.offer(pictures)
	return photos, nil
}
