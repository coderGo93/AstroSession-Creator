package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

// session is where and what the user said they captured.
type session struct {
	Root         string // where the history is kept
	BaseDir      string
	TargetRoot   string
	CapturePath  string
	RejectedPath string
	Night        time.Time
	Names        []string // every name the object is known by
	Captures     []capture
	New          []string // folders that do not exist yet, to be pointed out
	Notes        []string
	Folders      []objectFolder // of this object in every place; this one first
}

// logsFolder is asked once and used for every object of the run.
type logsFolder struct {
	Hint  string // proposed
	Path  string // chosen, "" for none
	Asked bool
}

type copyJob struct {
	Src, DestDir string
	Size         int64
	Label        string // filter and exposure
	Filter       string
	Exposure     float64 // seconds
	Keep         bool    // the original stays: another object of that night needs it, or Stay
	Stay         bool    // another program, or another night, still needs the original
}

// plan is what will be done, and what the user should know before accepting it.
type plan struct {
	Jobs     []copyJob
	Shared   bool // other objects of that night still need the flats and logs
	Warnings []warning
	Notes    []string
}

type warning struct {
	Text  string
	Files []string
}

// runSession asks for the logs, previews everything that will happen and,
// only after confirmation, creates the folders and transfers the files.
func runSession(reader *bufio.Reader, s session, logs *logsFolder) (done bool) {
	p := makePlan(reader, s, logs)
	showPreview(s, p)

	question := "Do it now?"
	if len(p.Jobs) == 0 {
		question = "Create only the folders?"
	}
	if !confirm(reader, question) {
		showNote("Canceled. Nothing was created or moved.")
		return false
	}
	fmt.Println()
	return carryOut(s, p)
}

// carryOut does what was previewed and accepted. It is the only way to it, from
// the terminal and from the window. done is false if anything was not moved.
func carryOut(s session, p plan) (done bool) {
	defer stayAwake()()
	if err := createFolders(s); err != nil {
		showError("Could not create the folders, so nothing was moved: %v", err)
		return false
	}
	showOK("Folders ready")
	if len(p.Jobs) > 0 {
		done = moveFiles(s.Root, lightsLast(p.Jobs))
	}
	if len(s.Folders) > 1 {
		if path, err := writeSessionsFile(s.Folders); err != nil {
			showWarning("The list of all the sessions was not written: %v", err)
		} else {
			showOK("This object is in %d places; all its nights are in:", len(s.Folders))
			showNote("%s", path)
		}
	}
	return done
}

// moveFiles runs the jobs, in that order, and writes them in the history.
func moveFiles(root string, jobs []copyJob) (done bool) {
	h, err := openHistory(root)
	if err != nil {
		showWarning("This transfer will not be in the history: %v", err)
	}
	done = runCopy(jobs, h)
	if err := h.close(); err != nil {
		showWarning("The history is incomplete: %v", err)
	}
	return done
}

// lightsLast puts the lights after the flats and logs. An object is offered while
// its lights are in the source, so a transfer that is interrupted can always be
// resumed with everything that it needs.
func lightsLast(jobs []copyJob) []copyJob {
	sorted := append([]copyJob{}, jobs...)
	isLight := func(j copyJob) bool { return filepath.Base(j.DestDir) == kindLight }
	sort.SliceStable(sorted, func(a, b int) bool { return !isLight(sorted[a]) && isLight(sorted[b]) })
	return sorted
}

// makePlan asks for the logs and returns what belongs to this session. It
// changes nothing.
func makePlan(reader *bufio.Reader, s session, logs *logsFolder) plan {
	p := chooseCaptures(reader, s, s.Captures)
	p.Notes = append(p.Notes, s.Notes...)
	if missing := withoutFlats(p.Jobs, filepath.Join(s.CapturePath, kindFlat)); len(missing) > 0 {
		p.Warnings = append(p.Warnings, warning{Text: "NO FLATS for: " + strings.Join(missing, ", ")})
	}
	addExposures(&p, s)
	if !logs.Asked {
		showStep("Logs", "Drag the folder. Enter: skip")
		logs.Path = askFolder(reader, "Logs folder", logs.Hint)
		logs.Asked = true
	}
	known := make(map[string]bool)
	if logs.Path != "" {
		for _, j := range findLogs(logs.Path, s) {
			j.Keep = j.Stay || p.Shared
			known[realPath(j.Src)] = true
			p.Jobs = append(p.Jobs, j)
		}
	}
	for _, j := range logsOfOthers(s) {
		if !known[realPath(j.Src)] {
			p.Jobs = append(p.Jobs, j)
		}
	}
	return p
}

