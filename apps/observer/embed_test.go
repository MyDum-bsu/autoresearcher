package observerui

import (
	"errors"
	"io/fs"
	"strings"
	"testing"
)

func TestAssetsConfinementAndBundleState(t *testing.T) {
	assets := Assets()
	if _, err := fs.Stat(assets, "dist_placeholder.txt"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("placeholder leaked through Assets(): %v", err)
	}
	data, err := fs.ReadFile(assets, "index.html")
	if HasBundle() {
		if err != nil || !strings.Contains(string(data), "/assets/") {
			t.Fatalf("expected valid Vite index.html when HasBundle() is true: err=%v", err)
		}
		return
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected ErrNotExist when HasBundle() is false, got %v", err)
	}
}
