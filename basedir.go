package main

import (
	"path/filepath"
	"regexp"
)

var (
	goBuildDir = regexp.MustCompile(`^go-build\d*$`)
	goCacheDir = regexp.MustCompile(`^[0-9a-f]{64}-d$`)
)

// resolveBaseDir returns the folder where object folders are created: next to
// the binary, or cwd when it was invoked by relative path or through `go run`.
func resolveBaseDir(exePath, cwd string) string {
	exeDir := filepath.Dir(exePath)
	if !filepath.IsAbs(exeDir) || isGoRunDir(exeDir) {
		return cwd
	}
	return outsideBundle(exeDir)
}

// outsideBundle returns the folder that has the macOS app, if dir is inside one.
func outsideBundle(dir string) string {
	app := filepath.Dir(filepath.Dir(dir))
	if filepath.Base(dir) == "MacOS" && filepath.Base(filepath.Dir(dir)) == "Contents" && filepath.Ext(app) == ".app" {
		return filepath.Dir(app)
	}
	return dir
}

// isGoRunDir reports whether dir is where `go run` puts its executable: a temp
// build folder or the Go build cache. Go deletes both, along with any captures
// moved there.
func isGoRunDir(dir string) bool {
	for {
		name := filepath.Base(dir)
		if goBuildDir.MatchString(name) || goCacheDir.MatchString(name) {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
}
