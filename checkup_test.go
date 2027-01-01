package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// profileXML is a profile as N.I.N.A. writes it, with all in order.
const profileXML = `<?xml version="1.0" encoding="utf-8"?>
<Profile xmlns:i="http://www.w3.org/2001/XMLSchema-instance" xmlns="http://schemas.datacontract.org/2004/07/NINA.Profile">
<ApplicationSettings><Culture>en-GB</Culture><SelectedPluggableBehaviors xmlns:d3p1="http://schemas.datacontract.org/2004/07/System.Collections.Generic">
<d3p1:KeyValuePairOfstringstring><d3p1:key>NINA.Image.Interfaces.IStarDetection</d3p1:key><d3p1:value>NINA.Joko.Plugins.HocusFocus.StarDetection.HocusFocusStarDetection</d3p1:value></d3p1:KeyValuePairOfstringstring>
<d3p1:KeyValuePairOfstringstring><d3p1:key>NINA.WPF.Base.Interfaces.IAutoFocusVMFactory</d3p1:key><d3p1:value>NINA.Joko.Plugins.HocusFocus.AutoFocus.HocusFocusVMFactory</d3p1:value></d3p1:KeyValuePairOfstringstring>
</SelectedPluggableBehaviors></ApplicationSettings>
<AstrometrySettings><HorizonFilePath>{dir}/horizon.txt</HorizonFilePath><Latitude>10</Latitude><Longitude>10</Longitude></AstrometrySettings>
<CameraSettings><Gain>100</Gain><Id>ZWO ASI2600MC Pro</Id><Offset>50</Offset></CameraSettings>
<FilterWheelSettings><FilterWheelFilters xmlns:d3p1="http://schemas.datacontract.org/2004/07/NINA.Core.Model.Equipment">
<d3p1:FilterInfo><d3p1:_focusOffset>0</d3p1:_focusOffset><d3p1:_name>Triband</d3p1:_name></d3p1:FilterInfo>
<d3p1:FilterInfo><d3p1:_focusOffset>12</d3p1:_focusOffset><d3p1:_name>HaOIII</d3p1:_name></d3p1:FilterInfo>
</FilterWheelFilters><Id>EFW</Id></FilterWheelSettings>
<FocuserSettings><BacklashCompensationModel>OVERSHOOT</BacklashCompensationModel><BacklashIn>0</BacklashIn><BacklashOut>100</BacklashOut><UseFilterWheelOffsets>true</UseFilterWheelOffsets></FocuserSettings>
<GuiderSettings><DitherPixels>5</DitherPixels><DitherRAOnly>false</DitherRAOnly></GuiderSettings>
<ImageFileSettings><FITSCompressionType>NONE</FITSCompressionType><FilePath>{dir}</FilePath><FileType>FITS</FileType></ImageFileSettings>
<LastUsed>{used}</LastUsed>
<MeridianFlipSettings><AutoFocusAfterFlip>true</AutoFocusAfterFlip><Recenter>true</Recenter><UseSideOfPier>true</UseSideOfPier></MeridianFlipSettings>
<Name>{name}</Name>
<PlateSolveSettings><ASTAPLocation>{dir}/astap.exe</ASTAPLocation><NumberOfAttempts>3</NumberOfAttempts><PlateSolverType>ASTAP</PlateSolverType></PlateSolveSettings>
<TelescopeSettings><FocalLength>2032</FocalLength><FocalRatio>10</FocalRatio></TelescopeSettings>
</Profile>`

type ninaHere struct {
	t         *testing.T
	d         drive
	dir, data string
}

