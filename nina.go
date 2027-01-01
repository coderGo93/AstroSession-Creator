package main

import (
	"os"
	"path/filepath"
	"strings"
)

// ninaProfile is what matters of a profile of N.I.N.A., a file written by its
// Profile.cs and ImageFileSettings.cs.
type ninaProfile struct {
	Name        string `xml:"Name"`
	LastUsed    string `xml:"LastUsed"` // ISO 8601, so it sorts as text
	Folder      string `xml:"ImageFileSettings>FilePath"`
	Format      string `xml:"ImageFileSettings>FileType"`
	Compression string `xml:"ImageFileSettings>FITSCompressionType"`

	Sequences string `xml:"SequenceSettings>DefaultSequenceFolder"`
	Templates string `xml:"SequenceSettings>SequencerTemplatesFolder"`
	Targets   string `xml:"SequenceSettings>SequencerTargetsFolder"`

	Camera string `xml:"CameraSettings>Id"`
	Gain   string `xml:"CameraSettings>Gain"`
	Offset string `xml:"CameraSettings>Offset"`

	Focal string `xml:"TelescopeSettings>FocalLength"`
	Ratio string `xml:"TelescopeSettings>FocalRatio"`

	Filters []struct {
		Name   string `xml:"_name"`
		Offset string `xml:"_focusOffset"`
	} `xml:"FilterWheelSettings>FilterWheelFilters>FilterInfo"`

	UseOffsets  string `xml:"FocuserSettings>UseFilterWheelOffsets"`
	Backlash    string `xml:"FocuserSettings>BacklashCompensationModel"`
	BacklashIn  string `xml:"FocuserSettings>BacklashIn"`
	BacklashOut string `xml:"FocuserSettings>BacklashOut"`

	Solver   string `xml:"PlateSolveSettings>PlateSolverType"`
	ASTAP    string `xml:"PlateSolveSettings>ASTAPLocation"`
	Attempts string `xml:"PlateSolveSettings>NumberOfAttempts"`

	Latitude  string `xml:"AstrometrySettings>Latitude"`
	Longitude string `xml:"AstrometrySettings>Longitude"`
	Horizon   string `xml:"AstrometrySettings>HorizonFilePath"`

	Recenter       string `xml:"MeridianFlipSettings>Recenter"`
	FocusAfterFlip string `xml:"MeridianFlipSettings>AutoFocusAfterFlip"`
	SideOfPier     string `xml:"MeridianFlipSettings>UseSideOfPier"`

	Dither   string `xml:"GuiderSettings>DitherPixels"`
	DitherRA string `xml:"GuiderSettings>DitherRAOnly"`

	Plugged struct {
		Inner string `xml:",innerxml"`
	} `xml:"ApplicationSettings>SelectedPluggableBehaviors"`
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
	profiles, _ := readProfiles(data)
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
