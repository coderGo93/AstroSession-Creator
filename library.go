package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// A library is a folder named AstroPhotography that keeps the objects of each
// capture program and camera apart: <program>/<camera>/Objects/<object>.

const (
	libraryName   = "AstroPhotography"
	objectsFolder = "Objects"
	programASIAIR = "Asiair"
	programNINA   = "NINA"
)

// place is an Objects folder of the library.
type place struct {
	Program, Camera string // folder names
	Dir             string
}

func (p place) String() string { return filepath.Join(p.Program, p.Camera) }

// findLibrary returns the library that start is, is inside of, or directly
// contains, or "" if there is none.
func findLibrary(start string) (string, error) {
	for dir := start; ; dir = filepath.Dir(dir) {
		if strings.EqualFold(filepath.Base(dir), libraryName) {
			return dir, nil
		}
		if dir == filepath.Dir(dir) {
			break
		}
	}
	names, err := visibleFolders(start)
	if err != nil {
		return "", err
	}
	for _, name := range names {
		if strings.EqualFold(name, libraryName) {
			return filepath.Join(start, name), nil
		}
	}
	return "", nil
}

var yearFolder = regexp.MustCompile(`^20\d{2}$`)

// hasObjects reports whether dir directly holds object folders of this program.
func hasObjects(dir string) (bool, error) {
	names, err := visibleFolders(dir)
	if err != nil {
		return false, err
	}
	for _, name := range names {
		inside, err := visibleFolders(filepath.Join(dir, name))
		if err != nil {
			continue // not readable, so not one of ours
		}
		project, year := false, false
		for _, n := range inside {
			project = project || n == "PixInsight"
			year = year || yearFolder.MatchString(n)
		}
		if project && year {
			return true, nil
		}
	}
	return false, nil
}

// rootIn returns where the objects are kept in dir: a library or, if isLibrary
// is false, a plain folder of objects. It returns "" if there is none.
func rootIn(dir string) (root string, isLibrary bool, err error) {
	library, err := findLibrary(dir)
	if err != nil || library != "" {
		return library, library != "", err
	}
	if plain, err := hasObjects(dir); err != nil || !plain {
		return "", false, err
	}
	return dir, false, nil
}

// chooseRoot returns where the objects are kept: a library or, if isLibrary is
// false, a plain folder of objects. Opened anywhere else, it asks instead of
// leaving captures there.
func chooseRoot(reader *bufio.Reader, start string) (root string, isLibrary bool, err error) {
	dir := start
	for {
		root, isLibrary, err := rootIn(dir)
		if root != "" {
			return root, isLibrary, nil
		}
		if err != nil {
			showError("Could not read %s: %v", dir, err)
		} else {
			showWarning("There is no %s folder in %s", libraryName, dir)
		}
		dir = cleanPath(ask(reader, "Drag your "+libraryName+" folder, or Enter for a new one"), runtime.GOOS)
		if dir != "" {
			continue
		}
		created := filepath.Join(start, libraryName)
		if !confirm(reader, "Start a new one in "+created+"?") {
			return "", false, fmt.Errorf("no folder was chosen")
		}
		return created, true, nil
	}
}

