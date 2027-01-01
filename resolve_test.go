package main

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func answers(s string) *bufio.Reader { return bufio.NewReader(strings.NewReader(s)) }

// mustTarget resolves a name that needs no questions.
func mustTarget(t *testing.T, name string) target {
	t.Helper()
	got, ok := resolveTarget(answers(""), name)
	if !ok {
		t.Fatalf("%q not resolved", name)
	}
	return got
}

func TestLookupCatalog(t *testing.T) {
	for name, want := range map[string]string{
		"M101": "M101", "messier 101": "M101", "ngc5457": "M101", "NGC 0224": "M31",
		"C32": "NGC4631", "Caldwell 32": "NGC4631", "whale": "NGC4631", "The Whale Galaxy": "NGC4631",
		"Sh2-155": "C9", "sh2_155": "C9", "Sharpless 155": "C9", "Orion Nebula": "M42",
		"Andromeda": "M31", "Barnard 33": "B33", "pleiades": "M45",
		"Sh2-129": "Sh2-129", "sharpless 2-129": "Sh2-129", "vdB 152": "vdB152", "LDN 1235": "LDN1235",
		"Barnard 150": "B150", "Arp 273": "UGC1810", "Pinwheel Galaxy": "M101", "Cave Nebula": "C9", "NGC 7000": "NGC7000", "Heart Nebula": "IC1805",
	} {
		got := lookupCatalog(name)
		if len(got) != 1 || got[0].IDs[0] != want {
			t.Errorf("lookupCatalog(%q) = %v, want %s", name, got, want)
		}
	}
	for _, name := range []string{"M999", "Zztest", ""} {
		if got := lookupCatalog(name); len(got) != 0 {
			t.Errorf("lookupCatalog(%q) = %v", name, got)
		}
	}
}

func TestSuggestObjects(t *testing.T) {
	for name, want := range map[string]string{
		"Andromda": "M31", "Orion Nebual": "M42", "Whael Galaxy": "NGC4631",
		"Pinwheal Galaxy": "M101", "Plaiades": "M45", "M31 Andromeda": "M31",
	} {
		got := suggestObjects(name)
		if len(got) == 0 || got[0].IDs[0] != want {
			t.Errorf("suggestObjects(%q) = %v, want %s first", name, got, want)
		}
	}
	for _, name := range []string{"M999", "NGC 99999", "Zztest"} {
		if got := suggestObjects(name); len(got) != 0 {
			t.Errorf("suggestObjects(%q) = %v, want none", name, got)
		}
	}
}

func TestSessionFolder(t *testing.T) {
	for _, tt := range []struct {
		names []string
		want  string
	}{
		{[]string{"M101"}, "M101 (Pinwheel Galaxy)"},
		{[]string{"C32"}, "C32 (Whale Galaxy)"},
		{[]string{"whale galaxy"}, "NGC_4631 (Whale Galaxy)"},
		{[]string{"NGC 4236"}, "NGC_4236"},
		{[]string{"vdb 152"}, "vdB_152 (Wolf's Cave Nebula)"},
		{[]string{"C32", "NGC 4656"}, "C32_NGC_4656 (Whale Galaxy & Crowbar Galaxy)"},
	} {
		var targets []target
		for _, n := range tt.names {
			targets = append(targets, mustTarget(t, n))
		}
		if got := sessionFolder(targets); got != tt.want {
			t.Errorf("sessionFolder(%v) = %q, want %q", tt.names, got, tt.want)
		}
	}
	if got := safeFolderName(`What? a/b: "c".`); strings.ContainsAny(got, `<>:"/\|?*`) || strings.HasSuffix(got, ".") {
		t.Errorf("unsafe name %q", got)
	}
}

func TestChooseFolder(t *testing.T) {
	base := t.TempDir()
	for _, n := range []string{"C32_NGC_4656", "M101 (Pinwheel)", "M97 (Owl Nebula)", "NGC_3344", "Rejected"} {
		if err := os.Mkdir(filepath.Join(base, n), 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, tt := range []struct{ names, answers, want string }{
		{"NGC 5457", "", "M101 (Pinwheel)"}, // other name of the same object
		{"Pinwheel Galaxy", "", "M101 (Pinwheel)"},
		{"M97", "", "M97 (Owl Nebula)"},
		{"NGC 3344", "", "NGC_3344"},
		{"Whale Galaxy, NGC 4656", "", "C32_NGC_4656"},
		{"NGC 4631", "\n1\n", "C32_NGC_4656"}, // shares an object: must be answered
		{"NGC 4631", "2\n", "NGC_4631 (Whale Galaxy)"},
		{"M31", "", "M31 (Andromeda Galaxy)"},
	} {
		var targets []target
		for _, n := range splitTargets(tt.names) {
			targets = append(targets, mustTarget(t, n))
		}
		got, err := chooseFolder(answers(tt.answers), base, targets)
		if err != nil || got != tt.want {
			t.Errorf("%s: got %q, %v; want %q", tt.names, got, err, tt.want)
		}
	}
}

func TestAskTargets(t *testing.T) {
	if got := askTargets(answers("C32 NGC4631\n"), nil); len(got) != 1 {
		t.Errorf("same object counted twice: %v", got)
	}
	// Typo, type it again, then the suggestion.
	got := askTargets(answers("Andromda\n3\nAndromda\n1\n"), nil)
	if len(got) != 1 || got[0].Tech != "M31" {
		t.Errorf("got %v", got)
	}
}

const sesameM101 = `# M101	#Q1
#=S=Simbad (CDS, via client/server):    1     0ms (from cache)
%@ 1633
%I.0 M 101
%C.0 GiP
%I NAME Pinwheel Galaxy
%I NGC  5457
%I 2MASX J14031258+5420555
#====Done====
`

func TestQuerySIMBAD(t *testing.T) {
	bodies := []string{"<html>unavailable</html>", sesameM101}
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(bodies[min(calls, len(bodies)-1)]))
		calls++
	}))
	defer srv.Close()
	saved := sesameURLs
	defer func() { sesameURLs = saved }()
	sesameURLs = []string{srv.URL + "/?"}

	o, err := querySIMBAD("M101")
	if err != nil || o.String() != "M101 = NGC5457 (Pinwheel Galaxy)" || calls != 2 {
		t.Errorf("after a retry: %v, %v, %d calls", o, err, calls)
	}
	bodies, calls = []string{"# xx #Q1\n#!SIMBAD: No known catalog\n#====Done====\n"}, 0
	if _, err := querySIMBAD("xx"); err != errNotFound || calls != 1 {
		t.Errorf("unknown object: %v, %d calls", err, calls)
	}
	bodies, calls = []string{"<html>unavailable</html>"}, 0
	if _, err := querySIMBAD("M101"); err == nil || err == errNotFound || calls != sesameAttempts {
		t.Errorf("service down: %v, %d calls", err, calls)
	}
}

func TestParseSesameWithoutUsualCatalogs(t *testing.T) {
	o, err := parseSesame("# WR 134 #Q1\n%I.0 HD 191765\n%I WR 134\n")
	if err != nil || o.String() != "HD 191765 = WR 134" {
		t.Fatalf("got %q, %v", o, err)
	}
	if got := newTarget("WR 134", o); got.Tech != "Wr_134" || !got.is("HD 191765") {
		t.Errorf("got %+v", got)
	}
}
