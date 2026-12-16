package explorer

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

//go:embed page.html
var page string

//go:embed style.css
var style string

//go:embed explore.js
var script string

//go:embed katex/katex.min.js
var katex string

//go:embed katex/LICENSE
var license string

// Generate accepts a discovery folder, a publisher run, or a paper directory.
// The output embeds private source text. Restrict permissions even on replacement.
func Generate(dir, out, showcase string) (string, error) {
	doc, err := load(dir, showcase)
	if err != nil {
		return "", err
	}
	if out == "" {
		return "", errors.New("empty output path")
	}
	if st, err := os.Stat(out); (err == nil && st.IsDir()) || !strings.EqualFold(filepath.Ext(out), ".html") {
		out = filepath.Join(out, "explorer.html")
	}
	folder := filepath.Dir(out)
	if err := os.MkdirAll(folder, 0700); err != nil {
		return "", err
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	// json.Marshal escapes script terminators and HTML metacharacters. All
	// manuscript strings go through textContent or KaTeX in untrusted mode.
	content := strings.NewReplacer("/*STYLE*/", style, "/*KATEX*/", "/*"+license+"*/\n"+katex, "/*DATA*/", string(data), "/*SCRIPT*/", script).Replace(page)
	f, err := os.CreateTemp(folder, ".explorer-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	_, err = f.WriteString(content)
	closeErr := f.Close()
	if err != nil {
		return "", err
	}
	if closeErr != nil {
		return "", closeErr
	}
	return out, os.Rename(f.Name(), out)
}
