package main

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// target is one object of the session.
type target struct {
	Tech   string   // name for the folder, e.g. "NGC_4631"
	Common string   // e.g. "Whale Galaxy", or ""
	Names  []string // every known name, used to recognize folders and files
}

func (t target) is(name string) bool { return matchesObject(name, t.Names) }

// askTargets asks for the objects until every one is identified or accepted as
// typed.
func askTargets(reader *bufio.Reader, found []group) []target {
	showStep("Object", "e.g. M81, M81 M82, NGC 4236, Orion Nebula")
	prompt := "Name"
	if len(found) > 0 {
		for i, g := range found {
			showOption(i+1, g.Name, fmt.Sprintf("%d lights", g.Count))
		}
		prompt += " " + paint(dim, "[Enter: "+found[0].Name+"]")
	}
	for {
		answer := ask(reader, prompt)
		if answer == "" && len(found) > 0 {
			answer = found[0].Name
		} else if n, err := strconv.Atoi(answer); err == nil && n >= 1 && n <= len(found) {
			answer = found[n-1].Name
		}
		if targets, ok := resolveTyped(reader, answer); ok {
			return targets
		}
	}
}

// resolveTyped identifies every object of a text. ok is false if it has to be
// typed again.
func resolveTyped(reader *bufio.Reader, typed string) (targets []target, ok bool) {
	names := splitTargets(typed)
	if len(names) == 0 {
		showError("Type the name of the object")
		return nil, false
	}
	for _, name := range names {
		t, ok := resolveTarget(reader, name)
		if !ok {
			return nil, false
		}
		if !containsTarget(targets, t) { // "C32 NGC4631" is one object
			targets = append(targets, t)
		}
	}
	return targets, resolvedAll(names, targets)
}

func containsTarget(targets []target, t target) bool {
	for _, other := range targets {
		if other.is(t.Names[0]) {
			return true
		}
	}
	return false
}

func resolvedAll(names []string, targets []target) bool {
	for _, name := range names {
		found := false
		for _, t := range targets {
			found = found || t.is(name)
		}
		if !found {
			return false
		}
	}
	return true
}

// resolveTarget identifies a name with the built-in catalog, then with SIMBAD,
// then with suggestions. ok is false if the user prefers to type it again.
func resolveTarget(reader *bufio.Reader, name string) (target, bool) {
	found := lookupCatalog(name)
	if len(found) == 1 {
		showOK("%s", found[0])
		return newTarget(name, found[0]), true
	}
	if len(found) > 1 {
		showWarning("'%s' can be several objects:", name)
		return chooseObject(reader, name, found)
	}

	if near := suggestObjects(name); len(near) > 0 {
		showWarning("'%s' was not found. Did you mean:", name)
		return chooseObject(reader, name, near)
	}

	showNote("Not in the built-in catalog; asking SIMBAD, NED and VizieR...")
	o, err := querySIMBAD(name)
	switch {
	case err == nil:
		showOK("%s", o)
		return newTarget(name, o), true
	case err == errNotFound:
		showWarning("SIMBAD does not know any object called '%s'", name)
	default:
		showWarning("SIMBAD did not answer, so '%s' could not be checked", name)
	}
	return chooseObject(reader, name, nil)
}

// chooseObject lets the user pick an object, keep the name or type it again.
func chooseObject(reader *bufio.Reader, name string, options []object) (target, bool) {
	for i, o := range options {
		showOption(i+1, o.String(), "")
	}
	keep, again := len(options)+1, len(options)+2
	showOption(keep, "Keep '"+name+"' as typed", "")
	showOption(again, "Type it again", "")
	switch n := askOption(reader, again); n {
	case again:
		return target{}, false
	case keep:
		return newTarget(name, object{}), true
	default:
		return newTarget(name, options[n-1]), true
	}
}