// addExposures notes the time of these lights and, if there were others, the
// total of the object.
func addExposures(p *plan, s session) {
	now := make(exposures)
	for _, j := range p.Jobs {
		if filepath.Base(j.DestDir) == kindLight && j.Exposure > 0 {
			now[j.Filter] += j.Exposure
		}
	}
	if len(now) == 0 {
		return
	}
	total, err := existingExposures(s.Folders, p.Jobs)
	if err != nil {
		p.Notes = append(p.Notes, fmt.Sprintf("The total exposure is not known: %v", err))
		return
	}
	if len(total) == 0 {
		return
	}
	for filter, seconds := range now {
		total[filter] += seconds
	}
	p.Notes = append(p.Notes, "With what you already have: "+total.String())
}

// oneEquipment keeps the captures of a single camera and program, asking if the
// night has several. left counts the others.
func oneEquipment(reader *bufio.Reader, all []capture, night time.Time) (kept []capture, left int) {
	kept = all
	for _, by := range []struct {
		what string
		key  func(capture) string
	}{
		{"cameras", func(c capture) string { return c.Camera }},
		{"programs", func(c capture) string { return c.Program }},
	} {
		usable, others, _ := splitByNight(kept, night)
		if len(usable) == 0 {
			usable = others
		}
		if len(usable) == 0 {
			usable = kept
		}
		groups := groupBy(usable, by.key)
		if len(groups) == 0 {
			break
		}
		chosen := map[string]bool{groups[0].Name: true}
		if len(groups) > 1 {
			showWarning("There are captures from several %s:", by.what)
			if chosen = chooseGroups(reader, groups, nil, false); chosen == nil {
				return nil, len(all)
			}
		}
		kept = filter(kept, func(c capture) bool { return chosen[by.key(c)] })
	}
	return kept, len(all) - len(kept)
}

// sessionFolders lists every folder of the session.
func sessionFolders(s session) []string {
	var paths []string
	for _, name := range processingSubfolders {
		paths = append(paths, filepath.Join(s.TargetRoot, name))
	}
	for _, name := range captureSubfolders {
		paths = append(paths, filepath.Join(s.CapturePath, name))
	}
	for _, name := range rejectedSubfolders {
		paths = append(paths, filepath.Join(s.RejectedPath, name))
	}
	return paths
}

func createFolders(s session) error {
	for _, path := range sessionFolders(s) {
		if err := os.MkdirAll(path, 0755); err != nil {
			return err
		}
	}
	return nil
}

// showPreview shows what will happen, without changing anything.
func showPreview(s session, p plan) {
	showStep("Preview", "Nothing has changed yet")

	var lines []string
	leave := 0
	for _, kind := range []string{kindLight, kindFlat, "Logs"} {
		var size int64
		details := make(map[string]detail)
		count := 0
		for _, j := range p.Jobs {
			if filepath.Base(j.DestDir) != kind {
				continue
			}
			count++
			size += j.Size
			d := details[j.Label]
			details[j.Label] = detail{d.Count + 1, d.Seconds + j.Exposure}
			if !j.Keep {
				leave++
			}
		}
		lines = append(lines, kindLines(kind, count, size, details)...)
	}
	showPanel(filepath.Base(s.TargetRoot), nightLabel(s.Night), lines)

	newFolders := 0
	for _, path := range sessionFolders(s) {
		if _, err := os.Stat(path); err != nil {
			newFolders++
		}
	}
	cautions := destinationCautions(s, p.Jobs)
	fmt.Println()
	showNote("To: %s", s.CapturePath)
	showNote("%d new folders. %d files leave the source, each checked first if it is another drive.", newFolders, leave)
	fmt.Println()

	short := missingSpace(s, p.Jobs)
	if short > 0 {
		showWarning("NOT ENOUGH SPACE: %s are missing on the destination drive", formatSize(short))
	}
	for _, c := range cautions {
		showWarning("%s", c)
	}
	if p.Shared {
		showWarning("Flats and logs also stay in the source: other objects of that night need them")
	}
	for _, w := range p.Warnings {
		showWarning("%s", w.Text)
		showSome(w.Files)
	}
	for _, note := range p.Notes {
		showNote("%s", note)
	}
	if short > 0 || len(cautions)+len(p.Warnings)+len(p.Notes) > 0 || p.Shared {
		fmt.Println()
	}
}

