package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	kindLight = "Lights"
	kindFlat  = "Flats"
	kindOther = "Other" // darks, bias, snapshots: reported, never copied
)

// capture is one FITS file with what matters to file it.
type capture struct {
	Path    string
	Size    int64
	Kind    string
	Object  string
	Filter  string
	Camera  string
	Program string    // library name of the capture program, "" when unknown
	Taken   time.Time // zero when unknown
	How     settings
	Night   time.Time // zero when unknown

	Exposure    float64 // seconds, 0 when unknown
	Calibration string  // bias or darks, if the header says so
	Guessed     bool    // the header has no type; Kind comes from the folder or name
	Conflict    bool    // the header says one type and the folder or name another
}

type scanResult struct {
	Captures   []capture
	Unreadable []string // FITS files whose header could not be read
	Ignored    int      // other files
	Videos     []video
	Seestar    []seestarFile
	Foreign    int // of those, photos in formats that N.I.N.A. can also write
}

// scanCaptures walks the whole folder and reads every FITS header. A file may
// be given instead of a folder.
func scanCaptures(root string, loc *time.Location, progress func(files int)) (scanResult, error) {
	var res scanResult
	var videos, others []foundFile
	var seestar []capture
	err := walkPhotos(root, func(path string, info os.FileInfo, header map[string]string, err error) {
		if !isFITS(path) {
			file := foundFile{fileSize{path, info.Size()}, info.ModTime()}
			if isVideo(path) {
				videos = append(videos, file)
				return
			}
			if isBesideVideo(path) || isPhoneVideo(path) {
				others = append(others, file)
			}
			res.Ignored++
			if isForeign(path) {
				res.Foreign++
			}
			return
		}
		if err != nil {
			res.Unreadable = append(res.Unreadable, path)
			return
		}
		progress(len(res.Captures) + len(seestar) + 1)
		c := newCapture(root, path, info.Size(), header, loc)
		if c.Program == programSeestar {
			seestar = append(seestar, c)
			return
		}
		res.Captures = append(res.Captures, c)
	})
	res.Seestar, videos, others = pickSeestar(seestar, videos, others, loc)
	res.Ignored -= len(res.Seestar) - len(seestar)
	res.Videos = readVideos(root, videos, others, loc)
	for _, v := range res.Videos {
		res.Ignored -= len(v.Beside)
	}
	return res, err
}

func isFITS(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".fit", ".fits", ".fts":
		return true
	}
	return false
}

// foreignAdvice is for photos that would be left behind without noticing.
const foreignAdvice = "XISF, TIFF or compressed FITS, which are not read, so they stay where they are. To use this program, set N.I.N.A. to save FITS without compression"

func isForeign(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".xisf", ".fz", ".tif", ".tiff":
		return true
	}
	return false
}

// walkFiles visits every regular, non-hidden file under root.
func walkFiles(root string, visit func(path string, info os.FileInfo)) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path != root && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			visit(path, info)
		}
		return nil
	})
}

// headerReaders is how many headers are read at once: waiting for the drive is
// what takes the time.
const headerReaders = 8

// walkPhotos is walkFiles with the header of each FITS file, or why it could
// not be read. The headers are read ahead, several at once, but visit is called
// for one file at a time and in the order of walkFiles.
func walkPhotos(root string, visit func(path string, info os.FileInfo, header map[string]string, err error)) error {
	type file struct {
		path   string
		info   os.FileInfo
		header map[string]string
		err    error
		ready  chan struct{}
	}
	ahead, work := make(chan *file, 8*headerReaders), make(chan *file)
	for range headerReaders {
		go func() {
			for f := range work {
				f.header, f.err = readFITSHeader(f.path)
				close(f.ready)
			}
		}()
	}
	var walkErr error // read only after ahead is closed
	go func() {
		defer close(ahead)
		defer close(work)
		walkErr = walkFiles(root, func(path string, info os.FileInfo) {
			f := &file{path: path, info: info, ready: make(chan struct{})}
			ahead <- f
			if isFITS(path) {
				work <- f
			} else {
				close(f.ready)
			}
		})
	}()
	for f := range ahead {
		<-f.ready
		visit(f.path, f.info, f.header, f.err)
	}
	return walkErr
}

