package main

import (
	"regexp"
	"strings"
)

const catalogToken = `(?:NGC|IC|UGC|PGC|LDN|LBN|VDB|RCW|CED|HCG|ABELL|ARP|CALDWELL|MESSIER|BARNARD|SH\s?2|CR|MEL|M|C|B)[\s_-]*\d+`

var (
	catalogPattern     = regexp.MustCompile(`(?i)` + catalogToken)
	catalogListPattern = regexp.MustCompile(`(?i)^` + catalogToken + `(?:[\s_]+` + catalogToken + `)*$`)
	messierPattern     = regexp.MustCompile(`(?i)^(?:M|MESSIER)[\s_-]*(\d+)$`)
)

// splitTargets separates the objects the user typed. Commas always separate;
// spaces only do between catalog names, so "M81 M82" is two objects while
// "NGC 4236" and "Orion Nebula" are one.
func splitTargets(input string) []string {
	var targets []string
	for _, part := range strings.Split(input, ",") {
		part = strings.Join(strings.Fields(part), " ")
		if part == "" {
			continue
		}
		names := []string{part}
		if catalogListPattern.MatchString(part) {
			names = catalogPattern.FindAllString(part, -1)
		}
		for _, name := range names {
			if m := messierPattern.FindStringSubmatch(name); m != nil {
				name = "M" + m[1]
			}
			targets = append(targets, name)
		}
	}
	return targets
}
