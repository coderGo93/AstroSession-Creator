package main

import (
	"bytes"
	"context"
	"errors"
	"hash/fnv"
	"image"
	"image/draw"
	"image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// The pictures of the collection: its photos, and the JPG and PNG of the Final
// folders, made smaller for the window. They are only read, and the copies stay in memory.

const (
	maxPicturePixels = 400e6 // a mosaic fits; a broken header does not
	maxPictureMemory = 100e6
	maxPictureSide   = 2400
)

type picture struct{ ID, Name, Path string }

type gallery struct {
	mu     sync.Mutex    // for the maps
	full   chan struct{} // room for two: a full size picture takes much memory
	photos chan struct{} // room for several FITS at once, which take little
	paths  map[string]string
	shrunk map[string][]byte
	made   map[string][]byte // pictures without a file
	size   int
}

// newPicture gives the picture another name when the file changes.
func newPicture(path string, info os.FileInfo) picture {
	h := fnv.New64a()
	h.Write([]byte(path + "\n" + info.ModTime().String()))
	return picture{strconv.FormatUint(h.Sum64(), 36), filepath.Base(path), path}
}

// finalPictures returns the finished pictures of an object, the last one first.
func finalPictures(objectDir string) []picture {
	return picturesIn(filepath.Join(objectDir, "Final"))
}

func picturesIn(dir string) []picture {
	entries, _ := os.ReadDir(dir)
	type dated struct {
		picture
		when int64
	}
	var found []dated
	for _, e := range entries {
		ext := strings.ToLower(filepath.Ext(e.Name()))
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || strings.HasPrefix(e.Name(), ".") || ext != ".jpg" && ext != ".jpeg" && ext != ".png" || strings.HasSuffix(e.Name(), "_thn.jpg") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		found = append(found, dated{newPicture(path, info), info.ModTime().UnixNano()})
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].when > found[j].when })
	pictures := make([]picture, len(found))
	for i, f := range found {
		pictures[i] = f.picture
	}
	return pictures
}

// offer makes the pictures available. Nothing else can be read through get.
func (g *gallery) offer(pictures []picture) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.paths == nil {
		g.paths, g.shrunk, g.made = make(map[string]string), make(map[string][]byte), make(map[string][]byte)
		g.full = make(chan struct{}, 2)
		g.photos = make(chan struct{}, min(max(runtime.NumCPU()/2, 2), 6))
	}
	for _, p := range pictures {
		g.paths[p.ID] = p.Path
	}
}

// get returns a picture as a JPG whose longest side is at most side.
func (g *gallery) get(ctx context.Context, id string, side int) ([]byte, error) {
	g.mu.Lock()
	path, ok := g.paths[id]
	made := g.made[id]
	room := g.full
	g.mu.Unlock()
	if !ok && made == nil {
		return nil, errors.New("unknown picture")
	}
	if data := g.kept(id, side); data != nil {
		return data, nil
	}
	if isFITS(path) {
		room = g.photos
	}
	select {
	case room <- struct{}{}:
		defer func() { <-room }()
	case <-ctx.Done(): // it is no longer on screen
		return nil, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if isFITS(path) {
		photo, err := fitsPicture(path, side)
		if err != nil {
			return nil, err
		}
		return g.keep(id, side, photo)
	}
	// Opening a finished picture takes a second, so the largest size is kept and
	// the others come from it.
	var large *image.RGBA
	var err error
	if made != nil {
		large, err = decodePicture(bytes.NewReader(made))
	} else if data := g.kept(id, maxPictureSide); data != nil {
		large, err = decodePicture(bytes.NewReader(data))
	} else if large, err = openPicture(path); err == nil {
		large = average(large, maxPictureSide)
		_, err = g.keep(id, maxPictureSide, large)
	}
	if err != nil {
		return nil, err
	}
	return g.keep(id, side, average(large, side))
}

func (g *gallery) kept(id string, side int) []byte {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.shrunk[id+"/"+strconv.Itoa(side)]
}

func (g *gallery) keep(id string, side int, p image.Image) ([]byte, error) {
	var out bytes.Buffer
	if err := jpeg.Encode(&out, p, &jpeg.Options{Quality: 88}); err != nil {
		return nil, err
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.size += out.Len(); g.size > maxPictureMemory {
		clear(g.shrunk)
		g.size = out.Len()
	}
	g.shrunk[id+"/"+strconv.Itoa(side)] = out.Bytes()
	return out.Bytes(), nil
}

func openPicture(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return decodePicture(f)
}

func decodePicture(f io.ReadSeeker) (*image.RGBA, error) {
	config, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil, err
	}
	if float64(config.Width)*float64(config.Height) > maxPicturePixels {
		return nil, errors.New("the picture is too big")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	decoded, _, err := image.Decode(f)
	if err != nil {
		return nil, err
	}
	full := image.NewRGBA(image.Rect(0, 0, decoded.Bounds().Dx(), decoded.Bounds().Dy()))
	draw.Draw(full, full.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	return full, nil
}

// average makes a picture smaller. Each pixel is the average of those that it
// replaces, so that the stars do not flicker or disappear.
func average(full *image.RGBA, side int) *image.RGBA {
	w, h := full.Rect.Dx(), full.Rect.Dy()
	longest := max(w, h)
	if side <= 0 || longest <= side {
		return full
	}
	nw, nh := max(w*side/longest, 1), max(h*side/longest, 1)
	small := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, (y+1)*h/nh
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, (x+1)*w/nw
			var r, g, b, n int
			for sy := y0; sy < y1; sy++ {
				for i, end := full.PixOffset(x0, sy), full.PixOffset(x1, sy); i < end; i += 4 {
					r += int(full.Pix[i])
					g += int(full.Pix[i+1])
					b += int(full.Pix[i+2])
					n++
				}
			}
			i := small.PixOffset(x, y)
			small.Pix[i], small.Pix[i+1], small.Pix[i+2], small.Pix[i+3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
		}
	}
	return small
}