// destinationCautions tells what is new and what is already at the destination.
func destinationCautions(s session, jobs []copyJob) (cautions []string) {
	for _, folder := range s.New {
		cautions = append(cautions, fmt.Sprintf("NEW folder: %s does not exist yet and will be created", folder))
	}
	existing, sameName := 0, 0
	if _, err := os.Stat(s.CapturePath); err == nil {
		_ = walkFiles(s.CapturePath, func(string, os.FileInfo) { existing++ })
	}
	for _, j := range jobs {
		if _, err := os.Lstat(filepath.Join(j.DestDir, filepath.Base(j.Src))); err == nil {
			sameName++
		}
	}
	if existing > 0 {
		cautions = append(cautions, fmt.Sprintf("This night already has %d files; they stay as they are", existing))
	}
	if sameName > 0 {
		cautions = append(cautions, fmt.Sprintf("%d names already exist there: skipped if identical, renamed if not", sameName))
	}
	return cautions
}

// missingSpace returns how many bytes do not fit in the destination drive, or 0.
// Files already on that drive need none.
func missingSpace(s session, jobs []copyJob) int64 {
	dir := s.CapturePath
	for {
		if _, err := os.Stat(dir); err == nil || dir == filepath.Dir(dir) {
			break
		}
		dir = filepath.Dir(dir)
	}
	var need int64
	drives := make(map[string]bool) // by source folder
	for _, j := range jobs {
		from := filepath.Dir(j.Src)
		if _, known := drives[from]; !known {
			drives[from] = sameDrive(from, dir)
		}
		if !drives[from] || j.Keep {
			need += j.Size
		}
	}
	free, ok := freeSpace(dir)
	if !ok || need <= free {
		return 0
	}
	return need - free
}

// detail is a filter and exposure of the preview.
type detail struct {
	Count   int
	Seconds float64
}

// kindLines has the totals of a type of file and a bar for each filter and
// exposure.
func kindLines(kind string, count int, size int64, details map[string]detail) []string {
	if count == 0 {
		return []string{paint(dim, fmt.Sprintf("○ %-8s none", kind))}
	}
	lines := []string{fmt.Sprintf("%s %s %s", paint(accent, "●"), paint(bold, fmt.Sprintf("%-8s %4d", kind, count)), paint(dim, formatSize(size)))}
	labels := make([]string, 0, len(details))
	for label := range details {
		if label != "" {
			labels = append(labels, label)
		}
	}
	sort.Strings(labels)
	for _, label := range labels {
		d := details[label]
		line := fmt.Sprintf("  %-18s %s %5s", clip(label, 18), gauge(float64(d.Count)/float64(count), 24), fmt.Sprintf("×%d", d.Count))
		if kind == kindLight && d.Seconds > 0 {
			line += fmt.Sprintf(" %9s", formatHours(d.Seconds))
		}
		lines = append(lines, line)
	}
	return lines
}

// askFolder asks for a folder, proposing hint if there is one. It returns ""
// for none.
func askFolder(reader *bufio.Reader, label, hint string) string {
	if hint == "" {
		return cleanPath(ask(reader, label), runtime.GOOS)
	}
	answer := ask(reader, label+" "+paint(dim, "[Enter: "+hint+"; 0: none]"))
	switch answer {
	case "":
		return hint
	case "0":
		return ""
	}
	return cleanPath(answer, runtime.GOOS)
}