// newNINA has N.I.N.A. in this computer, bias of one camera and two photos.
func newNINA(t *testing.T) ninaHere {
	t.Helper()
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	n := ninaHere{t, newDrive(t), filepath.ToSlash(t.TempDir()), filepath.Join(local, "NINA")}
	for _, name := range []string{"horizon.txt", "astap.exe"} {
		writeFile(t, filepath.Join(n.dir, name), "x")
	}
	how := []string{"GAIN    = 100", "OFFSET  = 50", "SET-TEMP= -5.", "DATE-LOC= '2026-03-01T22:00:00'"}
	beside := filepath.Dir(filepath.Join(n.d.root, filepath.FromSlash(strings.TrimSuffix(ninaDir, "/"))))
	writeFITS(t, filepath.Join(beside, "Bias", "b.fits"), "b", append(how, "IMAGETYP= 'BIAS'", "EXPTIME = 0.001")...)
	for i, filter := range []string{"Triband", "HaOIII"} {
		writeFITS(t, filepath.Join(beside, "Objects", "M101", "2026", "Mar", "Night_02", "Lights", fmt.Sprint(i, ".fits")), filter, append(how, "IMAGETYP= 'LIGHT'", "EXPTIME = 300.", "FILTER  = '"+filter+"'")...)
	}
	writeFile(t, filepath.Join(n.d.root, libraryName, checksFile), `{"Done": {"copy": "2026-03-12", "verify": "2026-03-01"}}`)
	for _, plugin := range []string{"Hocus Focus/NINA.Joko.Plugins.HocusFocus.dll", "Three Point Polar Alignment/NINA.Plugins.PolarAlignment.dll"} {
		writeFile(t, filepath.Join(n.data, "Plugins", "3.0.0", filepath.FromSlash(plugin)), "x")
	}
	return n
}

func (n ninaHere) profile(name string, changes ...string) {
	n.t.Helper()
	text := strings.NewReplacer("{dir}", n.dir, "{name}", name, "{used}", "2026-03-0"+fmt.Sprint(len(name)%9+1)+"T10:00:00").Replace(profileXML)
	for i := 0; i < len(changes); i += 2 {
		if !strings.Contains(text, changes[i]) {
			n.t.Fatalf("not in the profile: %s", changes[i])
		}
		text = strings.Replace(text, changes[i], changes[i+1], 1)
	}
	writeFile(n.t, filepath.Join(n.data, "Profiles", name+".profile"), text)
}

func (n ninaHere) desk() *desk {
	n.t.Helper()
	w, _ := n.d.window("")
	must[Collection](n.t)(w.Collection())
	return w
}

func short(checks []Check) (all []string) {
	for _, c := range checks {
		line := c.Title + ": " + c.Now
		if c.Want != "" {
			line += " > " + c.Want
		}
		if len(c.In) > 0 {
			line += " in " + strings.Join(c.In, ", ")
		}
		all = append(all, line)
	}
	return all
}

