package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// On the same drive a file is moved with a rename, which is instant and does
// not touch its content. To another drive it is copied and compared with the
// original. removeOriginal is the only place that deletes anything, and it is
// only called for files whose content was just found identical at destination.

var shellEscape = regexp.MustCompile(`\\(.)`)

// cleanPath undoes what a terminal adds to a path dragged into it.
func cleanPath(p, goos string) string {
	p = strings.TrimSpace(p)
	if len(p) >= 2 && (p[0] == '\'' || p[0] == '"') && p[len(p)-1] == p[0] {
		return p[1 : len(p)-1]
	}
	if goos != "windows" {
		p = shellEscape.ReplaceAllString(p, "$1")
	}
	return p
}

type copyStatus int

const (
	copied copyStatus = iota
	moved
	alreadyThere
)

// transfer puts src into destDir and returns where it is. It renames when both
// are on the same drive, unless keep asks for src to stay, and otherwise makes a
// verified copy. An existing file is never replaced: if it is identical there is
// nothing to do, otherwise src gets a _1, _2... suffix.
func transfer(src, destDir string, keep bool, progress func(int64)) (string, copyStatus, error) {
	info, err := os.Stat(src)
	if err != nil {
		return "", copied, err
	}
	dest, exists, err := findDestination(src, info.Size(), destDir)
	if err != nil {
		return "", copied, err
	}
	if exists {
		progress(info.Size())
		return dest, alreadyThere, nil
	}
	// Renaming fails across drives on every OS, leaving src as it was.
	if !keep && os.Rename(src, dest) == nil {
		progress(info.Size())
		return dest, moved, nil
	}
	return dest, copied, copyVerified(src, dest, info, progress)
}

// removeOriginal deletes src once its verified copy is in dest. before is src
// as it was when the transfer started: if it changed since, it is kept.
func removeOriginal(src, dest string, before os.FileInfo) error {
	now, err := os.Stat(src)
	if err != nil {
		return err
	}
	if now.Size() != before.Size() || !now.ModTime().Equal(before.ModTime()) {
		return errors.New("it changed during the transfer")
	}
	there, err := os.Stat(dest)
	if err != nil {
		return err
	}
	if os.SameFile(now, there) {
		return errors.New("it is the same file as the copy")
	}
	if there.Size() != now.Size() {
		return errors.New("the copy has a different size")
	}
	return os.Remove(src)
}

// copyVerified copies src to dest, which must not exist, reads the copy back
// and compares it with the original.
//
// The copy is written as "<name>.partial" and renamed once verified, so an
// interrupted copy is never mistaken for a good one.
func copyVerified(src, dest string, info os.FileInfo, progress func(int64)) error {
	partial := dest + ".partial"
	want, err := writeCopy(src, partial, progress)
	if err != nil {
		return err
	}
	got, err := hashFile(partial)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("the copy does not match the original (left as %s)", filepath.Base(partial))
	}
	// Keep the date; logs without a date in the name depend on it. Some
	// drives reject it, which does not affect the content.
	_ = os.Chtimes(partial, info.ModTime(), info.ModTime())

	if _, err := os.Lstat(dest); !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s appeared during the copy; it was not replaced", filepath.Base(dest))
	}
	return os.Rename(partial, dest)
}

// findDestination returns a free path in destDir for src, or exists=true if an
// identical file is already there.
func findDestination(src string, size int64, destDir string) (dest string, exists bool, err error) {
	name := filepath.Base(src)
	ext := filepath.Ext(name)
	base := strings.TrimSuffix(name, ext)
	srcHash := ""

	for n := 0; ; n++ {
		dest = filepath.Join(destDir, name)
		if n > 0 {
			dest = filepath.Join(destDir, fmt.Sprintf("%s_%d%s", base, n, ext))
		}
		info, err := os.Lstat(dest)
		if errors.Is(err, fs.ErrNotExist) {
			return dest, false, nil
		}
		if err != nil {
			return "", false, err
		}
		if !info.Mode().IsRegular() || info.Size() != size {
			continue
		}
		if srcHash == "" {
			if srcHash, err = hashFile(src); err != nil {
				return "", false, err
			}
		}
		destHash, err := hashFile(dest)
		if err != nil {
			return "", false, err
		}
		if destHash == srcHash {
			return dest, true, nil
		}
	}
}

// writeCopy copies src to dst, flushes it to disk and returns the hash of what
// was read from src.
func writeCopy(src, dst string, progress func(int64)) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()

	out, err := os.Create(dst)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.CopyBuffer(io.MultiWriter(out, h, progressWriter(progress)), onlyReader{in}, make([]byte, 1<<20))
	if err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

// onlyReader hides WriterTo so that io.CopyBuffer uses the given buffer.
type onlyReader struct{ io.Reader }

type progressWriter func(int64)

func (w progressWriter) Write(p []byte) (int, error) {
	w(int64(len(p)))
	return len(p), nil
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(h, onlyReader{f}, make([]byte, 1<<20)); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}

// pathsOverlap reports whether one path is the other or contains it.
func pathsOverlap(a, b string) bool {
	return contains(a, b) || contains(b, a)
}

func contains(parent, child string) bool {
	rel, err := filepath.Rel(realPath(parent), realPath(child))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// realPath resolves links, also when the last folders do not exist yet.
func realPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	if parent := filepath.Dir(p); parent != p {
		return filepath.Join(realPath(parent), filepath.Base(p))
	}
	return p
}
