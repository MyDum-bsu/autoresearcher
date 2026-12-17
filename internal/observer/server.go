package observer

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"time"
)

const ExplorerCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; connect-src 'none'; form-action 'none'; frame-ancestors 'self'"
const mainCSP = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'; frame-src 'self'; object-src 'none'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

type Auth struct {
	login    string
	bearer   [sha256.Size]byte
	hasToken bool
}

func NewAuth(login, tokenFile string) (Auth, error) {
	if strings.TrimSpace(login) != login || strings.ContainsAny(login, "\r\n,\x00") {
		return Auth{}, errUntrusted
	}
	a := Auth{login: login}
	if tokenFile != "" {
		data, err := privateFile(tokenFile, 4096)
		if err != nil {
			return Auth{}, err
		}
		token := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
		if token == "" || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
			return Auth{}, errUntrusted
		}
		a.bearer = sha256.Sum256([]byte("Bearer " + token))
		a.hasToken = true
	}
	if !a.hasToken && a.login == "" {
		return Auth{}, errors.New("owner login or private bearer file required")
	}
	return a, nil
}

type unixPeer struct{}

func (a Auth) allowed(r *http.Request) bool {
	logins := r.Header.Values("Tailscale-User-Login")
	if r.Context().Value(unixPeer{}) == true && a.login != "" && len(logins) == 1 && logins[0] == a.login {
		return true
	}
	auth := r.Header.Values("Authorization")
	if !a.hasToken || len(auth) != 1 {
		return false
	}
	sum := sha256.Sum256([]byte(auth[0]))
	return subtle.ConstantTimeCompare(a.bearer[:], sum[:]) == 1
}

type Server struct {
	auth        Auth
	ui          fs.FS
	catalog     *Catalog
	herdr       *Herdr
	herdrFailed chan struct{}
	stream      *stream
}

func NewServer(auth Auth, ui fs.FS, catalog *Catalog, herdr *Herdr) *Server {
	return &Server{auth: auth, ui: ui, catalog: catalog, herdr: herdr, stream: newStream(), herdrFailed: make(chan struct{}, 1)}
}

func (s *Server) HTTP(ctx context.Context) *http.Server {
	return &http.Server{
		Handler:     s,
		BaseContext: func(net.Listener) context.Context { return ctx },
		ConnContext: func(ctx context.Context, conn net.Conn) context.Context {
			_, unix := conn.(*net.UnixConn)
			return context.WithValue(ctx, unixPeer{}, unix)
		},
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, IdleTimeout: 45 * time.Second,
		MaxHeaderBytes: 32 << 10,
	}
}

func jsonResponse(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}

func archiveError(w http.ResponseWriter, err error) {
	if errors.Is(err, fs.ErrNotExist) {
		http.Error(w, "Unknown archive", http.StatusNotFound)
		return
	}
	http.Error(w, "Archive integrity check failed", http.StatusConflict)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", mainCSP)
	if !s.auth.allowed(r) {
		http.Error(w, "Forbidden", http.StatusForbidden)
		return
	}
	if r.Method != http.MethodGet {
		h.Set("Allow", "GET")
		http.Error(w, "Read only", http.StatusMethodNotAllowed)
		return
	}
	// Avoid ServeMux's default cleaning redirects. The API accepts only ASCII
	// opaque identifiers, never a client-provided path or a query credential.
	p := r.URL.Path
	if r.URL.RawQuery != "" || r.URL.ForceQuery || p != r.URL.EscapedPath() || !strings.HasPrefix(p, "/") ||
		(p != "/" && !validRelative(p[1:])) {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}
	if p == "/api/events" || p == "/api/snapshot" {
		data := s.stream.snapshot()
		if data == nil {
			http.Error(w, "Starting", http.StatusServiceUnavailable)
			return
		}
		if p == "/api/events" {
			s.stream.serve(w, r)
			return
		}
		h.Set("Content-Type", "application/json; charset=utf-8")
		w.Write(data)
		return
	}
	parts := strings.Split(p[1:], "/")
	switch {
	case len(parts) == 4 && parts[0] == "api" && parts[1] == "herdr" && parts[3] == "tail":
		log, err := s.herdr.Tail(r.Context(), parts[2])
		if errors.Is(err, errUnavailable) {
			select {
			case s.herdrFailed <- struct{}{}:
			default:
			}
			http.Error(w, "Herdr unavailable", http.StatusServiceUnavailable)
		} else if err != nil {
			http.Error(w, "Forbidden", http.StatusForbidden)
		} else {
			jsonResponse(w, struct {
				Text string `json:"text"`
			}{log})
		}
	case len(parts) == 4 && parts[0] == "api" && parts[1] == "archives" && parts[3] == "graph":
		nodes, err := s.catalog.Graph(parts[2])
		if err != nil {
			archiveError(w, err)
			return
		}
		jsonResponse(w, nodes)
	case len(parts) == 4 && parts[0] == "api" && parts[1] == "archives" && parts[3] == "manifest":
		entry, err := s.catalog.Manifest(parts[2])
		if err != nil {
			archiveError(w, err)
			return
		}
		jsonResponse(w, struct {
			ID  string `json:"opaque_id"`
			SHA string `json:"sha256"`
		}{entry.ID, entry.SHA})
	case len(parts) == 3 && parts[0] == "explorers" && parts[2] == "index.html":
		data, sha, err := s.catalog.HTML(parts[1])
		if err != nil {
			archiveError(w, err)
			return
		}
		h.Set("Content-Security-Policy", ExplorerCSP)
		h.Set("Content-Type", "text/html; charset=utf-8")
		h.Set("X-Explorer-SHA256", sha)
		w.Write(data)
	case p == "/" || p == "/index.html" || p == "/observer.svg" || len(parts) == 2 && parts[0] == "assets":
		name := p[1:]
		if name == "" {
			name = "index.html"
		}
		b, err := fs.ReadFile(s.ui, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		h.Set("Content-Type", mime.TypeByExtension(path.Ext(name)))
		w.Write(b)
	default:
		http.NotFound(w, r)
	}
}
