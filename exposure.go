package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// exposures adds seconds of lights by filter.
type exposures map[string]float64

func (e exposures) String() string {
	names := make([]string, 0, len(e))
	for name := range e {
		names = append(names, name)
	}
	sort.Strings(names)
	for i, name := range names {
		names[i] = filterName(name) + " " + formatHours(e[name])
	}
	return strings.Join(names, ", ")
}

func formatHours(seconds float64) string {
	d := time.Duration(seconds * float64(time.Second)).Round(time.Second)
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	}
	return fmt.Sprintf("%dh %02dm", int(d.Hours()), int(d.Minutes())%60)
}

// existingExposures adds the lights already filed for an object. The ones with
// the name of a file to be moved to the same night are not counted twice.
func existingExposures(folders []objectFolder, jobs []copyJob) (exposures, error) {
	moving := make(map[string]bool)
	for _, j := range jobs {
		moving[filepath.Join(j.DestDir, filepath.Base(j.Src))] = true
	}
	total := make(exposures)
	live := newLiveLine()
	defer live.clear()
	files := 0
	for _, f := range folders {
		years, err := visibleFolders(f.Dir)
		if os.IsNotExist(err) { // a new object
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, year := range years {
			if !yearFolder.MatchString(year) {
				continue
			}
			err := walkFiles(filepath.Join(f.Dir, year), func(path string, _ os.FileInfo) {
				if !isFITS(path) || moving[path] || filepath.Base(filepath.Dir(path)) != kindLight {
					return
				}
				files++
				live.show(-1, fmt.Sprintf("Adding up what you have... %d", files))
				if header, err := readFITSHeader(path); err == nil {
					total[header["FILTER"]] += exposureTime(header)
				}
			})
			if err != nil {
				return nil, err
			}
		}
	}
	return total, nil
}

// withoutFlats returns the filters of the lights that have no flats, neither
// among the jobs nor already in the night.
func withoutFlats(jobs []copyJob, flatsDir string) []string {
	flats := make(map[string]bool)
	if isFolder(flatsDir) {
		_ = walkFiles(flatsDir, func(path string, _ os.FileInfo) {
			if header, err := readFITSHeader(path); err == nil && isFITS(path) {
				flats[strings.ToLower(header["FILTER"])] = true
			}
		})
	}
	lights := make(map[string]string)
	for _, j := range jobs {
		switch filepath.Base(j.DestDir) {
		case kindFlat:
			flats[strings.ToLower(j.Filter)] = true
		case kindLight:
			lights[strings.ToLower(j.Filter)] = j.Filter
		}
	}
	return missingFlats(lights, flats)
}

// missingFlats compares the filters of a night, in lower case. lights gives the
// name to show. Flats that do not say their filter may be of any.
func missingFlats(lights map[string]string, flats map[string]bool) []string {
	var missing []string
	for key, name := range lights {
		if flats[key] || flats[""] || (key == "" && len(flats) > 0) {
			continue
		}
		missing = append(missing, filterName(name))
	}
	sort.Strings(missing)
	return missing
}
