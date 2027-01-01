package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	fitsBlockSize = 2880
	fitsCardSize  = 80
	// Real headers use a handful of blocks; the limit stops on corrupt files.
	fitsMaxBlocks = 200
)

// readFITSHeader returns the keywords of the primary FITS header. It never
// reads the image data.
func readFITSHeader(path string) (map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	header, _, err := readHeaderOf(f)
	return header, err
}

// readHeaderOf also returns where the image data starts.
func readHeaderOf(f io.Reader) (map[string]string, int64, error) {
	header := make(map[string]string)
	block := make([]byte, fitsBlockSize)
	for n := 0; n < fitsMaxBlocks; n++ {
		if _, err := io.ReadFull(f, block); err != nil {
			return nil, 0, fmt.Errorf("incomplete FITS header: %w", err)
		}
		if n == 0 && !strings.HasPrefix(string(block), "SIMPLE  =") {
			return nil, 0, fmt.Errorf("not a FITS file")
		}
		for i := 0; i < fitsBlockSize; i += fitsCardSize {
			card := string(block[i : i+fitsCardSize])
			key := strings.TrimSpace(card[:8])
			if key == "END" {
				return header, int64(n+1) * fitsBlockSize, nil
			}
			if card[8:10] == "= " {
				header[key] = parseFITSValue(card[10:])
			}
		}
	}
	return nil, 0, fmt.Errorf("FITS header has no END")
}

// parseFITSValue extracts the value of a card, dropping quotes and comment.
func parseFITSValue(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "'") {
		value, _, _ := strings.Cut(raw, "/")
		return strings.TrimSpace(value)
	}
	var b strings.Builder
	for i := 1; i < len(raw); i++ {
		if raw[i] == '\'' {
			if i+1 < len(raw) && raw[i+1] == '\'' { // '' is an escaped quote
				i++
			} else {
				break
			}
		}
		b.WriteByte(raw[i])
	}
	return strings.TrimSpace(b.String())
}
