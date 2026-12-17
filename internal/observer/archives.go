package observer

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"

	"autoresearcher/internal/explorer"
)

const maxExplorer = 8 << 20

type ManifestEntry struct {
	ID   string `json:"opaque_id"`
	Path string `json:"rel_path"`
	SHA  string `json:"sha256"`
	Root string `json:"root_id"`
}

type Archive struct {
	ID          string `json:"opaque_id"`
	Source      string `json:"root_id"`
	Title       string `json:"title"`
	Status      string `json:"status"`
	SHA         string `json:"sha256"`
	SourceSHA   string `json:"source_sha256"`
	ProofDecl   string `json:"proof_decl,omitempty"`
	Track       string `json:"track,omitempty"`
	Referee     string `json:"referee,omitempty"`
	Challenges  int    `json:"challenges"`
	HasExplorer bool   `json:"has_explorer"`
	HTML        string `json:"-"`
	files       []string
	hashes      map[string]string
}

type Catalog struct {
	roots    map[string]*os.Root
	manifest map[string]ManifestEntry
	mu       sync.RWMutex
	archives []Archive
}

func OpenCatalog(ar, papers, manifest string) (*Catalog, error) {
	c := &Catalog{roots: map[string]*os.Root{}, manifest: map[string]ManifestEntry{}}
	for id, dir := range map[string]string{"ar": ar, "papers": papers} {
		if dir == "" {
			continue
		}
		resolved, err := filepath.EvalSymlinks(dir)
		if err != nil {
			c.Close()
			return nil, err
		}
		c.roots[id], err = os.OpenRoot(resolved)
		if err != nil {
			c.Close()
			return nil, err
		}
	}
	if manifest != "" {
		data, err := privateFile(manifest, 1<<20)
		if err == nil {
			err = c.parseManifest(data)
		}
		if err != nil {
			c.Close()
			return nil, err
		}
	}
	if err := c.Refresh(); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *Catalog) Close() {
	for _, r := range c.roots {
		if r != nil {
			r.Close()
		}
	}
}

func (c *Catalog) parseManifest(data []byte) error {
	var entries []ManifestEntry
	if err := json.Unmarshal(data, &entries); err != nil || entries == nil {
		return errUntrusted
	}
	ids := map[string]bool{}
	for _, e := range entries {
		key := e.Root + "/" + e.Path
		expected := e.Root == "ar" && strings.HasPrefix(e.Path, "out/") && path.Base(e.Path) == "explorer.html" ||
			e.Root == "papers" && strings.HasPrefix(e.Path, "2026-") && strings.Count(e.Path, "/") == 2 && strings.HasSuffix(e.Path, "/explorer/index.html")
		if !validRelative(e.Path) || !expected || !opaqueID.MatchString(e.ID) || !digestPattern.MatchString(e.SHA) ||
			ids[e.ID] || c.manifest[key].ID != "" || c.roots[e.Root] == nil {
			return errUntrusted
		}
		c.manifest[key] = e
		ids[e.ID] = true
	}
	return nil
}

// Index is a separate operator action. The serving process never self-signs a
// changed HTML file or accepts a digest from an HTTP request.
func (c *Catalog) Index(name string) (int, error) {
	entries := []ManifestEntry{}
	for _, a := range c.List() {
		if a.Status != "verified" && a.Status != "hash_checked" {
			continue
		}
		root := c.roots[a.Source]
		if _, err := root.Lstat(a.HTML); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		b, err := rootedRead(root, a.HTML, maxExplorer)
		if err != nil || len(b) == 0 {
			return 0, errUntrusted
		}
		entries = append(entries, ManifestEntry{a.ID, a.HTML, digest(b), a.Source})
	}
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return 0, err
	}
	st, err := os.Lstat(filepath.Dir(name))
	if err != nil || !safeDir(st) {
		return 0, errUntrusted
	}
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return 0, err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	err = enc.Encode(entries)
	return len(entries), errors.Join(err, f.Close())
}

func (c *Catalog) Refresh() error {
	archives := []Archive{}
	if r := c.roots["ar"]; r != nil {
		ar, err := discoverAR(r)
		if err != nil {
			return err
		}
		archives = append(archives, ar...)
	}
	if r := c.roots["papers"]; r != nil {
		papers, err := discoverPapers(r)
		if err != nil {
			return err
		}
		archives = append(archives, papers...)
	}
	ids := map[string]bool{}
	for i := range archives {
		a := &archives[i]
		// A changed Solution can preserve the Challenge or specs hash.
		// Bind the graph cache to every source consulted by the parser.
		var inputs strings.Builder
		for _, file := range a.files {
			inputs.WriteString(file + "\x00" + a.hashes[file] + "\n")
		}
		a.SourceSHA = digest([]byte(inputs.String()))
		key := a.Source + "/" + a.HTML
		a.ID = digest([]byte(key))[:24]
		if entry, ok := c.manifest[key]; ok {
			a.ID = entry.ID
			a.HasExplorer = a.Status == "verified" || a.Status == "hash_checked"
		}
		if ids[a.ID] {
			return errUntrusted
		}
		ids[a.ID] = true
	}
	c.mu.Lock()
	c.archives = archives
	c.mu.Unlock()
	return nil
}

