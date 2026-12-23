package webui

import (
	"embed"
	"io/fs"
)

const bundleRoot = "dist/app"

//go:embed all:dist/app
var embedded embed.FS

// Bundle returns the web UI embedded in the binary, rooted at the directory holding
// index.html.
func Bundle() (fs.FS, error) {
	return fs.Sub(embedded, bundleRoot)
}
