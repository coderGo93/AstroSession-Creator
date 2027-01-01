package main

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// Sesame, the CDS name resolver, and the mirror that CDS recommends. "A" asks
// every database it covers: SIMBAD, NED and VizieR.
var sesameURLs = []string{
	"https://cds.unistra.fr/cgi-bin/nph-sesame/-oI/A?",
	"https://vizier.idia.ac.za/viz-bin/nph-sesame/-oI/A?",
}

const sesameAttempts = 2

var errNotFound = errors.New("object not found")

// querySIMBAD asks every server at once and uses the first valid answer, trying
// again if none gives one. errNotFound means that a server answered that the
// object does not exist; any other error, that none answered.
func querySIMBAD(name string) (object, error) {
	type answer struct {
		o   object
		err error
	}
	client := &http.Client{Timeout: 8 * time.Second}
	var lastErr error
	for attempt := 0; attempt < sesameAttempts; attempt++ {
		answers := make(chan answer, len(sesameURLs))
		for _, base := range sesameURLs {
			go func() {
				o, err := querySesame(client, base+url.QueryEscape(name))
				answers <- answer{o, err}
			}()
		}
		for range sesameURLs {
			a := <-answers
			if a.err == nil || a.err == errNotFound {
				return a.o, a.err
			}
			lastErr = a.err
		}
	}
	return object{}, lastErr
}

func querySesame(client *http.Client, address string) (object, error) {
	req, err := http.NewRequest(http.MethodGet, address, nil)
	if err != nil {
		return object{}, err
	}
	req.Header.Set("User-Agent", "AstroSession-Creator")
	resp, err := client.Do(req)
	if err != nil {
		return object{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return object{}, fmt.Errorf("server answered %s", resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return object{}, err
	}
	return parseSesame(string(body))
}

var (
	sesameDesignation = regexp.MustCompile(`^(M|NGC|IC|C|UGC|PGC|LBN|LDN|Barnard|Mel|Cl Melotte|SH\s+2-)\s*(\d+)$`)
	sesameRank        = []string{"M", "NGC", "IC", "Sh2-", "B", "LDN", "LBN", "Mel", "UGC", "PGC"}
)

// parseSesame reads the identifiers ("%I" lines) of a Sesame answer.
func parseSesame(body string) (object, error) {
	if !strings.HasPrefix(strings.TrimSpace(body), "#") { // e.g. an HTML error page
		return object{}, errors.New("unexpected answer")
	}
	byPrefix := make(map[string][]string)
	var o object
	found := false
	for _, line := range strings.Split(body, "\n") {
		tag, value, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || (tag != "%I" && tag != "%I.0") {
			continue
		}
		found = true
		value = strings.Join(strings.Fields(value), " ")
		if name, ok := strings.CutPrefix(value, "NAME "); ok {
			if !isDesignation(strings.TrimRight(name, "*")) && !strings.Contains(name, "*") {
				o.Common = append(o.Common, name)
			}
			continue
		}
		if m := sesameDesignation.FindStringSubmatch(value); m != nil {
			prefix := m[1]
			switch {
			case strings.HasPrefix(prefix, "SH"):
				prefix = "Sh2-"
			case prefix == "Barnard":
				prefix = "B"
			case prefix == "Cl Melotte":
				prefix = "Mel"
			}
			byPrefix[prefix] = append(byPrefix[prefix], prefix+strings.TrimLeft(m[2], "0"))
		} else {
			o.Other = append(o.Other, value)
		}
	}
	if !found {
		return object{}, errNotFound
	}
	for _, prefix := range sesameRank {
		o.IDs = append(o.IDs, byPrefix[prefix]...)
	}
	if best := selectBestCommonName(o.Common); best != "" {
		names := []string{best}
		for _, name := range o.Common {
			if name != best {
				names = append(names, name)
			}
		}
		o.Common = names
	}
	return o, nil
}

// selectBestCommonName prefers a descriptive name over an acronym.
func selectBestCommonName(names []string) string {
	best := ""
	for _, name := range names {
		lower := strings.ToLower(name)
		for _, word := range []string{"galaxy", "nebula", "cluster", "group"} {
			if strings.Contains(lower, word) {
				return name
			}
		}
		if len(name) > len(best) {
			best = name
		}
	}
	return best
}