// askCaptures accepts several folders, because ASIAIR may keep lights and
// flats apart. The offers are used with a single Enter. It also proposes the
// logs that go with the captures. Typing "all" shows the collection and asks
// again.
func askCaptures(reader *bufio.Reader, root string, loc *time.Location, offers []offer, logs *logsFolder, showAll func()) (all []capture, sources []string) {
	seen := make(map[string]bool)
	add := func(src string) {
		if contains(src, root) {
			showError("That folder contains the destination. Use the one with the originals")
			return
		}
		res, err := scanWithProgress(src, loc)
		if err != nil {
			showError("Could not read the whole folder, so it was not used: %v", err)
			return
		}
		sources = append(sources, src)
		added := 0
		for _, c := range res.Captures {
			if key := realPath(c.Path); !seen[key] {
				seen[key] = true
				all = append(all, c)
				added++
			}
		}
		showOK("%d captures found", added)
		if len(res.Unreadable) > 0 {
			showWarning("%d FITS files could not be read and will stay where they are:", len(res.Unreadable))
			showSome(res.Unreadable)
		}
		if len(res.Videos) > 0 {
			showNote("%s left there: only the window files them", plural(len(res.Videos), "video"))
		}
		if len(res.Seestar) > 0 {
			showNote("%s of a Seestar left there: only the window files them", plural(len(res.Seestar), "file"))
		}
		if res.Ignored > 0 {
			showNote("%d files that are not FITS were ignored", res.Ignored)
		}
		if res.Foreign > 0 {
			showWarning("%s in %s", plural(res.Foreign, "photo"), foreignAdvice)
		}
		if near := logsNear(src, res.Captures); near != "" && logs.Hint == "" {
			logs.Hint = near
		}
	}

	if len(offers) > 0 {
		answer := "all"
		for first := true; isAll(answer); first = false {
			if !first {
				showAll()
			}
			for i, o := range offers {
				showOption(i+1, o.String(), "")
			}
			showNote("Enter: 1    0: none    or drag another folder")
			answer = ask(reader, "Captures folder")
		}
		n, err := strconv.Atoi(answer)
		switch {
		case answer == "":
			n = 1
		case err == nil && n == 0:
			return nil, nil
		case err != nil || n < 1 || n > len(offers):
			n = 0
			add(cleanPath(answer, runtime.GOOS))
		}
		if n > 0 {
			logs.Hint = offers[n-1].Logs
			if !isFolder(logs.Hint) {
				logs.Hint = ""
			}
			for _, dir := range offers[n-1].Captures {
				add(dir)
			}
			if len(sources) == len(offers[n-1].Captures) {
				return all, sources
			}
		}
	}
	for {
		label := "Captures folder"
		if len(sources) > 0 {
			label = "Another one    "
		}
		answer := ask(reader, label)
		if isAll(answer) {
			showAll()
			continue
		}
		src := cleanPath(answer, runtime.GOOS)
		if src == "" {
			return all, sources
		}
		add(src)
	}
}

func isAll(answer string) bool { return strings.EqualFold(answer, "all") }

func scanWithProgress(src string, loc *time.Location) (scanResult, error) {
	live := newLiveLine()
	defer live.clear()
	return scanCaptures(src, loc, func(files int) {
		live.show(-1, fmt.Sprintf("Reading photos... %d", files))
	})
}

// rescan reads the folders again after a transfer. What cannot be read is not
// offered.
func rescan(sources []string, loc *time.Location) (all scanResult) {
	seen := make(map[string]bool)
	for _, src := range sources {
		if res, err := scanWithProgress(src, loc); err == nil {
			all.add(res, seen)
		}
	}
	return all
}

// add joins what another folder has. One can be inside of the other.
func (r *scanResult) add(more scanResult, seen map[string]bool) {
	isNew := func(path string) bool {
		key := realPath(path)
		was := seen[key]
		seen[key] = true
		return !was
	}
	r.Captures = append(r.Captures, filter(more.Captures, func(c capture) bool { return isNew(c.Path) })...)
	for _, v := range more.Videos {
		if isNew(v.Path) {
			r.Videos = append(r.Videos, v)
		}
	}
	for _, f := range more.Seestar {
		if isNew(f.Path) {
			r.Seestar = append(r.Seestar, f)
		}
	}
	r.Unreadable = append(r.Unreadable, more.Unreadable...)
	r.Ignored += more.Ignored
	r.Foreign += more.Foreign
}

