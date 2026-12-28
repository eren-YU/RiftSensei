package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embeddedDist embed.FS

// DistFS exposes the built Vite studio frontend rooted at the contents of dist/.
var DistFS fs.FS

func init() {
	sub, err := fs.Sub(embeddedDist, "dist")
	if err != nil {
		panic("webui: failed to mount embedded dist: " + err.Error())
	}
	DistFS = sub
}
