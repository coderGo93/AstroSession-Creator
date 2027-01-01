package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// releases is a copy of the releases page, with a program that only writes down
// that it was opened.
type releases struct {
	sync.Mutex
	latest string
	files  map[string][]byte
	asked  map[string]int
}

func (r *releases) ServeHTTP(w http.ResponseWriter, q *http.Request) {
	r.Lock()
	defer r.Unlock()
	if q.URL.Path == "/latest" {
		if r.latest == "" {
			http.Error(w, "", http.StatusServiceUnavailable)
			return
		}
		http.Redirect(w, q, "/tag/"+r.latest, http.StatusFound)
		return
	}
	name := path.Base(q.URL.Path)
	r.asked[name]++
	data, ok := r.files[name]
	if !ok || path.Dir(q.URL.Path) != "/download/"+r.latest {
		http.NotFound(w, q)
		return
	}
	_, _ = w.Write(data)
}

func (r *releases) set(latest, name string, data []byte) {
	r.Lock()
	defer r.Unlock()
	r.latest = latest
	if name != "" {
		r.files[name] = data
	}
}

func (r *releases) times(name string) int {
	r.Lock()
	defer r.Unlock()
	return r.asked[name]
}

const fakeProgram = `package main

import "os"

func main() { _ = os.WriteFile(os.Getenv("OPENED"), []byte("opened"), 0o644) }
`

// fakeAsset builds what the launcher downloads on this system.
func fakeAsset(t *testing.T) (name string, data []byte) {
	t.Helper()
	do := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
	}
	dir := t.TempDir()
	source, program := filepath.Join(dir, "main.go"), filepath.Join(dir, "program.exe")
	if err := os.WriteFile(source, []byte(fakeProgram), 0o644); err != nil {
		t.Fatal(err)
	}
	do("go", "build", "-o", program, source)
	switch runtime.GOOS {
	case "windows":
		name = "AstroSession_windows_x64.exe"
	case "darwin":
		name = "AstroSession_mac.zip"
		app := filepath.Join(dir, "AstroSession.app")
		if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(program, filepath.Join(app, "Contents", "MacOS", "AstroSession")); err != nil {
			t.Fatal(err)
		}
		info, err := os.ReadFile("window/Info.plist")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), info, 0o644); err != nil {
			t.Fatal(err)
		}
		do("codesign", "--force", "--sign", "-", app)
		program = filepath.Join(dir, "app.zip")
		do("ditto", "-c", "-k", "--keepParent", app, program)
	default:
		name = "AstroSession-Creator_linux_x64"
	}
	data, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	return name, data
}

func TestLauncherUpdatesItself(t *testing.T) {
	if runtime.GOOS == "linux" && runtime.GOARCH != "amd64" {
		t.Skip("there is no release for this computer")
	}
	name, comment := "AstroSession.command", "# before\n"
	if runtime.GOOS == "windows" {
		name, comment = "AstroSession.bat", "rem before\r\n"
	}
	asset, program := fakeAsset(t)
	page := &releases{latest: "v1.0.0", files: map[string][]byte{asset: program}, asked: map[string]int{}}
	server := httptest.NewServer(page)
	defer server.Close()

	source, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	const address = "https://github.com/coderGo93/AstroSession-Creator/releases"
	if strings.Count(string(source), address) != 1 {
		t.Fatal("the launcher does not have the address of the releases once")
	}
	current := strings.Replace(string(source), address, server.URL, 1)
	// The lines are in other places, as in a real update.
	first, rest, _ := strings.Cut(current, "\n")
	before := first + "\n" + strings.Repeat(comment, 40) + rest
	page.set("v1.0.0", name, []byte(current))

	drive, bin := filepath.Join(t.TempDir(), "My drive (1)"), t.TempDir()
	launcher, opened := filepath.Join(drive, name), filepath.Join(bin, "opened")
	if err := os.Mkdir(drive, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(launcher, []byte(before), 0o755); err != nil {
		t.Fatal(err)
	}
	// On macOS, "open" is replaced: it needs someone at the computer.
	fakeOpen := "#!/bin/sh\nexec \"$1/Contents/MacOS/AstroSession\"\n"
	if err := os.WriteFile(filepath.Join(bin, "open"), []byte(fakeOpen), 0o755); err != nil {
		t.Fatal(err)
	}

	open := func(step, version, want string) {
		t.Helper()
		_ = os.Remove(opened)
		cmd := exec.Command(launcher)
		cmd.Env = append(os.Environ(), "OPENED="+opened, "TERM_PROGRAM=", "NO_PROXY=127.0.0.1",
			"PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", step, err, out)
		}
		if !strings.Contains(string(out), "AstroSession "+version) {
			t.Errorf("%s: it does not say that it is %s:\n%s", step, version, out)
		}
		for end := time.Now().Add(10 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if _, err := os.Stat(opened); err == nil {
				break
			} else if time.Now().After(end) {
				t.Fatalf("%s: the program was not opened:\n%s", step, out)
			}
		}
		got, err := os.ReadFile(launcher)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != want {
			t.Errorf("%s: the launcher is not the expected one (%d bytes, want %d):\n%s", step, len(got), len(want), out)
		}
	}

	open("first time", "v1.0.0", current)
	open("nothing new", "v1.0.0", current)
	if n := page.times(name); n != 1 {
		t.Errorf("the launcher was downloaded %d times", n)
	}
	if n := page.times(asset); n != 1 {
		t.Errorf("the program was downloaded %d times", n)
	}

	page.set("v2.0.0", name, []byte("<html>not a launcher</html>\n"))
	open("a wrong file", "v2.0.0", current)
	page.set("v2.0.0", name, []byte(before))
	open("it tries again", "v2.0.0", before)
	page.set("", "", nil)
	open("without internet", "v2.0.0", before)

	page.set("v3.0.0", name, []byte(current))
	if err := os.Mkdir(filepath.Join(drive, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	open("a copy of the code", "v3.0.0", before)
}
