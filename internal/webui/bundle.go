package webui

import (
	"embed"
	"io/fs"
)

const bundleRoot = "dist/app"

//go:embed all:dist/app
var embedded embed.FS

func Bundle() (fs.FS, error) {
	return fs.Sub(embedded, bundleRoot)
}
