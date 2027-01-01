package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveBaseDir(t *testing.T) {
	root := t.TempDir() // absolute on every OS
	cwd := filepath.Join(root, "project")
	hash := strings.Repeat("a1", 32)

	tests := []struct {
		name, exe, want string
	}{
		{"installed binary uses its own folder", filepath.Join(root, "astro", "app"), filepath.Join(root, "astro")},
		{"relative invocation uses cwd", filepath.Join(".", "app"), cwd},
		{"go run temp build uses cwd", filepath.Join(root, "go-build1205919292", "b001", "exe", "app"), cwd},
		{"go run default cache uses cwd", filepath.Join(root, "go-build", "a1", hash+"-d", "app"), cwd},
		{"go run custom cache uses cwd", filepath.Join(root, ".gocache", "a1", hash+"-d", "app"), cwd},
		{"macOS app uses the folder it is in", filepath.Join(root, "T9", "AstroSession.app", "Contents", "MacOS", "app"), filepath.Join(root, "T9")},
		{"a folder called MacOS is not an app", filepath.Join(root, "MacOS", "app"), filepath.Join(root, "MacOS")},
		{"similar folder name is not go run", filepath.Join(root, "my-go-build", "app"), filepath.Join(root, "my-go-build")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := resolveBaseDir(tt.exe, cwd); got != tt.want {
				t.Errorf("resolveBaseDir(%q) = %q, want %q", tt.exe, got, tt.want)
			}
		})
	}
}
