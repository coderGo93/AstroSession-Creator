package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The check of the second copy: it reads both drives whole and compares them. It
// repairs nothing, as it may not know which of the two is the good one.

const (
	verifiedKey = "verify" // in the checks: when all of it was last compared
	sumsFile    = "AstroSession checksums.tsv"
	oldCheck    = 182 * 24 * time.Hour // there is no official time
	resumeFor   = 30 * 24 * time.Hour
)

// sum is what a file had when both copies were equal.
type sum struct {
	day  string
	size int64
	when int64
	hash string
}

// readSums reads the list that is next to the second copy. Each line is a file,
// and the last one of each is the good one. A line cut short does not count.
func readSums(path string) map[string]sum {
	all := make(map[string]sum)
	f, err := os.Open(path)
	if err != nil {
		return all
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		cells := strings.SplitN(lines.Text(), "\t", 5)
		if len(cells) < 5 || len(cells[3]) != 2*sha256.Size {
			continue
		}
		size, err1 := strconv.ParseInt(cells[1], 10, 64)
		when, err2 := strconv.ParseInt(cells[2], 10, 64)
		if err1 == nil && err2 == nil {
			all[cells[4]] = sum{cells[0], size, when, cells[3]}
		}
	}
	return all
}

// SpareCheck is how the check ended.
type SpareCheck struct {
	Files    int // that are equal
	Before   int // and those compared before it was stopped the last time
	Missing  int // without a copy
	Stopped  bool
	Problems []string
}

// VerifySpare compares all of the second copy with the library.
func (d *desk) VerifySpare(onStep func(SpareStep)) (out SpareCheck, err error) {
	done := make(chan struct{})
	d.copying.start(func(ctx context.Context) {
		defer close(done)
		out, err = d.verifySpare(ctx, onStep)
	})
	<-done
	return out, err
}

func (d *desk) verifySpare(ctx context.Context, onStep func(SpareStep)) (out SpareCheck, err error) {
	d.files.RLock()
	defer d.files.RUnlock()
	defer stayAwake()()
	lib := d.shelf.Load()
	if lib == nil {
		return out, errors.New("choose first where your objects are kept")
	}
	to := d.spareFolder(lib.Root)
	if to == "" {
		return out, errors.New("the drive of the second copy is not connected")
	}
	done, err := readChecks(lib.Root)
	if err != nil {
		return out, err
	}
	sums, today := readSums(filepath.Join(to, sumsFile)), d.now()
	resumable := func(s sum) bool {
		day, err := time.ParseInLocation(time.DateOnly, s.day, today.Location())
		return err == nil && s.day > done.Done[verifiedKey] && today.Sub(day) < resumeFor
	}
	type pair struct {
		spareFile
		there, rel string
	}
	var pairs []pair
	var size int64
	err = eachWorthCopying(ctx, *lib, to, func(f spareFile) {
		if f.info.Name() == checksFile { // it changes with each copy, even with this check
			return
		}
		there := copyOf(f.dir, f.info)
		if there == "" {
			out.Missing++
			return
		}
		rel, _ := filepath.Rel(lib.Root, f.src)
		rel = filepath.ToSlash(rel)
		if s, ok := sums[rel]; ok && resumable(s) && s.size == f.info.Size() && s.when == f.info.ModTime().Unix() {
			out.Before++
			return
		}
		pairs = append(pairs, pair{f, there, rel})
		size += f.info.Size()
	})
	if ctx.Err() != nil {
		out.Stopped = true
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("could not read everything: %w", err)
	}
	list, err := os.OpenFile(filepath.Join(to, sumsFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return out, err
	}
	defer func() {
		if closeErr := list.Close(); err == nil {
			err = closeErr
		}
	}()
	// What a power cut left at the end is not joined with the next line.
	if info, statErr := list.Stat(); statErr == nil && info.Size() > 0 {
		_, _ = list.WriteString("\n")
	}
	var read int64
	began := time.Now()
	for i, p := range pairs {
		if ctx.Err() != nil {
			out.Stopped = true
			return out, nil
		}
		if !isFolder(to) || !isFolder(lib.Root) {
			out.Problems = append(out.Problems, "A drive was disconnected. Connect it and check again: it goes on where it was.")
			return out, nil
		}
		type result struct {
			hash string
			err  error
		}
		other := make(chan result, 1) // they are two drives, so at the same time
		go func() {
			hash, err := hashWith(p.there, func(int64) {})
			other <- result{hash, err}
		}()
		mine, err1 := hashWith(p.src, func(n int64) {
			read += n
			onStep(SpareStep{float64(read) / float64(max(size, 1)), transferText(i+1, len(pairs), read, size, time.Since(began))})
		})
		theirs := <-other
		before, known := sums[p.rel]
		known = known && before.size == p.info.Size() && before.when == p.info.ModTime().Unix()
		switch {
		case err1 != nil:
			out.Problems = append(out.Problems, fmt.Sprintf("Could not be read: %s: %v", p.src, err1))
		case theirs.err != nil:
			out.Problems = append(out.Problems, fmt.Sprintf("The copy could not be read: %s: %v", p.there, theirs.err))
		case mine == theirs.hash:
			out.Files++
			if _, err := fmt.Fprintf(list, "%s\t%d\t%d\t%s\t%s\n", today.Format(time.DateOnly), p.info.Size(), p.info.ModTime().Unix(), mine, p.rel); err != nil {
				return out, err
			}
		case known && before.hash == mine:
			out.Problems = append(out.Problems, "The copy is damaged, and the original is good: "+p.there)
		case known && before.hash == theirs.hash:
			out.Problems = append(out.Problems, "The original is damaged, and the copy is good: "+p.src)
		default:
			out.Problems = append(out.Problems, fmt.Sprintf("They are different. Open both to see which is good: %s and %s", p.src, p.there))
		}
	}
	if len(out.Problems) == 0 {
		if err := d.changeChecks(func(c *doneChecks) { c.Done[verifiedKey] = today.Format(time.DateOnly) }); err != nil {
			out.Problems = append(out.Problems, fmt.Sprintf("Everything is equal, but the date was not saved: %v", err))
		}
	}
	return out, nil
}

// hashWith is hashFile with its progress.
func hashWith(path string, progress func(int64)) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.CopyBuffer(io.MultiWriter(h, progressWriter(progress)), onlyReader{f}, make([]byte, 1<<20)); err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