// chooseCaptures keeps the lights and flats of this session, asking only when
// night, camera or object are ambiguous.
func chooseCaptures(reader *bufio.Reader, s session, all []capture) plan {
	var p plan
	if len(all) == 0 {
		return p
	}
	if doubtful := filter(all, func(c capture) bool { return c.Conflict && c.Night.Equal(s.Night) }); len(doubtful) > 0 {
		paths := make([]string, len(doubtful))
		for i, c := range doubtful {
			paths[i] = fmt.Sprintf("%s (inside: %s)", c.Path, c.Kind)
		}
		p.Warnings = append(p.Warnings, warning{
			fmt.Sprintf("%d left out: inside they say one type, but their folder or name another", len(doubtful)), paths})
	}
	all = filter(all, func(c capture) bool { return !c.Conflict })
	tonight, otherNights, other := splitByNight(all, s.Night)

	cameras := groupBy(tonight, func(c capture) string { return c.Camera })
	if len(cameras) > 1 {
		showWarning("There are captures from several cameras:")
		camera := chooseGroups(reader, cameras, nil, false)
		if camera == nil {
			return plan{}
		}
		tonight = filter(tonight, func(c capture) bool { return camera[c.Camera] })
	}
	if len(tonight) > 0 {
		used, folder := zwoModel(tonight[0].Camera), zwoModel(s.BaseDir)
		if used != "" && folder != "" && used != folder {
			showWarning("These captures are from the %s, but this folder is for the %s", used, folder)
			if !confirm(reader, "Use them anyway?") {
				return plan{}
			}
		}
	}

	lights := filter(tonight, func(c capture) bool { return c.Kind == kindLight })
	flats := filter(tonight, func(c capture) bool { return c.Kind == kindFlat })

	isShort := func(c capture) bool { return c.Exposure > 0 && c.Exposure < shortLight }
	if short := filter(lights, isShort); len(short) > 0 {
		showWarning("%d lights last less than %d s (%s). They could be flats", len(short), shortLight, describe(groupBy(short, filterAndExposure)))
		if !confirm(reader, "Move them as Lights?") {
			p.Notes = append(p.Notes, fmt.Sprintf("Left out: %d very short lights", len(short)))
			lights = filter(lights, func(c capture) bool { return !isShort(c) })
		}
	}

	objects := groupBy(lights, func(c capture) string { return c.Object })
	if len(objects) > 1 {
		chosen := onlyThisObject(objects, s.Names)
		if chosen == nil {
			showWarning("Several objects were captured that night:")
			chosen = chooseGroups(reader, objects, func(name string) bool { return matchesObject(name, s.Names) }, true)
		}
		lights = filter(lights, func(c capture) bool { return chosen[c.Object] })
		p.Shared = len(chosen) < len(objects)
	}

	// A known object that is not the one typed is probably a mistake.
	if wrong := groupBy(filter(lights, func(c capture) bool {
		return !matchesObject(c.Object, s.Names) && len(lookupCatalog(c.Object)) > 0
	}), func(c capture) string { return c.Object }); len(objects) == 1 && len(wrong) > 0 {
		showWarning("The files say the object is %s, but you typed %s", wrong[0].Name, s.Names[0])
		if !confirm(reader, "Use them anyway?") {
			return plan{}
		}
	}

	if unknown := groupBy(filter(lights, func(c capture) bool { return !matchesObject(c.Object, s.Names) }),
		func(c capture) string { return c.Object }); len(unknown) > 0 {
		p.Notes = append(p.Notes, "Object name in the files: "+describe(unknown))
	}
	if guessed := filter(tonight, func(c capture) bool { return c.Guessed }); len(guessed) > 0 {
		p.Warnings = append(p.Warnings, warning{
			Text: fmt.Sprintf("%d files do not say their type; it was taken from their folder or name", len(guessed))})
	}
	if other > 0 {
		p.Notes = append(p.Notes, fmt.Sprintf("Left out: %d of other types (darks, bias, snapshots)", other))
	}
	if len(otherNights) > 0 {
		if len(tonight) == 0 {
			p.Warnings = append(p.Warnings, warning{"No photos from this night. Is the date right? There are from:", nightsFound(otherNights)})
		} else {
			p.Notes = append(p.Notes, fmt.Sprintf("Left out: %d from other nights", len(otherNights)))
		}
	}

	// Flats are often taken the next afternoon.
	if extra := filter(otherNights, func(c capture) bool {
		return c.Kind == kindFlat && (len(lights) == 0 || c.Camera == lights[0].Camera)
	}); len(flats) == 0 && len(extra) > 0 {
		showWarning("No flats from that night, but there are from others:")
		key := func(c capture) string { return nightLabel(c.Night) }
		chosen := chooseGroups(reader, groupBy(extra, key), nil, true)
		flats = filter(extra, func(c capture) bool { return chosen[key(c)] })
	}

	for _, c := range append(lights, flats...) {
		p.Jobs = append(p.Jobs, copyJob{
			Src:      c.Path,
			Label:    filterAndExposure(c),
			Filter:   c.Filter,
			Exposure: c.Exposure,
			DestDir:  filepath.Join(s.CapturePath, c.Kind),
			Size:     c.Size,
			Keep:     p.Shared && c.Kind == kindFlat,
		})
	}
	return p
}