func TestCheckupOfAProfile(t *testing.T) {
	good := newNINA(t)
	good.profile("EdgeHD8_f10_2600MC")
	before := tree(t, good.data)
	c := must[Checkup](t)(good.desk().Checkup())
	if len(c.Fix)+len(c.Better) > 0 || !c.NINA || c.Problem != "" || len(c.Fine) < 15 {
		t.Fatalf("all is in order: fix %q, better %q, fine %q, %q", short(c.Fix), short(c.Better), c.Fine, c.Problem)
	}
	if !reflect.DeepEqual(before, tree(t, good.data)) {
		t.Error("the folder of N.I.N.A. changed")
	}

	for _, one := range []struct{ from, to, fix, better string }{
		{"{dir}</FilePath>", "{dir}/gone</FilePath>", "Photos folder: Not found", ""},
		{">FITS<", ">XISF<", "Photo format: XISF > FITS", ""},
		{">NONE<", ">RICE<", "FITS compression: RICE > None", ""},
		{"<FocalLength>2032", "<FocalLength>NaN", "Focal length: Empty", ""},
		{"<FocalRatio>10", "<FocalRatio>7", "Focal ratio: f/7 > f/10", ""},
		{"<FocalRatio>10", "<FocalRatio>10.2", "", ""}, // as measured
		{"<Gain>100", "<Gain>0", "ASI2600MC Pro gain: 0 > 100", ""},
		{"<Gain>100", "<Gain>-1", "", ""}, // N.I.N.A. leaves that of the camera
		{"<Offset>50", "<Offset>30", "ASI2600MC Pro offset: 30 > 50", ""},
		{"ZWO ASI2600MC Pro", "ZWO ASI585MC Pro #2", "", "ASI585MC Pro low noise: Gain 100 > 200 or more"}, // it has no bias yet
		{">HaOIII<", ">HaO3<", "", "Filter name: HaO3 > HaOIII"},
		{"<d3p1:_focusOffset>12", "<d3p1:_focusOffset>0", "Focus of each filter: All are 0", ""},
		{"astap.exe", "gone.exe", "ASTAP: Not found", ""},
		{"<NumberOfAttempts>3", "<NumberOfAttempts>1", "", "Attempts to center: 1 > 3"},
		{"10</Latitude><Longitude>10", "0</Latitude><Longitude>0", "Your location: Empty", ""},
		{"horizon.txt", "gone.txt", "Horizon file: Not found", ""},
		{"{dir}/horizon.txt", "", "", "Horizon: None"},
		{"<Recenter>true", "<Recenter>false", "Center after the flip: Off > On", ""},
		{"<AutoFocusAfterFlip>true", "<AutoFocusAfterFlip>false", "", "Focus after the flip: Off > On"},
		{"<UseSideOfPier>true", "<UseSideOfPier>false", "", "Use side of pier: Off > On"},
		{"<DitherPixels>5", "<DitherPixels>0", "Dither: 0 pixels", ""},
		{"<DitherRAOnly>false", "<DitherRAOnly>true", "", "Dither only in RA: On > Off"},
		{">OVERSHOOT<", ">ABSOLUTE<", "", "Backlash method: Absolute > Overshoot"},
		{"<BacklashIn>0", "<BacklashIn>50", "Backlash in and out: 50 and 100 > One of them 0", ""},
		{"HocusFocus.StarDetection.HocusFocusStarDetection", "Other", "Hocus Focus: Not in use", ""},
	} {
		n := newNINA(t)
		n.profile("EdgeHD8_f10_2600MC", strings.ReplaceAll(one.from, "{dir}", n.dir), strings.ReplaceAll(one.to, "{dir}", n.dir))
		c := must[Checkup](t)(n.desk().Checkup())
		if fix, better := strings.Join(short(c.Fix), "; "), strings.Join(short(c.Better), "; "); fix != one.fix || better != one.better {
			t.Errorf("%s:\n fix %q, want %q\n better %q, want %q", one.to, fix, one.fix, better, one.better)
		}
	}
}

func TestCheckupJoinsTheProfiles(t *testing.T) {
	n := newNINA(t)
	n.profile("EdgeHD8_f10_2600MC", "<Recenter>true", "<Recenter>false", "<DitherPixels>5", "<DitherPixels>0")
	n.profile("EdgeHD8_0.7x_2600MC", "<Recenter>true", "<Recenter>false", "<FocalRatio>10", "<FocalRatio>7") // still the focal length without it
	n.profile("Default", ">ZWO ASI2600MC Pro<", ">No_Device<", "<FocalLength>2032", "<FocalLength>NaN")      // never used
	writeFile(t, filepath.Join(n.data, "Profiles", "bad.profile"), "<Profile><Na")
	c := must[Checkup](t)(n.desk().Checkup())
	got := short(c.Fix)
	slices.Sort(got)
	want := []string{"Center after the flip: Off > On", "Dither: 0 pixels in EdgeHD8_f10_2600MC", "Focal length: 2032 mm > 1422 mm in EdgeHD8_0.7x_2600MC"}
	if !reflect.DeepEqual(got, want) || len(c.Profiles) != 2 || !strings.Contains(c.Problem, "1 profile") {
		t.Errorf("fix %q, profiles %q, problem %q", got, c.Profiles, c.Problem)
	}
	if slices.Contains(c.Fine, "Dither") || !slices.Contains(c.Fine, "ASTAP") {
		t.Errorf("fine in only one of them: %q", c.Fine)
	}
}

