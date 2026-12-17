// Package observerui embeds the Vite output shared by the browser and desktop.
package observerui

import (
	"embed"
	"io/fs"
)

//go:embed dist
var bundle embed.FS

func Assets() fs.FS {
	assets, err := fs.Sub(bundle, "dist")
	if err != nil {
		panic(err)
	}
	return assets
}