// onlyThisObject returns the groups of the user's object if all the others are
// certainly different objects, or nil if the user has to decide.
func onlyThisObject(objects []group, names []string) map[string]bool {
	chosen := make(map[string]bool)
	for _, g := range objects {
		if matchesObject(g.Name, names) {
			chosen[g.Name] = true
		} else if len(lookupCatalog(g.Name)) == 0 {
			return nil
		}
	}
	if len(chosen) == 0 {
		return nil
	}
	return chosen
}

// splitByNight separates lights and flats of the night from the rest, and
// counts the files of other types.
func splitByNight(all []capture, night time.Time) (tonight, otherNights []capture, other int) {
	for _, c := range all {
		switch {
		case c.Kind == kindOther:
			other++
		case c.Night.Equal(night):
			tonight = append(tonight, c)
		default:
			otherNights = append(otherNights, c)
		}
	}
	return tonight, otherNights, other
}

// nightsFound lists the nights of the captures, the most recent first.
func nightsFound(captures []capture) []string {
	counts := make(map[time.Time]int)
	for _, c := range captures {
		counts[c.Night]++
	}
	nights := make([]time.Time, 0, len(counts))
	for night := range counts {
		nights = append(nights, night)
	}
	sort.Slice(nights, func(i, j int) bool { return nights[i].After(nights[j]) })
	lines := make([]string, len(nights))
	for i, night := range nights {
		lines[i] = fmt.Sprintf("%s: %d files", nightLabel(night), counts[night])
	}
	return lines
}

// nightLabel names a night like its folder, e.g. "Night_12 Mar 2026, 11 to 12".
func nightLabel(night time.Time) string {
	if night.IsZero() {
		return "unknown date"
	}
	d := folderDate(night)
	return fmt.Sprintf("Night_%02d %s %d, %d to %d", d.Day(), monthNames[int(d.Month())], d.Year(), night.Day(), d.Day())
}

// matchesObject compares a name from a file with the ones the user's object is
// known by, ignoring spaces, case and punctuation.
func matchesObject(name string, known []string) bool {
	n := nameKey(name)
	for _, k := range known {
		if n != "" && n == nameKey(k) {
			return true
		}
	}
	return false
}

type group struct {
	Name  string
	Count int
}