func TestCheckupPlugins(t *testing.T) {
	n := newNINA(t)
	n.profile("EdgeHD8_f10_2600MC")
	add := func(path string) {
		writeFile(t, filepath.Join(n.data, "Plugins", filepath.FromSlash(path)), "x")
	}
	for _, path := range []string{"2.0.0/Orbitals/a.dll", "3.0.0/Touch 'N' Stars/TouchNStars.dll", "3.0.0/Lens AF/a.dll", "3.0.0/BahtiFocus/a.dll", "3.0.0/Discord Alert/a.dll", "3.0.0/ARIS/a.dll", "3.0.0/Mine/a.dll", "3.0.0/Sequencer Powerups/When.dll"} {
		add(path)
	}
	if err := os.MkdirAll(filepath.Join(n.data, "Plugins", "3.0.0", "Livestack"), 0755); err != nil { // removed
		t.Fatal(err)
	}
	d := n.desk()
	d.now = func() time.Time { return time.Date(2026, 12, 31, 12, 0, 0, 0, testZone) }
	c := must[Checkup](t)(d.Checkup())
	notes := make(map[string]string)
	for _, p := range c.Installed {
		notes[p.Name] = p.Note
	}
	want := map[string]string{"Hocus Focus": "", "Three Point Polar Alignment": "", "Touch 'N' Stars": "Similar to ARIS", "ARIS": "Similar to Touch 'N' Stars",
		"Lens AF": "Only for Canon or Nikon lenses", "BahtiFocus": "No updates since 2024", "Discord Alert": "No updates since 2023", "Mine": "Not in the official list", "Sequencer Powerups": "Only for N.I.N.A. 3.2 and older"}
	if !reflect.DeepEqual(notes, want) {
		t.Errorf("installed:\n got %q\nwant %q", notes, want)
	}
	if got := strings.Join(short(c.Plugins), "; "); got != "Target Scheduler: Not installed; Livestack: Not installed; Horizon Creator: Not installed; Orbitals: Not installed" {
		t.Errorf("advised: %s", got)
	}

	none := newNINA(t)
	none.profile("EdgeHD8_f10_2600MC")
	if err := os.RemoveAll(filepath.Join(none.data, "Plugins")); err != nil {
		t.Fatal(err)
	}
	c = must[Checkup](t)(none.desk().Checkup())
	if got := strings.Join(short(c.Better), "; "); got != "Hocus Focus: Not installed; Three Point Polar Alignment: Not installed" || len(c.Fix) > 0 {
		t.Errorf("without plugins: %s, %q", got, short(c.Fix))
	}
}

// Every plugin that is advised has its words and is kept up to date.
func TestPluginTable(t *testing.T) {
	table := plugins()
	if len(table) < 130 {
		t.Fatalf("only %d plugins", len(table))
	}
	_, day, _ := strings.Cut(strings.SplitN(pluginTable, "\t", 2)[0], " on ")
	made := must[time.Time](t)(time.Parse(time.DateOnly, strings.TrimSpace(day)))
	for _, a := range advised {
		if info := table[bare(a.name)]; info.what == "" || made.Sub(info.updated) > quietFor/2 {
			t.Errorf("%s: %+v", a.name, info)
		}
	}
}