// Returned slices and their contents are immutable after publication.
func (c *Catalog) List() []Archive {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.archives
}

func (c *Catalog) find(id string) (Archive, error) {
	if opaqueID.MatchString(id) {
		for _, a := range c.List() {
			if a.ID == id {
				return a, nil
			}
		}
	}
	return Archive{}, fs.ErrNotExist
}

func (c *Catalog) Manifest(id string) (ManifestEntry, error) {
	a, err := c.find(id)
	if err != nil || !a.HasExplorer {
		return ManifestEntry{}, fs.ErrNotExist
	}
	return c.manifest[a.Source+"/"+a.HTML], nil
}

func (c *Catalog) HTML(id string) ([]byte, string, error) {
	entry, err := c.Manifest(id)
	if err != nil {
		return nil, "", err
	}
	b, err := rootedRead(c.roots[entry.Root], entry.Path, maxExplorer)
	if err != nil || digest(b) != entry.SHA {
		return nil, "", errUntrusted
	}
	return b, entry.SHA, nil
}

// Hash and parse the very same bytes. Reopening by name after hashing would
// permit an in-root substitution between validation and the graph read.
type sourceFS struct {
	root   *os.Root
	hashes map[string]string
}
type checkedFile struct {
	*bytes.Reader
	info fs.FileInfo
}

func (f *checkedFile) Close() error               { return nil }
func (f *checkedFile) Stat() (fs.FileInfo, error) { return f.info, nil }
func (s sourceFS) Open(name string) (fs.File, error) {
	pin, ok := s.hashes[name]
	if !ok || !validRelative(name) {
		return nil, errUntrusted
	}
	f, err := s.root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, errUntrusted
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, errUntrusted
	}
	b, err := readLimited(f, 4<<20)
	if err != nil || digest(b) != pin {
		return nil, errUntrusted
	}
	return &checkedFile{bytes.NewReader(b), info}, nil
}

func (c *Catalog) Graph(id string) ([]explorer.Node, error) {
	a, err := c.find(id)
	if err != nil {
		return nil, err
	}
	if len(a.files) == 0 {
		return nil, errUntrusted
	}
	return explorer.ParseLeanSourceGraph(sourceFS{c.roots[a.Source], a.hashes}, a.files)
}

var trackSegment = regexp.MustCompile(`^track[0-9]+(?:[-_][a-z0-9_-]+)?$`)

// inferArchiveTrack returns the unique track directory segment under out/ when
// an audit-receipt.json omits a track field, or "" if absent or ambiguous.
func inferArchiveTrack(receiptPath string) string {
	dir := path.Dir(receiptPath)
	found := ""
	for _, seg := range strings.Split(dir, "/") {
		if seg == "" || seg == "out" {
			continue
		}
		if trackSegment.MatchString(seg) {
			if found != "" && found != seg {
				return ""
			}
			found = seg
		}
	}
	return found
}

func discoverAR(r *os.Root) ([]Archive, error) {
	var list []Archive
	if _, err := r.Lstat("out"); errors.Is(err, fs.ErrNotExist) {
		return list, nil
	}
	err := fs.WalkDir(r.FS(), "out", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Name() != "audit-receipt.json" || !d.Type().IsRegular() {
			return nil
		}
		data, err := rootedRead(r, name, 1<<20)
		if err != nil {
			return nil
		}
		p, dir, err := explorer.ReadVerifiedProof(r, data)
		if err != nil {
			return nil
		}
		var meta struct {
			Track string `json:"track"`
		}
		_ = json.Unmarshal(data, &meta)
		track := clean(meta.Track, 256)
		if track == "" {
			track = inferArchiveTrack(name)
		}
		challenge := path.Join(dir, "Challenge.lean")
		a := Archive{Title: p.Name, Source: "ar", Status: "verified", ProofDecl: p.Nodes[p.Target].Name, Track: track, SHA: p.ChallengeSHA,
			Challenges: 1, HTML: path.Join(path.Dir(name), "explorer.html"), files: []string{challenge}, hashes: map[string]string{challenge: p.ChallengeSHA}}
		for _, file := range p.Files {
			src := path.Join(dir, file.Path)
			a.files = append(a.files, src)
			a.hashes[src] = file.SHA256
		}
		list = append(list, a)
		return nil
	})
	return list, err
}

