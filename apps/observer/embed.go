// Package observerui embeds the Vite output shared by the browser and desktop.
package observerui

import (
	"embed"
	"io/fs"
)

//go:embed dist*
var bundle embed.FS

type emptyFS struct{}

func (emptyFS) Open(string) (fs.File, error) { return nil, fs.ErrNotExist }

// HasBundle reports whether the built Vite dist/index.html bundle was embedded.
func HasBundle() bool {
	_, err := fs.Stat(bundle, "dist/index.html")
	return err == nil
}

// Assets returns the built Vite dist/ filesystem when present, or an empty
// filesystem (serving 404 fail-closed) in clean checkouts before Vite runs.
func Assets() fs.FS {
	if !HasBundle() {
		return emptyFS{}
	}
	assets, err := fs.Sub(bundle, "dist")
	if err != nil {
		return emptyFS{}
	}
	return assets
}
