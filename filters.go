package main

import (
	"sort"
	"strings"
)

// Each program lets the user name the filters, so the same one can have
// several names. Here they are only recognized to show them: what the photos
// say never changes, and a name that is not common stays as it is.

var commonFilters = func() map[string]string {
	all := make(map[string]string)
	for name, others := range map[string]string{
		"L":       "l lum luminance",
		"R":       "r red",
		"G":       "g green",
		"B":       "b blue",
		"Ha":      "h ha halpha hydrogenalpha",
		"OIII":    "o o3 oiii oxygeniii",
		"SII":     "s s2 sii sulfurii sulphurii",
		"SIIOIII": "siioiii siio3 s2oiii s2o3",
		"HaO3":    "hao3 haoiii ho3 hoiii halphaoiii halphao3",
	} {
		for _, other := range strings.Fields(others) {
			all[other] = name
		}
	}
	return all
}()

// commonFilter is the usual name of a filter.
func commonFilter(name string) string {
	key := strings.Map(func(r rune) rune {
		if strings.ContainsRune(" -_+/.&", r) {
			return -1
		}
		return r
	}, strings.ReplaceAll(strings.ToLower(name), "α", "alpha"))
	if common, ok := commonFilters[key]; ok {
		return common
	}
	return filterName(name)
}

// renamedFilters lists the filters with several names in an object: PixInsight
// groups the photos by the name, so it would take them as different.
func renamedFilters(places []placeTotal) (several []string) {
	names := make(map[string]map[string]bool)
	for _, p := range places {
		for name := range p.Time {
			common := strings.ToLower(commonFilter(name))
			if names[common] == nil {
				names[common] = make(map[string]bool)
			}
			names[common][name] = true
		}
	}
	for _, written := range names {
		if len(written) < 2 {
			continue
		}
		list := make([]string, 0, len(written))
		for name := range written {
			list = append(list, name)
		}
		sort.Strings(list)
		several = append(several, strings.Join(list, " and "))
	}
	sort.Strings(several)
	return several
}