func visibleFolders(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// libraryPlaces lists the existing Objects folders.
func libraryPlaces(library string) ([]place, error) {
	programs, err := visibleFolders(library)
	if os.IsNotExist(err) { // a new library
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var places []place
	for _, program := range programs {
		cameras, err := visibleFolders(filepath.Join(library, program))
		if err != nil {
			return nil, err
		}
		for _, camera := range cameras {
			dir := filepath.Join(library, program, camera, objectsFolder)
			info, err := os.Stat(dir)
			if err == nil && info.IsDir() {
				places = append(places, place{program, camera, dir})
			} else if err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	return places, nil
}

var (
	// What goes after the name of a program: "SharpCap 4.1", "KStars v3.6".
	programVersion = regexp.MustCompile(`(?i)[\s,(/-]*(\b(version|ver|v)\b)?[\s.(]*(\bv\.?)?\d.*$`)
	// These write photos that were already processed.
	processors = regexp.MustCompile(`(?i)pixinsight|siril|deep ?sky ?stacker|astro ?pixel ?processor|deepstack|photoshop|graxpert|astropy|cfitsio`)
	letters    = regexp.MustCompile(`\pL{3}`)
)

// programFromHeader returns the library name of the capture program, or "" if the
// header does not say it. Any program will do: one that is not known has the name
// that it gives itself.
func programFromHeader(header map[string]string) string {
	other := ""
	for _, key := range []string{"CREATOR", "SWCREATE", "PROGRAM", "SOFTWARE"} {
		value := strings.ToLower(header[key])
		switch {
		case strings.Contains(value, "asiair"):
			return programASIAIR
		case strings.Contains(value, "seestar"):
			return programSeestar
		case strings.HasPrefix(value, "n.i.n.a"), strings.HasPrefix(value, "nina"), strings.Contains(value, "nighttime imaging"):
			return programNINA
		}
		name := strings.Trim(programVersion.ReplaceAllString(header[key], ""), " -,.")
		if other == "" && letters.MatchString(name) && len(name) <= 40 && !processors.MatchString(header[key]) {
			other = safeFolderName(name)
		}
	}
	return other
}

// choosePlace finds where the captures go, from what their headers say. It asks
// for what they do not say and never guesses.
func choosePlace(reader *bufio.Reader, library string, captures []capture) (chosen place, isNew bool, err error) {
	places, err := libraryPlaces(library)
	if err != nil {
		return place{}, false, err
	}
	var program, camera string
	if len(captures) > 0 {
		program, camera = captures[0].Program, cameraFolder(captures[0].Camera)
	} else if len(places) > 0 {
		showWarning("Without captures, choose where the session goes:")
		for i, p := range places {
			showOption(i+1, p.String(), "")
		}
		other := len(places) + 1
		showOption(other, "Another program or camera", "")
		if n := askOption(reader, other); n < other {
			return places[n-1], false, nil
		}
	}
	if program == "" {
		showWarning("Which program took the photos?")
		known := []string{programNINA, programASIAIR}
		for _, p := range places {
			if !slices.ContainsFunc(known, func(k string) bool { return folderKey(k) == folderKey(p.Program) }) {
				known = append(known, p.Program)
			}
		}
		for i, name := range known {
			showOption(i+1, name, "")
		}
		showOption(len(known)+1, "Another one", "")
		if n := askOption(reader, len(known)+1); n <= len(known) {
			program = known[n-1]
		}
		for program == "" {
			program = safeFolderName(ask(reader, "Name of the program"))
		}
	}
	programs, err := visibleFolders(library)
	if err != nil && !os.IsNotExist(err) {
		return place{}, false, err
	}
	for _, name := range programs {
		if folderKey(name) == folderKey(program) {
			program = name
		}
	}

	for camera == "" {
		showWarning("Which camera took the photos?")
		camera = cameraFolder(ask(reader, "Camera, e.g. ASI2600MC Pro"))
	}
	var similar []place
	for _, p := range places {
		if p.Program != program {
			continue
		}
		if folderKey(p.Camera) == folderKey(camera) {
			return p, false, nil
		}
		if model := cameraModel(camera); model != "" && model == cameraModel(p.Camera) {
			similar = append(similar, p)
		}
	}
	created := place{program, camera, filepath.Join(library, program, camera, objectsFolder)}
	if len(similar) == 0 {
		return created, true, nil
	}
	showWarning("The photos say '%s', and there is a similar folder:", camera)
	for i, p := range similar {
		showOption(i+1, "Use "+p.String(), "")
	}
	last := len(similar) + 1
	showOption(last, "Create "+created.String(), "")
	if n := askOption(reader, last); n < last {
		return similar[n-1], false, nil
	}
	return created, true, nil
}

// cameraFolder names the folder of a camera: "ZWO ASI2600MC Pro" is ASI2600MC Pro.
func cameraFolder(camera string) string {
	camera = strings.TrimSpace(camera)
	if len(camera) > 4 && strings.EqualFold(camera[:4], "ZWO ") {
		camera = camera[4:]
	}
	return safeFolderName(camera)
}

// folderKey compares folder names ignoring case, spaces and punctuation.
func folderKey(name string) string {
	return strings.NewReplacer(" ", "", ".", "", "-", "", "_", "").Replace(strings.ToLower(name))
}

// sameObject lists the folders that already have exactly these targets.
func sameObject(places []place, targets []target) ([]objectFolder, error) {
	var found []objectFolder
	for _, p := range places {
		names, err := visibleFolders(p.Dir)
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if same, _ := matchFolder(name, targets); same && name != "Rejected" {
				found = append(found, objectFolder{p.String(), filepath.Join(p.Dir, name)})
			}
		}
	}
	return found, nil
}
