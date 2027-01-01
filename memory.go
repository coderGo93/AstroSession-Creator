package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

// offer is a set of capture folders that can be used with a single Enter.
type offer struct {
	Captures []string `json:"captures"`
	Logs     string   `json:"logs,omitempty"`
}

func (o offer) String() string { return strings.Join(o.Captures, " + ") }

// memory is what this computer remembers between sessions, the last used
// first. Losing it only means dragging the folders again, so its errors are
// never fatal.
type memory struct {
	Recent  []offer `json:"recent"`
	Library string  `json:"library,omitempty"` // last one used by the window
	Spare   string  `json:"spare,omitempty"`   // folder of the second copy
	path    string
}

const maxRecent = 4 // N.I.N.A., ASIAIR and some more

// memoryPath is in the user's settings and not in the drive, because the
// folders are different in each computer.
func memoryPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "AstroSession", "folders.json")
}

func loadMemory(path string) memory {
	var m memory
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &m) != nil {
		m = memory{}
	}
	m.path = path
	return m
}

// remember puts the folders first and saves the list.
func (m *memory) remember(used offer) {
	if len(used.Captures) == 0 {
		return
	}
	recent := []offer{used}
	for _, o := range m.Recent {
		if !reflect.DeepEqual(o.Captures, used.Captures) && len(recent) < maxRecent {
			recent = append(recent, o)
		} else if used.Logs == "" && reflect.DeepEqual(o.Captures, used.Captures) {
			recent[0].Logs = o.Logs
		}
	}
	m.Recent = recent
	m.save()
}

func (m *memory) save() {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil || m.path == "" || os.MkdirAll(filepath.Dir(m.path), 0755) != nil {
		return
	}
	_ = os.WriteFile(m.path, data, 0644)
}

// offers lists the connected ASIAIR drives, the remembered folders that exist
// now, and where N.I.N.A. saves. None of them contains the destination.
func (m memory) offers(drives, nina []string, root string) []offer {
	var all []offer
	seen := make(map[string]bool)
	add := func(o offer) {
		for _, dir := range o.Captures {
			if !isFolder(dir) || contains(dir, root) {
				return
			}
		}
		if len(o.Captures) > 0 && !seen[o.String()] {
			seen[o.String()] = true
			all = append(all, o)
		}
	}
	for _, dir := range drives {
		add(offer{Captures: []string{dir}})
	}
	for _, o := range m.Recent {
		add(o)
	}
	for _, dir := range nina {
		add(offer{Captures: []string{dir}})
	}
	return all
}

// finder looks for a connected ASIAIR once at a time, in the background. A drive
// may take long to answer, as when macOS asks for permission to use it.
type finder struct {
	mu      sync.Mutex
	known   []string
	looked  bool // known is an answer
	looking chan struct{}
}

// find waits for the first answer, but not long. Later it gives the last answer
// unless a new one comes at once.
func (f *finder) find(drives func() []string) []string {
	f.mu.Lock()
	looking := f.looking
	if looking == nil {
		looking = make(chan struct{})
		f.looking = looking
		go func() {
			found := findASIAIR(drives, time.Minute)
			f.mu.Lock()
			f.known, f.looked, f.looking = found, true, nil
			f.mu.Unlock()
			close(looking)
		}()
	}
	wait := 2 * time.Second
	if f.looked {
		wait = 200 * time.Millisecond
	}
	f.mu.Unlock()
	select {
	case <-looking:
	case <-time.After(wait):
		f.mu.Lock()
		f.looked = true // the next ones do not wait as long
		f.mu.Unlock()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.known
}

// findASIAIR looks in the connected drives for the folders that ASIAIR and Seestar
// write.
// It gives up after a while, because a network drive may not answer.
func findASIAIR(drives func() []string, wait time.Duration) []string {
	result := make(chan []string, 1)
	go func() {
		var found []string
		for _, drive := range drives() {
			candidates := []string{drive}
			names, _ := visibleFolders(drive)
			for _, name := range names {
				candidates = append(candidates, filepath.Join(drive, name))
			}
			for _, dir := range candidates {
				if writtenByASIAIR(dir) || isSeestarWorks(dir) {
					found = append(found, dir)
				}
			}
		}
		result <- found
	}()
	select {
	case found := <-result:
		return found
	case <-time.After(wait):
		return nil
	}
}

// writtenByASIAIR reports whether dir has an Autorun or Plan folder with the
// photos by type inside. Its place in the drive depends on the ASIAIR version.
func writtenByASIAIR(dir string) bool {
	names, _ := visibleFolders(dir)
	for _, name := range names {
		if !strings.EqualFold(name, "Autorun") && !strings.EqualFold(name, "Plan") {
			continue
		}
		inside, _ := visibleFolders(filepath.Join(dir, name))
		for _, kind := range inside {
			if k := kindFromPath(kind + "/x"); k != "" {
				return true
			}
		}
	}
	return false
}

// logsNear returns the folder where the program that wrote dir keeps its logs,
// or "" if it is not known.
func logsNear(dir string, captures []capture) string {
	names, _ := visibleFolders(dir)
	for _, name := range names {
		if strings.EqualFold(name, "log") || strings.EqualFold(name, "logs") {
			return filepath.Join(dir, name)
		}
	}
	// N.I.N.A. on Windows
	if data := ninaData(); data != "" && len(captures) > 0 && captures[0].Program != programASIAIR {
		if logs := filepath.Join(data, "Logs"); isFolder(logs) {
			return logs
		}
	}
	return ""
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return path != "" && err == nil && info.IsDir()
}
