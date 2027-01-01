package main

import (
	_ "embed"
	"regexp"
	"sort"
	"strings"
	"sync"
)

//go:embed catalog/objects.tsv
var catalogData string

// object is a sky object with every name it is known by.
type object struct {
	IDs    []string // catalog designations, the preferred one first
	Common []string
	Other  []string // less usual designations given by SIMBAD
}

func (o object) names() []string {
	return append(append(append([]string{}, o.IDs...), o.Common...), o.Other...)
}

func (o object) String() string {
	parts := o.IDs
	if len(parts) == 0 {
		parts = o.Other
	}
	if len(parts) > 3 {
		parts = parts[:3]
	}
	s := strings.Join(parts, " = ")
	if len(o.Common) > 0 {
		s += " (" + o.Common[0] + ")"
	}
	return s
}

type catalogIndex struct {
	objects []object
	byKey   map[string][]int
}

var loadCatalog = sync.OnceValue(func() catalogIndex {
	idx := catalogIndex{byKey: make(map[string][]int)}
	add := func(key string, i int) {
		for _, j := range idx.byKey[key] {
			if j == i {
				return
			}
		}
		idx.byKey[key] = append(idx.byKey[key], i)
	}
	for _, line := range strings.Split(strings.TrimSpace(catalogData), "\n") {
		ids, common, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		o := object{IDs: strings.Split(ids, "|")}
		if common != "" {
			o.Common = strings.Split(common, "|")
		}
		i := len(idx.objects)
		idx.objects = append(idx.objects, o)
		for _, id := range o.IDs {
			add(nameKey(id), i)
		}
		for _, name := range o.Common {
			add(nameKey(name), i)
			add(shortKey(name), i)
		}
	}
	return idx
})

var (
	designationPattern = regexp.MustCompile(`^(messier|caldwell|barnard|melotte|collinder|sharpless|hickson|cederblad|m|c|b|ngc|ic|ugc|pgc|lbn|ldn|vdb|rcw|ced|arp|hcg|abell|aco|sh2|sh|mel|cr|cl)0*(\d+)$`)
	designationAliases = map[string]string{
		"messier": "m", "caldwell": "c", "barnard": "b", "melotte": "mel",
		"collinder": "cr", "cl": "cr", "hickson": "hcg", "cederblad": "ced", "aco": "abell", "sharpless": "sh2-", "sh2": "sh2-", "sh": "sh2-",
	}
	sharplessPattern = regexp.MustCompile(`(?i)^(?:sh|sharpless)\s*[-_ ]?2[-_ ]+0*(\d+)$`)
	typeWords        = regexp.MustCompile(`(?i)\b(the|galaxy|galaxies|nebula|cluster)\b`)
)

// nameKey reduces a name to what identifies it: "NGC 0224", "ngc_224" and
// "NGC224" are equal, as are "Messier 31" and "M31".
func nameKey(name string) string {
	if m := sharplessPattern.FindStringSubmatch(strings.TrimSpace(name)); m != nil {
		return "sh2-" + m[1]
	}
	key := normalizeName(name)
	if m := designationPattern.FindStringSubmatch(key); m != nil {
		prefix := m[1]
		if alias, ok := designationAliases[prefix]; ok {
			prefix = alias
		}
		return prefix + m[2]
	}
	return key
}

// shortKey is the key of a common name without its type: "whale" for "Whale
// Galaxy".
func shortKey(name string) string {
	if short := nameKey(typeWords.ReplaceAllString(name, "")); short != "" {
		return short
	}
	return nameKey(name)
}

// lookupCatalog returns the objects with exactly that name. Several objects can
// share a common name.
func lookupCatalog(name string) []object {
	idx := loadCatalog()
	found := idx.byKey[nameKey(name)]
	if len(found) == 0 && !isDesignation(name) {
		found = idx.byKey[shortKey(name)]
	}
	var objects, main []object
	for _, n := range found {
		o := idx.objects[n]
		objects = append(objects, o)
		if len(o.Common) > 0 && nameKey(o.Common[0]) == nameKey(name) {
			main = append(main, o)
		}
	}
	// "Pinwheel Galaxy" is M101, although M33 is sometimes called that too.
	if len(main) == 1 {
		return main
	}
	return objects
}

func isDesignation(name string) bool {
	return designationPattern.MatchString(normalizeName(name)) || sharplessPattern.MatchString(strings.TrimSpace(name))
}

var embeddedDesignation = regexp.MustCompile(`(?i)(?:^|[\s_(])` + catalogToken + `(?:$|[\s_)])`)

// suggestObjects returns the objects the user may have meant. Numbers are never
// guessed: M101 and M102 are different objects, not a typo.
func suggestObjects(name string) []object {
	if isDesignation(name) {
		return nil
	}
	if m := embeddedDesignation.FindString(name); m != "" { // "M31 Andromeda"
		return lookupCatalog(strings.Trim(m, " _()"))
	}
	idx := loadCatalog()
	typed := []string{nameKey(name), shortKey(name)}
	type match struct{ distance, whole, object int }
	var matches []match
	for i, o := range idx.objects {
		best, whole := -1, 0 // whole breaks ties: counts also "Galaxy", and prefers main names
		for place, common := range o.Common {
			for n, key := range []string{nameKey(common), shortKey(common)} {
				limit := len(key) / 4 // one mistake in four letters
				if limit > 3 {
					limit = 3
				}
				d := editDistance(typed[n], key)
				if d > limit {
					continue
				}
				if w := 10*editDistance(typed[0], nameKey(common)) + min(place, 9); best < 0 || d < best || d == best && w < whole {
					best, whole = d, w
				}
			}
		}
		if best >= 0 {
			matches = append(matches, match{best, whole, i})
		}
	}
	sort.SliceStable(matches, func(a, b int) bool {
		if matches[a].distance != matches[b].distance {
			return matches[a].distance < matches[b].distance
		}
		return matches[a].whole < matches[b].whole
	})
	var out []object
	for _, m := range matches {
		if len(out) == 5 {
			break
		}
		out = append(out, idx.objects[m.object])
	}
	return out
}

// editDistance counts the letters to insert, delete, change or swap to turn a
// into b.
func editDistance(a, b string) int {
	prev2, prev, cur := make([]int, len(b)+1), make([]int, len(b)+1), make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}
