package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// readInput reads one answer. Without more input (closed terminal) it stops the
// program, so that a question is never repeated forever.
func readInput(reader *bufio.Reader) string {
	input, err := reader.ReadString('\n')
	if err != nil && input == "" {
		fmt.Println()
		showError("No more input; exiting")
		os.Exit(1)
	}
	return strings.TrimSpace(input)
}

func pauseBeforeExit(reader *bufio.Reader) {
	fmt.Printf("\n  %s", paint(dim, "Press Enter to exit "))
	_, _ = reader.ReadString('\n')
}

// version is set when a release is built.
var version string

// named adds the version to the name of the program.
func named(name string) string { return strings.TrimSpace(name + " " + version) }

func main() {
	if openWindow() {
		return
	}
	reader := bufio.NewReader(os.Stdin)
	showTitle(named("AstroSession Creator"), "Nothing changes until you confirm the preview")
	if cwd, err := os.Getwd(); err != nil {
		showError("Could not get the current directory: %v", err)
	} else if err := run(reader, resolveBaseDir(os.Args[0], cwd), time.Now(), memoryPath()); err != nil {
		showError("%v. Nothing was created or moved", err)
	}
	pauseBeforeExit(reader)
}

// library is where the objects are kept.
type library struct {
	Root  string
	Plain bool // a folder of objects, without programs and cameras
}

// places lists the folders that hold objects.
func (l library) places() ([]place, error) {
	if l.Plain {
		return []place{{Dir: l.Root}}, nil
	}
	return libraryPlaces(l.Root)
}

// drives lists where to look for an ASIAIR; the tests replace it.
var drives = connectedDrives

// run transfers one object after another while there are photos left. start is
// the folder the program was opened in, and memoryFile, what it remembers. An
// error means that nothing was changed.
func run(reader *bufio.Reader, start string, now time.Time, memoryFile string) error {
	root, isLibrary, err := chooseRoot(reader, start)
	if err != nil {
		return err
	}
	lib := library{Root: root, Plain: !isLibrary}
	places, err := lib.places()
	if err != nil {
		return fmt.Errorf("could not read the library: %w", err)
	}
	showNote("Your objects: %s", root)
	showOverview(places)

	remembered := loadMemory(memoryFile)
	showStep("Photos", "Drag the folder with your captures. Enter: skip   all: see your whole collection")
	var logs logsFolder
	offers := remembered.offers(slices.DeleteFunc(findASIAIR(drives, 3*time.Second), isSeestarWorks), findNINA(), root)
	captures, sources := askCaptures(reader, root, now.Location(), offers, &logs, func() {
		if all, err := lib.collectionPlaces(); err == nil {
			places = all
		}
		showCollection(places)
	})
	for transferred := 0; ; transferred++ {
		folder, err := transferObject(reader, lib, captures, sources, &logs, now)
		if err != nil && transferred > 0 {
			showError("%v. Nothing of this object was created or moved", err)
			return nil
		}
		if err != nil || folder == "" {
			return err
		}
		remembered.remember(offer{absolute(sources), logs.Path})

		if captures = rescan(sources, now.Location()).Captures; !askAnother(reader, captures, now) {
			offerToOpen(reader, folder)
			return nil
		}
	}
}

func offerToOpen(reader *bufio.Reader, folder string) {
	fmt.Println()
	if !confirm(reader, "Open the folder?") {
		return
	}
	if err := openFolder(folder); err != nil {
		showWarning("Could not open it: %v", err)
		showNote("%s", folder)
	}
}

func absolute(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = p
		if abs, err := filepath.Abs(p); err == nil {
			out[i] = abs
		}
	}
	return out
}

// askAnother offers to go on with the lights that are still in the source.
func askAnother(reader *bufio.Reader, left []capture, now time.Time) bool {
	nights, _ := nightsWithLights(left, now)
	if len(nights) == 0 {
		return false
	}
	showSection("Still there", "photos that were not part of this session")
	var lines []string
	for _, n := range nights {
		lines = append(lines, nightLabel(n.Night)+": "+describe(n.Objects))
	}
	showSome(lines)
	return confirm(reader, "Transfer another one?")
}