var finalVerdict = regexp.MustCompile(`\b(READY_FOR_ARXIV|APPROVED_FOR_ARCHIVE|NEEDS_MAJOR_REVISION|NEEDS_MINOR_REVISION|REJECTED|ACCEPTED)\b`)

// Summarize only the final column of a report row bound to this package.
// Earlier reports use a historical alias in the row and map it in the scope.
func referee(report, dir string) string {
	if !strings.Contains(report, dir+"/") && !strings.Contains(report, "`"+dir+"`") {
		return ""
	}
	aliases := []string{dir}
	lines := strings.Split(report, "\n")
	for _, line := range lines {
		if strings.Contains(line, dir+"/") && strings.Contains(line, "(`") {
			parts := strings.Split(line, "`")
			if len(parts) > 2 && !strings.Contains(parts[1], "/") {
				aliases = append(aliases, parts[1])
			}
		}
	}
	for _, line := range lines {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(strings.Trim(line, "| "), "|")
		if len(cells) < 2 {
			continue
		}
		for _, alias := range aliases {
			if strings.Contains(cells[0], "`"+alias+"`") {
				if v := finalVerdict.FindString(cells[len(cells)-1]); v != "" {
					return v
				}
			}
		}
	}
	return "audit recorded"
}

func discoverPapers(r *os.Root) ([]Archive, error) {
	dirs, err := fs.ReadDir(r.FS(), ".")
	if err != nil {
		return nil, err
	}
	var reports []string
	for _, d := range dirs {
		if strings.HasPrefix(d.Name(), "REFEREE_AUDIT_") && strings.HasSuffix(d.Name(), ".md") {
			if b, err := rootedRead(r, d.Name(), 1<<20); err == nil {
				reports = append(reports, string(b))
			}
		}
	}
	var list []Archive
	for _, dir := range dirs {
		name := dir.Name()
		if !dir.IsDir() || !strings.HasPrefix(name, "2026-") || !validRelative(name) {
			continue
		}
		specs, err := rootedRead(r, path.Join(name, "lean/specs.sha256"), 1<<20)
		if err != nil {
			continue
		}
		a := Archive{Title: name, Source: "papers", SHA: digest(specs), HTML: path.Join(name, "explorer/index.html"), hashes: map[string]string{}}
		if checkPaper(r, &a, string(specs)) == nil {
			a.Status = "hash_checked"
		} else {
			a.Status = "hash_mismatch"
			a.files = nil
			a.hashes = nil
		}
		for _, report := range reports {
			if v := referee(report, name); v != "" {
				a.Referee = v
			}
		}
		list = append(list, a)
	}
	return list, nil
}

func checkPaper(r *os.Root, a *Archive, specs string) error {
	base := path.Join(a.Title, "lean")
	for _, line := range strings.Split(specs, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) != 2 || !digestPattern.MatchString(parts[0]) {
			return errUntrusted
		}
		rel := strings.TrimPrefix(parts[1], "*")
		// These project-root pins are integrity evidence, not graph inputs.
		metadata := rel == "lakefile.toml" || rel == "lake-manifest.json" || rel == "lean-toolchain"
		if !validRelative(rel) || !metadata && !strings.HasSuffix(rel, ".lean") {
			return errUntrusted
		}
		name := path.Join(base, rel)
		data, err := rootedRead(r, name, 4<<20)
		if err != nil || a.hashes[name] != "" || digest(data) != parts[0] {
			return errUntrusted
		}
		a.hashes[name] = parts[0]
	}
	// specs.sha256 pins the challenges and some auxiliary modules. The
	// solution text is for source navigation only, never verification evidence.
	err := fs.WalkDir(r.FS(), base, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && strings.HasPrefix(d.Name(), ".") {
			return fs.SkipDir
		}
		if !strings.HasSuffix(name, ".lean") || name == path.Join(base, "lakefile.lean") {
			return nil
		}
		if d.Name() == "Challenge.lean" {
			if a.hashes[name] == "" {
				return errUntrusted
			}
			a.Challenges++
		}
		if a.hashes[name] == "" && strings.Contains(name, "/Solution/") {
			b, err := rootedRead(r, name, 4<<20)
			if err != nil {
				return errUntrusted
			}
			a.hashes[name] = digest(b)
		}
		if a.hashes[name] != "" {
			a.files = append(a.files, name)
		}
		return nil
	})
	if err != nil || a.Challenges == 0 {
		return errUntrusted
	}
	slices.Sort(a.files)
	return nil
}