// newTarget names the folder after the designation the user typed, or after the
// preferred one if they typed a common name.
func newTarget(typed string, o object) target {
	t := target{Names: append([]string{typed}, o.names()...)}
	t.Tech = formatTargetName(typed)
	if len(o.IDs) > 0 {
		id := o.IDs[0]
		for _, other := range o.IDs {
			if nameKey(other) == nameKey(typed) {
				id = other
			}
		}
		t.Tech = folderDesignation(id)
	}
	if len(o.Common) > 0 {
		t.Common = o.Common[0]
	}
	return t
}

var idParts = regexp.MustCompile(`^(Sh2|[A-Za-z]+)-?(\d+)$`)

// folderDesignation writes a catalog designation as in the existing folders:
// M101, C32, NGC_4236, Sh2_155.
func folderDesignation(id string) string {
	m := idParts.FindStringSubmatch(id)
	switch {
	case m == nil:
		return strings.ReplaceAll(id, " ", "_")
	case len(m[1]) == 1:
		return m[1] + m[2]
	}
	return m[1] + "_" + m[2]
}

// sessionFolder returns the folder name for the targets, e.g.
// "M81_M82 (Bode's Galaxy & Cigar Galaxy)".
func sessionFolder(targets []target) string {
	var tech, common []string
	for _, t := range targets {
		tech = append(tech, t.Tech)
		if t.Common != "" {
			common = append(common, t.Common)
		}
	}
	name := strings.Join(tech, "_")
	if len(common) == len(targets) { // all or none, to not mislead
		name += " (" + strings.Join(common, " & ") + ")"
	}
	return safeFolderName(name)
}

var (
	invalidInFolder = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)
	folderComment   = regexp.MustCompile(`\s*\([^)]*\)\s*$`)
)

// safeFolderName replaces what Windows, macOS or Linux reject in a folder name.
func safeFolderName(name string) string {
	return strings.TrimRight(strings.TrimSpace(invalidInFolder.ReplaceAllString(name, "-")), ". ")
}

// matchFolder compares an existing folder with the targets. same means it holds
// exactly those objects, whatever they are called; related, that it shares some.
func matchFolder(folder string, targets []target) (same, related bool) {
	if normalizeName(folder) == normalizeName(sessionFolder(targets)) {
		return true, false
	}
	names := splitTargets(folderComment.ReplaceAllString(folder, ""))
	matched := make(map[int]bool)
	unknown := len(names) == 0
	for _, name := range names {
		hit := false
		for i, t := range targets {
			if t.is(name) {
				matched[i], hit = true, true
			}
		}
		unknown = unknown || !hit
	}
	same = !unknown && len(matched) == len(targets)
	return same, !same && len(matched) > 0
}

// chooseFolder returns the folder of the targets inside baseDir, offering the
// existing ones so that an object never ends up in two folders by accident.
func chooseFolder(reader *bufio.Reader, baseDir string, targets []target) (string, error) {
	wanted := sessionFolder(targets)
	entries, err := os.ReadDir(baseDir)
	if err != nil && !os.IsNotExist(err) { // a new camera has no folder yet
		return "", err
	}
	var same, related []string
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") || e.Name() == "Rejected" {
			continue
		}
		s, r := matchFolder(e.Name(), targets)
		if s {
			same = append(same, e.Name())
		} else if r {
			related = append(related, e.Name())
		}
	}
	if len(same) == 1 {
		if same[0] != wanted {
			showOK("Using your folder '%s'", same[0])
		}
		return same[0], nil
	}
	options := append(append([]string{}, same...), related...)
	if len(options) == 0 {
		return wanted, nil
	}

	showWarning("You already have folders with this object:")
	for i, name := range options {
		note := ""
		if i >= len(same) {
			note = "has other objects, or lacks some"
		}
		showOption(i+1, "Use '"+name+"'", note)
	}
	last := len(options)
	create := 0
	if !containsString(options, wanted) {
		last++
		create = last
		showOption(create, "Create '"+wanted+"'", "")
	}
	n := askOption(reader, last)
	if n == create {
		return wanted, nil
	}
	return options[n-1], nil
}

func containsString(list []string, s string) bool {
	for _, item := range list {
		if item == s {
			return true
		}
	}
	return false
}
