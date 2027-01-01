package main

import (
	"reflect"
	"testing"
)

func TestFiltersWithSeveralNames(t *testing.T) {
	for name, want := range map[string]string{
		"H-alpha": "Ha", "Ha": "Ha", "H_Alpha": "Ha", "Hα": "Ha", "O3": "OIII", "O III": "OIII", "SII": "SII", "Lum": "L", "Ha+OIII": "HaO3", "HaO3": "HaO3", "HaOIII": "HaO3", "SIIOIII": "SIIOIII",
		// Not the same, or not known.
		"RGB": "RGB", "L-eXtreme": "L-eXtreme", "Triband": "Triband", "LP": "LP", "IRCUT": "IRCUT", "Hb": "Hb", "": "unknown filter",
	} {
		if got := commonFilter(name); got != want {
			t.Errorf("%q is %q, want %q", name, got, want)
		}
	}
	got := renamedFilters([]placeTotal{{Time: exposures{"Ha": 1, "RGB": 1, "OIII": 1}}, {Time: exposures{"H-alpha": 1, "RGB": 1, "L-eXtreme": 1}}})
	if want := []string{"H-alpha and Ha"}; !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}