func newCapture(root, path string, size int64, header map[string]string, loc *time.Location) capture {
	c := capture{
		Path:    path,
		Size:    size,
		Object:  header["OBJECT"],
		Filter:  header["FILTER"],
		Camera:  header["INSTRUME"],
		Program: programFromHeader(header),
	}
	c.Exposure = exposureTime(header)
	c.How = settingsFrom(header)
	rel, err := filepath.Rel(filepath.Dir(root), path)
	if err != nil {
		rel = filepath.Base(path)
	}
	hint := kindFromPath(rel)
	c.Kind = kindFromHeader(header["IMAGETYP"])
	switch {
	case c.Kind == "":
		c.Kind, c.Guessed = hint, hint != ""
		if hint == "" {
			c.Kind = kindOther
		}
	case c.Kind != kindOther:
		c.Conflict = hint != "" && hint != c.Kind
	}
	if hint != kindLight && hint != kindFlat {
		c.Calibration = calibrationFrom(header["IMAGETYP"])
	}
	if t, ok := captureTime(header, filepath.Base(path), loc); ok {
		c.Taken, c.Night = t, nightOf(t)
	}
	return c
}

// exposureTime returns the seconds of a photo, or 0 if it does not say.
func exposureTime(header map[string]string) float64 {
	for _, key := range []string{"EXPTIME", "EXPOSURE"} {
		if seconds, err := strconv.ParseFloat(header[key], 64); err == nil && seconds > 0 {
			return seconds
		}
	}
	return 0
}

// kindFromHeader returns the type written by the capture program, or "" if the
// header does not say.
func kindFromHeader(imageType string) string {
	t := strings.ToLower(strings.TrimSpace(imageType))
	t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(t, "frame"), "field"))
	switch t {
	case "":
		return ""
	case "light":
		return kindLight
	case "flat":
		return kindFlat
	}
	return kindOther
}

// kindFromPath returns the type that the file name ("Flat_1.2s...") or the
// nearest folder says, or "" if none does.
func kindFromPath(path string) string {
	parts := strings.Split(filepath.ToSlash(path), "/")
	parts[len(parts)-1], _, _ = strings.Cut(parts[len(parts)-1], "_")
	for i := len(parts) - 1; i >= 0; i-- {
		switch strings.ToLower(parts[i]) {
		case "light", "lights":
			return kindLight
		case "flat", "flats":
			return kindFlat
		case "dark", "darks", "bias", "darkflat", "darkflats", "flatdark", "flatdarks", "snapshot":
			return kindOther
		}
	}
	return ""
}

// captureTime returns the local time of the exposure. DATE-LOC (N.I.N.A.) is
// already local; DATE-OBS is UTC.
func captureTime(header map[string]string, name string, loc *time.Location) (time.Time, bool) {
	const layout = "2006-01-02T15:04:05" // also accepts fractional seconds
	if t, err := time.ParseInLocation(layout, header["DATE-LOC"], loc); err == nil {
		return t, true
	}
	if t, err := time.Parse(layout, strings.TrimSuffix(header["DATE-OBS"], "Z")); err == nil {
		return t.In(loc), true
	}
	return timeFromName(name, loc)
}

var cameraPattern = regexp.MustCompile(`(?i)ASI\s*\d+\s*M[CM]`)

// zwoModel returns the ZWO model in s ("ASI2600MC"), or "" if there is none.
func zwoModel(s string) string {
	return strings.ToUpper(strings.ReplaceAll(cameraPattern.FindString(s), " ", ""))
}

// Words of the names of cameras that some programs leave out.
var cameraExtras = regexp.MustCompile(`(?i)\b(zwo|qhyccd|player ?one|touptek|svbony|altair|atik|moravian|omegon|canon|nikon|sony|ascom|camera|pro)\b|\(\d+\)|#\d+`)

// cameraModel is the name of any camera without its brand, to compare it.
func cameraModel(s string) string {
	if model := zwoModel(s); model != "" {
		return model
	}
	return folderKey(cameraExtras.ReplaceAllString(s, ""))
}
