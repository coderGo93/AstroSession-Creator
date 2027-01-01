package main

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// What the user writes about each object. It is next to the photos, and not in
// the computer, so that it goes with the drive.

const notesFile = "AstroSession notes.json"

// note is what is written about an object.
type note struct {
	Object string  // as it is named now, only to read the file
	Goal   float64 `json:",omitempty"` // hours
	Text   string  `json:",omitempty"`
}

func readNotes(root string) (map[string]note, error) {
	notes := make(map[string]note)
	data, err := os.ReadFile(filepath.Join(root, notesFile))
	if os.IsNotExist(err) {
		return notes, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &notes)
	}
	if err != nil {
		return nil, fmt.Errorf("%s could not be read, so it was not changed: %w", notesFile, err)
	}
	return notes, nil
}

// Note saves the goal in hours, 0 for none, and the notes of an object.
func (d *desk) Note(object string, goal float64, text string) error {
	lib := d.shelf.Load()
	if lib == nil {
		return errors.New("choose first where your objects are kept")
	}
	if math.IsNaN(goal) || goal < 0 || goal > 10000 {
		return errors.New("the goal has to be a number of hours")
	}
	if err := isConnected(lib.Root, true); err != nil {
		return err
	}
	d.nightsMu.Lock()
	defer d.nightsMu.Unlock()
	notes, err := readNotes(lib.Root)
	if err != nil {
		return err // never over something that is not understood
	}
	key, n := objectKey(object), note{object, goal, strings.TrimSpace(text)}
	if n.Goal == 0 && n.Text == "" {
		delete(notes, key)
	} else {
		notes[key] = n
	}
	data, err := json.MarshalIndent(notes, "", "  ")
	if err != nil {
		return err
	}
	return writeWhole(filepath.Join(lib.Root, notesFile), data)
}

// astroBin writes the nights of an object as AstroBin imports them. It wants
// its own number for each filter, so the filter is chosen there.
// https://welcome.astrobin.com/importing-acquisitions-from-csv
func astroBin(nights []*keptNight) string {
	var out strings.Builder
	w := csv.NewWriter(&out)
	_ = w.Write([]string{"date", "number", "duration", "gain", "sensorCooling", "flats"})
	for i := len(nights) - 1; i >= 0; i-- { // the first night first
		n := nights[i]
		type alike struct {
			filter     string
			exposure   float64
			gain, temp string
		}
		count, flats := make(map[alike]int), make(map[string]int)
		var order []alike
		for _, s := range n.Shots {
			if s.Flat {
				flats[strings.ToLower(s.Filter)]++
				continue
			}
			a := alike{strings.ToLower(s.Filter), s.How.Exposure, s.How.Gain, s.How.Temp}
			if count[a] == 0 {
				order = append(order, a)
			}
			count[a]++
		}
		for _, a := range order {
			if a.exposure <= 0 {
				continue
			}
			temp := ""
			if t, err := strconv.ParseFloat(a.temp, 64); err == nil {
				temp = strconv.Itoa(int(math.Round(t)))
			}
			number := func(n int) string {
				if n == 0 {
					return ""
				}
				return strconv.Itoa(n)
			}
			exposure := strconv.FormatFloat(math.Round(a.exposure*10000)/10000, 'f', -1, 64)
			_ = w.Write([]string{n.Night.Format("2006-01-02"), strconv.Itoa(count[a]), exposure, a.gain, temp, number(flats[a.filter])})
		}
	}
	w.Flush()
	return out.String()
}
