package main

import (
	"embed"
	"io/fs"
)

// webFiles is the page: index.html, its scripts, styles and sprites. "all:"
// keeps files starting with "_": pixelfx's effects import their category's
// _lib.js, and without them effects like crit-hit failed silently (9 Dec 2026).
//
//go:embed all:web
var webFiles embed.FS

// pageFiles is the web folder itself, as the server serves it at /.
func pageFiles() fs.FS {
	static, _ := fs.Sub(webFiles, "web")
	return static
}
