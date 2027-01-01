package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestVerifySecondCopy(t *testing.T) {
	d := twoObjects(t)
	other := secondDrive(t)
	lib := filepath.Join(d.root, libraryName)
	for _, name := range []string{"a", "b", "c", "e"} {
		writeFile(t, filepath.Join(lib, "Asiair", "ASI2600MC Pro", "Bias", name+".fit"), "good "+name)
	}
	w, _ := d.window("")
	now := testNow
	w.now = func() time.Time { return now }
	must[Review](t)(w.Read([]string{d.src}))
	if out := must[Result](t)(w.Transfer([]int{0, 1})); !out.OK {
		t.Fatalf("%+v", out)
	}
	must[Collection](t)(w.Collection())
	onStep := func(SpareStep) {}
	if _, err := w.VerifySpare(onStep); err == nil {
		t.Error("checked without a copy")
	}
	if err := w.UseSpare(other); err != nil {
		t.Fatal(err)
	}
	must[SpareResult](t)(w.CopySpare(onStep))
	date := func() string { return must[doneChecks](t)(readChecks(lib)).Done[verifiedKey] }
	if date() != "2026-03-12" {
		t.Errorf("a new copy was just read back, but its date is %q", date())
	}
	if err := w.Done(verifiedKey, "2026-03-12"); err == nil {
		t.Error("it can be said by hand")
	}

	now = now.AddDate(0, 7, 0)
	titles := func() string {
		t.Helper()
		var all []string
		for _, c := range must[Checkup](t)(w.Checkup()).Better {
			all = append(all, c.Title)
		}
		return strings.Join(all, "; ")
	}
	writeFile(t, filepath.Join(lib, "Asiair", "ASI2600MC Pro", "Bias", "new.fit"), "new")
	must[SpareResult](t)(w.CopySpare(onStep)) // it only reads what it copies
	if !strings.Contains(titles(), "Check of the second copy") {
		t.Errorf("not said after seven months: %s", titles())
	}
	to := filepath.Join(other, spareName)
	original := tree(t, lib)
	first := must[SpareCheck](t)(w.VerifySpare(onStep))
	if first.Files < 4 || first.Missing > 1 || first.Stopped || len(first.Problems) > 0 || date() != now.Format(time.DateOnly) {
		t.Fatalf("all is good: %+v, %s", first, date())
	}
	if strings.Contains(titles(), "Check of the second copy") {
		t.Error("it is still said")
	}

	// The same size and date, but other content: only reading it tells.
	damage := func(path string) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		writeFile(t, path, strings.Replace(readFile(t, path), "good", "gXod", 1))
		if err := os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
			t.Fatal(err)
		}
	}
	bias := filepath.FromSlash("Asiair/ASI2600MC Pro/Bias/")
	damage(filepath.Join(lib, bias+"a.fit"))
	damage(filepath.Join(to, bias+"b.fit"))
	now = now.AddDate(0, 0, 1)
	state := [][]string{tree(t, lib), tree(t, to)}
	out := must[SpareCheck](t)(w.VerifySpare(onStep))
	said := strings.Join(out.Problems, "\n")
	if len(out.Problems) != 2 || !strings.Contains(said, "The original is damaged, and the copy is good: "+filepath.Join(lib, bias+"a.fit")) ||
		!strings.Contains(said, "The copy is damaged, and the original is good: "+filepath.Join(to, bias+"b.fit")) {
		t.Errorf("problems %q", out.Problems)
	}
	if date() == now.Format(time.DateOnly) {
		t.Error("it says that all is good")
	}
	if !reflect.DeepEqual(state, [][]string{tree(t, lib), tree(t, to)}) || len(tree(t, lib)) != len(original) {
		t.Error("the check changed a drive")
	}
	if readFile(t, filepath.Join(to, bias+"b.fit")) != "gXod b" || readFile(t, filepath.Join(lib, bias+"a.fit")) != "gXod a" {
		t.Error("it repaired something by itself")
	}
}

func TestVerifyGoesOnWhereItWas(t *testing.T) {
	d := newDrive(t)
	other := secondDrive(t)
	for _, name := range []string{"a", "b", "c", "e"} {
		writeFile(t, filepath.Join(d.root, libraryName, "Asiair", "ASI2600MC Pro", "Bias", name+".fit"), name)
	}
	w, _ := d.window("")
	if err := w.UseSpare(other); err != nil {
		t.Fatal(err)
	}
	must[SpareResult](t)(w.CopySpare(func(SpareStep) {}))
	later := testNow.AddDate(1, 0, 0)
	w.now = func() time.Time { return later }
	steps := 0
	out := must[SpareCheck](t)(w.VerifySpare(func(SpareStep) {
		if steps++; steps == 2 {
			go w.StopSpare()
			time.Sleep(200 * time.Millisecond)
		}
	}))
	if !out.Stopped || out.Files == 0 {
		t.Fatalf("not stopped: %+v", out)
	}
	rest := must[SpareCheck](t)(w.VerifySpare(func(SpareStep) {}))
	if rest.Stopped || rest.Before != out.Files || rest.Files == 0 || len(rest.Problems) > 0 {
		t.Errorf("first %+v, then %+v", out, rest)
	}
	// Once it ended, the next one reads all again.
	later = later.AddDate(0, 0, 1)
	if again := must[SpareCheck](t)(w.VerifySpare(func(SpareStep) {})); again.Before != 0 || again.Files < rest.Files+rest.Before {
		t.Errorf("again %+v", again)
	}
}
