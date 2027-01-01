package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image/jpeg"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The quick preview of each object in the window. It is made while the object
// is on screen, and kept in this computer, never in the library.

const (
	previewVersion   = "2" // changes when the same photos would give another picture
	minPreviewLights = 3
)

// Outlook is the quick preview that an object can have.
type Outlook struct {
	What    string // "RGB lights"
	Total   int
	Used    int
	Picture *Picture // nil if it is not made yet
}

// OutlookStep is a preview that is being made.
type OutlookStep struct {
	Object string
	Outlook
	Seen    int
	Done    bool
	Problem string
}

type outlookJob struct {
	lights []lightFrame
	what   string
	file   string // where it is kept
	key    string // which photos it was made from
}

// outlooks makes one preview at a time.
type outlooks struct {
	mu   sync.Mutex
	jobs map[string]outlookJob
	stop context.CancelFunc
	done chan struct{}
}

// outlookJob chooses the lights: those of the place and filter with most hours.
func (d *desk) outlookJob(o collected, root string) (outlookJob, bool) {
	best, filter, most := -1, "", 0.0
	for i, p := range o.Places {
		for name, seconds := range p.Time {
			if seconds > most || seconds == most && best == i && name < filter {
				best, filter, most = i, name, seconds
			}
		}
	}
	if best < 0 {
		return outlookJob{}, false
	}
	type group struct {
		night  time.Time
		filter string
	}
	flats := make(map[group][]string)
	shots := o.Places[best].Shots
	for _, s := range shots {
		if s.Flat {
			g := group{s.Night, strings.ToLower(s.Filter)}
			flats[g] = append(flats[g], s.Path)
		}
	}
	job := outlookJob{what: filterName(filter) + " lights"}
	if filter == "" {
		job.what = "lights"
	}
	sum := sha256.New()
	fmt.Fprintln(sum, previewVersion)
	for _, s := range shots {
		if !s.Flat && s.Filter == filter {
			l := lightFrame{s.Path, flats[group{s.Night, strings.ToLower(filter)}]}
			job.lights = append(job.lights, l)
			rel, _ := filepath.Rel(root, s.Path) // the letter of a drive changes
			fmt.Fprintln(sum, filepath.ToSlash(rel), len(l.Flats))
		}
	}
	job.key = hex.EncodeToString(sum.Sum(nil))
	name := sha256.Sum256([]byte(objectKey(o.Name)))
	if d.memory.path != "" {
		job.file = filepath.Join(filepath.Dir(d.memory.path), "previews", hex.EncodeToString(name[:8])+".preview")
	}
	return job, len(job.lights) >= minPreviewLights
}

// outlook prepares the preview of an object, with the one kept if it is of the
// same photos.
func (d *desk) outlook(o collected, root string, jobs map[string]outlookJob) *Outlook {
	job, ok := d.outlookJob(o, root)
	if !ok {
		return nil
	}
	jobs[o.Name] = job
	out := &Outlook{What: job.what, Total: len(job.lights)}
	if data, err := os.ReadFile(job.file); err == nil {
		first, picture, _ := bytes.Cut(data, []byte("\n"))
		var key string
		if n, _ := fmt.Sscan(string(first), &key, &out.Used); n == 2 && key == job.key {
			out.Picture = d.gallery.make(key+"-kept", picture)
		} else {
			out.Used = 0
		}
	}
	return out
}

// Preview starts the preview of an object and returns at once; onOutlook gets
// each better picture.
func (d *desk) Preview(object string) error {
	d.StopPreview()
	d.outlooks.mu.Lock()
	defer d.outlooks.mu.Unlock()
	job, ok := d.outlooks.jobs[object]
	if !ok {
		return errors.New("that object has no lights to preview")
	}
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	d.outlooks.stop, d.outlooks.done = stop, done
	go func() {
		defer close(done)
		d.makeOutlook(ctx, object, job)
	}()
	return nil
}

// StopPreview waits until no photo is open, so that the drive can be removed.
func (d *desk) StopPreview() {
	d.outlooks.mu.Lock()
	stop, done := d.outlooks.stop, d.outlooks.done
	d.outlooks.mu.Unlock()
	if stop != nil {
		stop()
		<-done
	}
}

func (d *desk) makeOutlook(ctx context.Context, object string, job outlookJob) {
	step := OutlookStep{Object: object, Outlook: Outlook{What: job.what, Total: len(job.lights)}}
	var last []byte
	err := stackLights(ctx, job.lights, func(s stacked) {
		var data bytes.Buffer
		if s.Picture != nil && jpeg.Encode(&data, s.Picture, &jpeg.Options{Quality: 90}) == nil {
			last = data.Bytes()
			step.Picture = d.gallery.make(fmt.Sprintf("%s-%d", job.key, s.Seen), last)
		}
		step.Used, step.Seen = s.Used, s.Seen
		d.onOutlook(step)
	})
	if ctx.Err() != nil {
		return
	}
	step.Done = true
	if err != nil {
		step.Problem = err.Error()
	} else {
		keepOutlook(job, step.Used, last)
	}
	d.onOutlook(step)
}

// keepOutlook saves it for the next time. Without it, it is only made again.
func keepOutlook(job outlookJob, used int, picture []byte) {
	if job.file == "" || os.MkdirAll(filepath.Dir(job.file), 0755) != nil {
		return
	}
	data := append(fmt.Appendf(nil, "%s %d\n", job.key, used), picture...)
	if os.WriteFile(job.file+".new", data, 0644) == nil {
		_ = os.Rename(job.file+".new", job.file) // never half written
	}
}

// make adds a picture that is not in a file.
func (g *gallery) make(id string, data []byte) *Picture {
	g.offer(nil)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.made[id] = data
	return &Picture{ID: id, Name: "Quick preview"}
}