func TestCheckupCare(t *testing.T) {
	n := newNINA(t)
	d := n.desk()
	care := func(id string) Care {
		t.Helper()
		for _, c := range must[Checkup](t)(d.Checkup()).Care {
			if c.ID == id {
				return c
			}
		}
		t.Fatal("not there: " + id)
		return Care{}
	}
	today := d.now().Format(time.DateOnly)
	if c := care("collimation"); c.Last != "" || c.Ago != "" {
		t.Errorf("before: %+v", c)
	}
	if err := d.Done("collimation", today); err != nil {
		t.Fatal(err)
	}
	if c := care("collimation"); c.Last != today || c.Ago != "Today" {
		t.Errorf("done: %+v", c)
	}
	for _, bad := range [][2]string{{"collimation", "2999-01-01"}, {"collimation", "soon"}, {"other", today}} {
		if d.Done(bad[0], bad[1]) == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	if err := d.Done("collimation", ""); err != nil || care("collimation").Last != "" {
		t.Errorf("forgotten: %v, %+v", err, care("collimation"))
	}

	// PHD2 says by itself when its darks were made.
	darks := filepath.Join(os.Getenv("LOCALAPPDATA"), "phd2", "darks_defects", "PHD2_dark_lib_1.fit")
	writeFile(t, darks, "x")
	made := d.now().AddDate(0, -3, 0)
	if err := os.Chtimes(darks, made, made); err != nil {
		t.Fatal(err)
	}
	if c := care("guidedarks"); c.From == "" || c.Ago != "3 months ago" && c.Ago != "2 months ago" {
		t.Errorf("darks of PHD2: %+v", c)
	}

	// What is not understood is never written over.
	file := filepath.Join(n.d.root, "AstroPhotography", checksFile)
	writeFile(t, file, "{broken")
	if err := d.Done("collimation", today); err == nil {
		t.Error("written over a broken file")
	}
	if data := must[[]byte](t)(os.ReadFile(file)); string(data) != "{broken" {
		t.Errorf("changed: %s", data)
	}
	if c := must[Checkup](t)(d.Checkup()); c.Problem == "" {
		t.Error("it does not say that the file is broken")
	}
}

func TestCheckupIgnored(t *testing.T) {
	n := newNINA(t)
	n.profile("EdgeHD8_f10_2600MC", "<Offset>50", "<Offset>30")
	d := n.desk()
	c := must[Checkup](t)(d.Checkup())
	if len(c.Fix) != 1 {
		t.Fatalf("fix %q", short(c.Fix))
	}
	key := c.Fix[0].Key
	if err := d.Ignore(key, true); err != nil {
		t.Fatal(err)
	}
	if c = must[Checkup](t)(d.Checkup()); len(c.Fix) != 0 || len(c.Ignored) != 1 {
		t.Errorf("ignored: fix %q, ignored %q", short(c.Fix), short(c.Ignored))
	}
	n.profile("EdgeHD8_f10_2600MC", "<Offset>50", "<Offset>20") // now it says something else
	if c = must[Checkup](t)(d.Checkup()); len(c.Fix) != 1 {
		t.Errorf("another value: fix %q", short(c.Fix))
	}
	if err := d.Ignore(key, false); err != nil {
		t.Fatal(err)
	}
	n.profile("EdgeHD8_f10_2600MC", "<Offset>50", "<Offset>30")
	if c = must[Checkup](t)(d.Checkup()); len(c.Fix) != 1 || len(c.Ignored) != 0 {
		t.Errorf("shown again: fix %q, ignored %q", short(c.Fix), short(c.Ignored))
	}
}

func TestCheckupWithoutNINA(t *testing.T) {
	t.Setenv("LOCALAPPDATA", "")
	d, _ := newDrive(t).window("")
	if _, err := d.Checkup(); err == nil {
		t.Error("it did not wait for the collection")
	}
	must[Collection](t)(d.Collection())
	if c := must[Checkup](t)(d.Checkup()); c.NINA || len(c.Fix)+len(c.Better)+len(c.Plugins) > 0 || len(c.Care) != len(cares)-1 { // without the copy of its settings
		t.Errorf("%+v", c)
	}
}
