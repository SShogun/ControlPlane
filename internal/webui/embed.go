// Package webui holds the built React interface.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Assets returns the built files, with index.html at the top.
func Assets() (fs.FS, error) {
	return fs.Sub(dist, "dist")
}
