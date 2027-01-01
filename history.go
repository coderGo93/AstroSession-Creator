package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"time"
)

const historyFile = "AstroSession history.csv"

// history records where every file went, one line as each thing happens, so
// that it is also useful after a crash. A nil history records nothing.
type history struct {
	file *os.File
	csv  *csv.Writer
	err  error
}

func openHistory(dir string) (*history, error) {
	path := filepath.Join(dir, historyFile)
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return nil, err
	}
	h := &history{file: f, csv: csv.NewWriter(f)}
	if info, err := f.Stat(); err == nil && info.Size() == 0 {
		_, h.err = f.WriteString("\ufeff") // spreadsheets need it to read accents
		h.write("time", "what", "from", "to", "detail")
	}
	return h, nil
}

func (h *history) write(fields ...string) {
	if h == nil || h.err != nil {
		return
	}
	_ = h.csv.Write(fields)
	h.csv.Flush()
	h.err = h.csv.Error()
}

func (h *history) add(what, from, to string, problem error) {
	detail := ""
	if problem != nil {
		detail = problem.Error()
	}
	h.write(time.Now().Format("2006-01-02 15:04:05"), what, from, to, detail)
}

func (h *history) close() error {
	if h == nil {
		return nil
	}
	if err := h.file.Close(); h.err == nil {
		h.err = err
	}
	return h.err
}
