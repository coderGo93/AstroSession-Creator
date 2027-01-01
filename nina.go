package main

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ninaProfile is what matters of a profile of N.I.N.A., a file written by its
// Profile.cs and ImageFileSettings.cs.
type ninaProfile struct {
	LastUsed string `xml:"LastUsed"` // ISO 8601, so it sorts as text
	Folder   string `xml:"ImageFileSettings>FilePath"`
}

// ninaData is the folder where N.I.N.A. keeps its profiles and logs, or "" if
// this computer does not have it.
func ninaData() string {
	local := os.Getenv("LOCALAPPDATA") // only on Windows, like N.I.N.A.
	if local == "" || !isFolder(filepath.Join(local, "NINA")) {
		return ""
	}
	return filepath.Join(local, "NINA")
}

// findNINA returns the folders where N.I.N.A. saves its photos, that of the
// last used profile first. It only reads the profiles; one that cannot be read
// just means choosing the folder by hand.
func findNINA() []string {
	data := ninaData()
	if data == "" {
		return nil
	}
	files, _ := filepath.Glob(filepath.Join(data, "Profiles", "*.profile"))
	var profiles []ninaProfile
	for _, file := range files {
		var p ninaProfile
		if text, err := os.ReadFile(file); err == nil && xml.Unmarshal(text, &p) == nil {
			profiles = append(profiles, p)
		}
	}
	sort.SliceStable(profiles, func(i, j int) bool { return profiles[i].LastUsed > profiles[j].LastUsed })
	var folders []string
	seen := make(map[string]bool)
	for _, p := range profiles {
		dir := filepath.Clean(strings.TrimSpace(p.Folder))
		if p.Folder == "" || !filepath.IsAbs(dir) || !isFolder(dir) || seen[realPath(dir)] {
			continue
		}
		seen[realPath(dir)] = true
		folders = append(folders, dir)
	}
	return folders
}
