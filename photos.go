package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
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
	if _, date, several := strings.Cut(night, "|"); several && len(date) == len("2006-01-02") {
		return d.seestarPhotos(night)
	}
	if err := d.inLibrary(night); err != nil {
		return nil, err
	}
	d.files.RLock()
	defer d.files.RUnlock()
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

// seestarPhotos lists a night of a folder that has several.
func (d *desk) seestarPhotos(night string) ([]Photo, error) {
	d.nightsMu.Lock()
	job, ok := d.nightJobs[night]
	d.nightsMu.Unlock()
	if !ok {
		return nil, errors.New("that night is not in the collection")
	}
	photos := []Photo{}
	var pictures []picture
	add := func(kind, path, how string, taken time.Time) {
		info, err := os.Stat(path)
		if err != nil {
			return
		}
		pic := newPicture(path, info)
		p := Photo{ID: pic.ID, Name: pic.Name, Path: path, Kind: kind, How: how, taken: taken.UnixNano()}
		if !taken.IsZero() {
			p.Time = taken.Format("15:04")
		}
		photos, pictures = append(photos, p), append(pictures, pic)
	}
	for _, s := range job.lights {
		add(kindLight, s.Path, filterName(s.Filter)+" "+formatSeconds(s.How.Exposure), s.Taken)
	}
	for _, path := range job.rejected {
		taken, _ := timeFromName(filepath.Base(path), d.now().Location())
		add(kindRejected, path, "", taken)
	}
	sort.SliceStable(photos, func(i, j int) bool {
		if photos[i].Kind != photos[j].Kind {
			return photos[i].Kind == kindLight
		}
		return photos[i].taken < photos[j].taken
	})
	d.gallery.offer(pictures)
	return photos, nil
}