func groupBy(captures []capture, key func(capture) string) []group {
	counts := make(map[string]int)
	for _, c := range captures {
		counts[key(c)]++
	}
	groups := make([]group, 0, len(counts))
	for name, n := range counts {
		groups = append(groups, group{name, n})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	return groups
}

func filter(captures []capture, keep func(capture) bool) []capture {
	var out []capture
	for _, c := range captures {
		if keep(c) {
			out = append(out, c)
		}
	}
	return out
}

func describe(groups []group) string {
	parts := make([]string, len(groups))
	for i, g := range groups {
		parts[i] = fmt.Sprintf("%s ×%d", displayName(g.Name), g.Count)
	}
	return strings.Join(parts, ", ")
}

func displayName(name string) string {
	if name == "" {
		return "no name"
	}
	return name
}

func filterName(name string) string {
	if name == "" {
		return "unknown filter" // the photo does not say it, which is not the same as none
	}
	return name
}

// shortLight is the exposure, in seconds, under which a light is suspicious.
const shortLight = 5

func filterAndExposure(c capture) string {
	name := filterName(c.Filter)
	if c.Exposure > 0 {
		name += fmt.Sprintf(" %.3gs", c.Exposure)
	}
	return name
}

// chooseGroups lets the user pick by number. Groups accepted by suggested are
// the default; without a default, an answer is required ("0" means none).
func chooseGroups(reader *bufio.Reader, groups []group, suggested func(string) bool, several bool) map[string]bool {
	var defaults []string
	for i, g := range groups {
		showOption(i+1, displayName(g.Name), fmt.Sprintf("%d files", g.Count))
		if suggested != nil && suggested(g.Name) {
			defaults = append(defaults, strconv.Itoa(i+1))
		}
	}
	showOption(0, "None", "")
	q := question{Kind: "one", Label: "Choose one", Default: strings.Join(defaults, ",")}
	if several {
		q.Kind, q.Label = "several", "Choose one or more, e.g. 1,2"
	}
	for {
		answer := askQuestion(reader, q)
		if answer == "" {
			answer = q.Default
		}
		if answer == "0" {
			return nil
		}
		if chosen, ok := parseChoice(answer, groups); ok && (several || len(chosen) == 1) {
			return chosen
		}
		showError("Type one of the numbers above")
	}
}

func parseChoice(answer string, groups []group) (map[string]bool, bool) {
	chosen := make(map[string]bool)
	for _, field := range strings.FieldsFunc(answer, func(r rune) bool { return r == ',' || r == ' ' }) {
		n, err := strconv.Atoi(field)
		if err != nil || n < 1 || n > len(groups) {
			return nil, false
		}
		chosen[groups[n-1].Name] = true
	}
	return chosen, len(chosen) > 0
}

func findLogs(src string, s session) []copyJob {
	if pathsOverlap(src, s.TargetRoot) {
		showError("That folder is, or contains, the destination. Logs were skipped")
		return nil
	}
	var jobs []copyJob
	skipped := 0
	err := walkFiles(src, func(path string, info os.FileInfo) {
		switch strings.ToLower(filepath.Ext(path)) {
		case ".log", ".txt":
		default:
			return
		}
		if covers, others := logOfNight(path, info.ModTime(), s.Night); covers {
			jobs = append(jobs, copyJob{Src: path, DestDir: filepath.Join(s.CapturePath, "Logs"), Size: info.Size(), Stay: others})
		} else {
			skipped++
		}
	})
	if err != nil {
		showError("Could not read the whole folder, so it was not used: %v", err)
		return nil
	}
	showOK("%d logs from that night, %d from others left out", len(jobs), skipped)
	return jobs
}

const removingText = "Removing checked originals"

// runCopy transfers every job and reports exactly what happened. Originals are
// removed at the end, and only those found identical at destination.
func runCopy(jobs []copyJob, h *history) (ok bool) {
	var total int64
	for _, j := range jobs {
		total += j.Size
	}
	var done, renamed, same int
	var bytes int64
	var failures, left []string
	type verified struct {
		src, dest string
		before    os.FileInfo
	}
	var originals []verified
	live := newLiveLine()
	current := 0
	progress := func(n int64) {
		bytes += n
		live.show(float64(bytes)/float64(max(total, 1)), transferText(current, len(jobs), bytes, total, time.Since(live.start)))
	}
	for i, j := range jobs {
		current = i + 1
		before, err := os.Stat(j.Src)
		var dest string
		var status copyStatus
		if err == nil {
			dest, status, err = transfer(j.Src, j.DestDir, j.Keep, progress)
		}
		if err == nil && status != moved && !j.Keep {
			originals = append(originals, verified{j.Src, dest, before})
		}
		what := map[copyStatus]string{moved: "moved", alreadyThere: "already there"}[status]
		if what == "" {
			what = "copied"
		}
		if err != nil {
			what = "FAILED"
		}
		h.add(what, j.Src, dest, err)
		switch {
		case err != nil:
			failures = append(failures, fmt.Sprintf("%s: %v", j.Src, err))
		case status == alreadyThere:
			same++
		case status == moved:
			renamed++
		default:
			done++
		}
	}

	removed := 0
	for i, o := range originals {
		live.show(float64(i)/float64(len(originals)), removingText)
		if err := removeOriginal(o.src, o.dest, o.before); err != nil {
			left = append(left, fmt.Sprintf("%s: %v", o.src, err))
			h.add("original kept", o.src, o.dest, err)
		} else {
			h.add("original removed", o.src, o.dest, nil)
			removed++
		}
	}

	live.clear()
	if len(failures) == 0 {
		showSection("DONE", fmt.Sprintf("%d files, %s in %s", len(jobs), formatSize(total), formatTime(time.Since(live.start))))
	} else {
		showSection("FINISHED WITH ERRORS", "nothing was lost")
	}
	if done > 0 {
		showOK("%d files copied and verified", done)
	}
	if renamed > 0 {
		showOK("%d files moved", renamed)
	}
	if same > 0 {
		showOK("%d were already there, identical", same)
	}
	if removed > 0 {
		showOK("%d originals removed from the source", removed)
	}
	if len(left) > 0 {
		showWarning("%d originals were kept, because they or their copies could not be checked again:", len(left))
		showSome(left)
	}
	if len(failures) > 0 {
		showError("%d files were NOT moved; their originals are still in place:", len(failures))
		for _, f := range failures {
			showNote("%s", f)
		}
		showNote("Run the program again to retry them.")
	}
	return len(failures)+len(left) == 0
}
