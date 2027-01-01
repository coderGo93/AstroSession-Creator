package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// How a night of the collection went. It is found while the night is on
// screen, and the measures are kept in this computer.

const (
	judgeVersion = "1" // changes when the same photo would give other measures
	minToCompare = 8   // photos alike; with fewer there is no normal one
)

// Judged is a light of a night.
type Judged struct {
	ID     string
	Time   string
	At     float64 // in the night, from 0 to 1
	Width  float64
	Stars  float64 // compared with the usual in the night, which is 1
	Guide  float64 // arc seconds; 0 when unknown
	Doubt  string  // why to look at it, or ""
	useful float64 // seconds
}

// Moment is something that happened in the night.
type Moment struct {
	At   float64
	Text string
}

// NightReport is how a night went, or how much is read so far.
type NightReport struct {
	Night       string
	Seen, Total int
	Done        bool
	Problem     string
	Photos      []Judged
	Moments     []Moment
	From, To    string
	Hours       string
	Useful      string // without the doubtful ones
	Doubtful    int
	Guide       string
	Compared    bool     // there were enough photos
	Notes       []string // what its logs say that went wrong
}

// nightJob is a night that can be looked at.
type nightJob struct {
	dir      string
	lights   []shot
	flats    []shot
	rejected []string
}

// task is something long that runs behind, one at a time.
type task struct {
	mu   sync.Mutex
	stop context.CancelFunc
	done chan struct{}
}

// halt waits until it ends, so that no photo is open.
func (t *task) halt() {
	t.mu.Lock()
	stop, done := t.stop, t.done
	t.mu.Unlock()
	if stop != nil {
		stop()
		<-done
	}
}

func (t *task) start(work func(ctx context.Context)) {
	t.halt()
	t.mu.Lock()
	defer t.mu.Unlock()
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	t.stop, t.done = stop, done
	go func() { defer close(done); defer stop(); work(ctx) }()
}

// StopReading ends what is read behind, so that the drive can be removed.
func (d *desk) StopReading() {
	d.StopPreview()
	d.judging.halt()
}

// Judge starts looking at a night and returns at once; onNight gets the result.
func (d *desk) Judge(night string) error {
	d.nightsMu.Lock()
	job, ok := d.nightJobs[night]
	d.nightsMu.Unlock()
	if !ok || len(job.lights) == 0 {
		return errors.New("that night has no lights")
	}
	d.judging.start(func(ctx context.Context) { d.judge(ctx, night, job) })
	return nil
}

func (d *desk) judge(ctx context.Context, night string, job nightJob) {
	d.files.RLock() // not while a transfer moves them
	defer d.files.RUnlock()
	kept := d.openMeasures(job.dir)
	defer kept.save()
	report := NightReport{Night: night, Total: len(job.lights)}
	found := make([]quality, len(job.lights))
	good := make([]bool, len(job.lights))
	var mu sync.Mutex
	var workers sync.WaitGroup
	next := make(chan int)
	for range min(max(runtime.NumCPU()/2, 2), 6) {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for i := range next {
				q, err := kept.measure(job.lights[i].Path)
				mu.Lock()
				found[i], good[i] = q, err == nil
				report.Seen++
				if ctx.Err() == nil && report.Seen%5 == 0 && report.Seen < report.Total {
					d.onNight(report)
				}
				mu.Unlock()
			}
		}()
	}
send:
	for i := range job.lights {
		select {
		case next <- i:
		case <-ctx.Done():
			break send
		}
	}
	close(next)
	workers.Wait()
	if ctx.Err() != nil {
		return
	}
	d.onNight(finishNight(report, job, found, good, d.now().Location()))
}

// finishNight compares the photos and adds what the logs say.
func finishNight(report NightReport, job nightJob, found []quality, good []bool, loc *time.Location) NightReport {
	report.Done = true
	doubts, stars, compared := judgeAll(job.lights, found, good)
	report.Compared = compared
	total, useful := 0.0, 0.0
	var from, to time.Time
	end := func(s shot) time.Time { return s.Taken.Add(time.Duration(s.How.Exposure * float64(time.Second))) }
	for i, s := range job.lights {
		total += s.How.Exposure
		if doubts[i] == "" {
			useful += s.How.Exposure
		} else {
			report.Doubtful++
		}
		if s.Taken.IsZero() {
			continue
		}
		if from.IsZero() || s.Taken.Before(from) {
			from = s.Taken
		}
		if e := end(s); e.After(to) {
			to = e
		}
	}
	report.Hours, report.Useful = formatHours(total), formatHours(useful)
	steps, events := readLogs(filepath.Join(job.dir, "Logs"), loc)
	if len(job.lights) > 0 {
		report.Notes = logNotes(filepath.Join(job.dir, "Logs"), job.lights[0].Night)
	}
	span := to.Sub(from).Seconds()
	at := func(t time.Time) float64 { return t.Sub(from).Seconds() / max(span, 1) }
	guided, seconds := 0.0, 0.0
	for i, s := range job.lights {
		if s.Taken.IsZero() {
			continue
		}
		info, err := os.Stat(s.Path)
		if err != nil {
			continue
		}
		p := Judged{ID: newPicture(s.Path, info).ID, Time: s.Taken.Format("15:04"), At: at(s.Taken), Width: s.How.Exposure / max(span, 1), Stars: stars[i], Doubt: doubts[i]}
		p.Guide = math.Round(guideError(steps, s.Taken, end(s))*100) / 100
		if p.Guide > 0 {
			guided, seconds = guided+p.Guide*p.Guide*s.How.Exposure, seconds+s.How.Exposure
		}
		report.Photos = append(report.Photos, p)
	}
	slices.SortStableFunc(report.Photos, func(a, b Judged) int { return int(math.Copysign(1, a.At-b.At)) })
	if seconds > 0 {
		report.Guide = fmt.Sprintf("%.2f″", math.Sqrt(guided/seconds))
	}
	if !from.IsZero() {
		report.From, report.To = from.Format("15:04"), to.Format("15:04")
	}
	for _, e := range events {
		if !e.When.Before(from) && !e.When.After(to) {
			report.Moments = append(report.Moments, Moment{at(e.When), e.When.Format("15:04") + " " + e.What})
		}
	}
	return report
}