// transferObject asks for the night and the object, and transfers it. It
// returns the folder of the night, or "" if the user canceled or something could not be moved.
func transferObject(reader *bufio.Reader, lib library, captures []capture, sources []string, logs *logsFolder, now time.Time) (folder string, err error) {
	nights, future := nightsWithLights(captures, now)
	if future > 0 {
		showWarning("%d photos have a future date. Check the clock of the computer that took them", future)
	}
	night := askNight(reader, now, nights)
	s, err := newSession(reader, lib, captures, sources, night, askTargets(reader, objectsOf(nights, night)))
	if err != nil {
		return "", err
	}
	if !runSession(reader, s, logs) {
		return "", nil
	}
	return s.CapturePath, nil
}

// newSession finds the folder of the targets for these captures, asking what
// the photos do not say. It changes nothing.
func newSession(reader *bufio.Reader, lib library, captures []capture, sources []string, night time.Time, targets []target) (session, error) {
	places, err := lib.places()
	if err != nil {
		return session{}, fmt.Errorf("could not read the library: %w", err)
	}
	existing, err := sameObject(places, targets)
	if err != nil {
		return session{}, fmt.Errorf("could not read the library: %w", err)
	}
	showObject(existing)

	here := place{Dir: lib.Root}
	var notes, created []string
	if !lib.Plain {
		var left int
		captures, left = oneEquipment(reader, captures, night)
		if captures == nil && left > 0 {
			return session{}, fmt.Errorf("no camera or program was chosen")
		}
		if left > 0 {
			notes = append(notes, fmt.Sprintf("Left out: %d from another camera or program", left))
		}
		var isNew bool
		if here, isNew, err = choosePlace(reader, lib.Root, captures); err != nil {
			return session{}, fmt.Errorf("could not read the library: %w", err)
		}
		if isNew {
			created = append(created, here.String())
		}
	}

	name, err := chooseFolder(reader, here.Dir, targets)
	if err != nil {
		return session{}, fmt.Errorf("could not read the folder: %w", err)
	}
	targetRoot := filepath.Join(here.Dir, name)
	if _, err := os.Stat(targetRoot); os.IsNotExist(err) {
		created = append(created, name)
	} else if err != nil {
		return session{}, fmt.Errorf("could not read the folder: %w", err)
	}
	for _, src := range sources {
		if pathsOverlap(src, targetRoot) {
			return session{}, fmt.Errorf("the captures folder is, or contains, the destination: %s", src)
		}
	}

	folders := []objectFolder{{here.String(), targetRoot}}
	for _, f := range existing {
		if filepath.Dir(f.Dir) != here.Dir {
			folders = append(folders, f)
			notes = append(notes, "You also have this object in "+f.String())
		}
	}
	var names []string
	for _, t := range targets {
		names = append(names, t.Names...)
	}
	day := folderDate(night)
	sessionPath := filepath.Join(strconv.Itoa(day.Year()), monthNames[int(day.Month())], fmt.Sprintf("Night_%02d", day.Day()))
	s := session{
		Root:         lib.Root,
		BaseDir:      here.Dir,
		TargetRoot:   targetRoot,
		CapturePath:  filepath.Join(targetRoot, sessionPath),
		RejectedPath: filepath.Join(here.Dir, "Rejected", name, sessionPath),
		Night:        night,
		Names:        names,
		Captures:     captures,
		New:          created,
		Notes:        notes,
		Folders:      folders,
	}
	return s, nil
}

// askNight proposes the most recent night of the photos or, without photos,
// the last one. The others can be chosen by number.
func askNight(reader *bufio.Reader, now time.Time, found []foundNight) time.Time {
	proposed, _ := parseNight("", now)
	showStep("Night", "The morning it ended, e.g. 12 feb or 12 feb 2025")
	if len(found) > 0 {
		proposed = found[0].Night
		for i, n := range found {
			if i == 9 {
				showNote("... and %d older nights; type the date", len(found)-i)
				found = found[:i]
				break
			}
			showOption(i+1, nightLabel(n.Night), describe(n.Objects))
		}
	}
	for {
		answer := ask(reader, "Date "+paint(dim, "[Enter: "+nightLabel(proposed)+"]"))
		night, err := proposed, error(nil)
		if n, notNumber := strconv.Atoi(answer); notNumber == nil && n >= 1 && n <= len(found) {
			night = found[n-1].Night
		} else if answer != "" {
			night, err = parseNight(answer, now)
		}
		if err == nil {
			showOK("%s", nightLabel(night))
			return night
		}
		showError("%v", err)
	}
}
