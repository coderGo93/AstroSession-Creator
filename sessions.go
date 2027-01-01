package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// An object captured with several programs or cameras has one folder in each.
// sessionsFile, in its PixInsight folder, lists the nights of all of them.

const (
	sessionsFile = "All sessions.txt"
	sessionsMark = "AstroSession Creator: this list is rewritten on every transfer."
)

// objectFolder is the folder of an object in one place of the library.
type objectFolder struct {
	Place string // <program>/<camera>
	Dir   string
}

func (f objectFolder) String() string { return filepath.Join(f.Place, filepath.Base(f.Dir)) }

type nightCount struct {
	Folder        string // 2026/Mar/Night_12
	Lights, Flats int
	order         int
}

var nightFolder = regexp.MustCompile(`^(20\d{2})/([A-Za-z]{3})/Night_(\d{2})/(Lights|Flats)/`)

// countNights counts the photos of each night of an object.
func countNights(dir string) ([]nightCount, error) {
	months := make(map[string]int)
	for n, name := range monthNames {
		months[name] = n
	}
	found := make(map[string]*nightCount)
	years, err := visibleFolders(dir)
	if err != nil {
		return nil, err
	}
	for _, year := range years {
		if !yearFolder.MatchString(year) {
			continue // PixInsight projects can be huge
		}
		err := walkFiles(filepath.Join(dir, year), func(path string, _ os.FileInfo) {
			rel, err := filepath.Rel(dir, path)
			m := nightFolder.FindStringSubmatch(filepath.ToSlash(rel))
			if err != nil || m == nil || !isFITS(path) {
				return
			}
			key := strings.Join([]string{m[1], m[2], "Night_" + m[3]}, "/")
			n := found[key]
			if n == nil {
				var y, d int
				_, _ = fmt.Sscan(m[1], &y)
				_, _ = fmt.Sscanf(m[3], "%d", &d)
				n = &nightCount{Folder: key, order: y*10000 + months[m[2]]*100 + d}
				found[key] = n
			}
			if m[4] == kindLight {
				n.Lights++
			} else {
				n.Flats++
			}
		})
		if err != nil {
			return nil, err
		}
	}
	nights := make([]nightCount, 0, len(found))
	for _, n := range found {
		nights = append(nights, *n)
	}
	sort.Slice(nights, func(i, j int) bool { return nights[i].order < nights[j].order })
	return nights, nil
}

// writeSessionsFile lists the nights of every folder in the PixInsight folder
// of the first one. It never replaces a file that it did not write.
func writeSessionsFile(folders []objectFolder) (string, error) {
	path := filepath.Join(folders[0].Dir, "PixInsight", sessionsFile)
	old, err := os.ReadFile(path)
	if len(old) > 0 && !strings.HasPrefix(string(old), sessionsMark) {
		return "", fmt.Errorf("%s was not written by this program, so it was left alone", path)
	}
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}

	var b strings.Builder
	b.WriteString(sessionsMark + "\nCalibrate each night with its own flats: in WBPP, add the grouping keyword Night.\n")
	for _, f := range folders {
		nights, err := countNights(f.Dir)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "\n%s\n", filepath.ToSlash(f.String()))
		for _, n := range nights {
			fmt.Fprintf(&b, "  %-20s Lights %4d   Flats %4d\n", n.Folder, n.Lights, n.Flats)
		}
		if len(nights) == 0 {
			b.WriteString("  no photos\n")
		}
	}
	return path, os.WriteFile(path, []byte(b.String()), 0644)
}