// judgeAll compares each photo with those of the same night, filter and
// exposure. The limits come from real nights of an ASIAIR. What they find is
// together, at the beginning or the end of the night, so they are not chance.
func judgeAll(lights []shot, found []quality, good []bool) (doubts []string, stars []float64, compared bool) {
	doubts, stars = make([]string, len(lights)), make([]float64, len(lights))
	type like struct {
		filter   string
		exposure float64
	}
	groups := make(map[like][]int)
	for i, s := range lights {
		if !good[i] {
			continue // other formats are not judged
		}
		g := like{strings.ToLower(s.Filter), s.How.Exposure}
		groups[g] = append(groups[g], i)
	}
	for _, group := range groups {
		if len(group) < minToCompare {
			continue
		}
		usual := func(of func(quality) float64) float64 {
			var all []float64
			for _, i := range group {
				if found[i].Stars > 0 {
					all = append(all, of(found[i]))
				}
			}
			if len(all) == 0 {
				return 0
			}
			return median(all)
		}
		many := usual(func(q quality) float64 { return float64(q.Stars) })
		sky := usual(func(q quality) float64 { return q.Sky })
		size := usual(func(q quality) float64 { return q.Size })
		long := usual(func(q quality) float64 { return q.Long })
		// With small stars, as in a Seestar, their shape changes by chance.
		// That chance is seen from one photo to the next, where a bad hour does
		// not count: three deviations are 3.1 times the usual change.
		slices.SortStableFunc(group, func(a, b int) int { return lights[a].Taken.Compare(lights[b].Taken) })
		change := func(of func(quality) float64) float64 {
			var all []float64
			for at := 1; at < len(group); at++ {
				if a, b := found[group[at-1]], found[group[at]]; a.Stars > 0 && b.Stars > 0 {
					all = append(all, math.Abs(of(b)-of(a)))
				}
			}
			if len(all) == 0 {
				return 0
			}
			return median(all)
		}
		tooLong := max(.15, 3.1*change(func(q quality) float64 { return q.Long }))
		tooLarge := max(.2*size, 3.1*change(func(q quality) float64 { return q.Size }))
		if many < minMatches {
			continue // too few to compare
		}
		compared = true
		for _, i := range group {
			q := found[i]
			stars[i] = math.Round(float64(q.Stars)/many*100) / 100
			switch {
			case stars[i] < .6 && q.Sky > 1.1*sky:
				doubts[i] = "Few stars and a bright sky"
			case stars[i] < .6:
				doubts[i] = "Few stars"
			case q.Sky > 1.5*sky:
				doubts[i] = "Bright sky"
			case q.Long > long+tooLong:
				doubts[i] = "Long stars"
			case q.Size > size+tooLarge:
				doubts[i] = "Large stars"
			}
		}
	}
	return doubts, stars, compared
}

// measures are those already made of a folder.
type measures struct {
	mu      sync.Mutex
	file    string
	dir     string
	Version string
	Photos  map[string]quality
	changed bool
}

func (d *desk) openMeasures(dir string) *measures {
	m := &measures{dir: dir}
	if d.memory.path != "" {
		rel, err := filepath.Rel(d.shelf.Load().Root, dir) // the letter of a drive changes
		if err != nil {
			rel = dir
		}
		name := sha256.Sum256([]byte(filepath.ToSlash(rel)))
		m.file = filepath.Join(filepath.Dir(d.memory.path), "previews", hex.EncodeToString(name[:8])+".night")
		if data, err := os.ReadFile(m.file); err == nil && (json.Unmarshal(data, m) != nil || m.Version != judgeVersion) {
			m.Photos = nil
		}
	}
	if m.Photos == nil {
		m.Photos = make(map[string]quality)
	}
	m.Version = judgeVersion
	return m
}

func (m *measures) measure(path string) (quality, error) {
	info, err := os.Stat(path)
	if err != nil {
		return quality{}, err
	}
	key := fmt.Sprintf("%s %d %d", filepath.Base(path), info.Size(), info.ModTime().Unix())
	m.mu.Lock()
	q, ok := m.Photos[key]
	m.mu.Unlock()
	if ok {
		return q, nil
	}
	if q, err = measure(path); err != nil {
		return q, err
	}
	m.mu.Lock()
	m.Photos[key], m.changed = q, true
	m.mu.Unlock()
	return q, nil
}

// save keeps them for the next time, also if it was stopped in the middle.
func (m *measures) save() {
	if m.file == "" || !m.changed {
		return
	}
	if data, err := json.Marshal(m); err == nil {
		_ = writeWhole(m.file, data)
	}
}

// writeWhole never leaves half a file. Only for files of this program.
func writeWhole(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(path+".new", data, 0644); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}
