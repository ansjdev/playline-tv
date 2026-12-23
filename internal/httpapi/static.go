package httpapi

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
)

// staticFiles serves the embedded front. Text files are gzipped once and kept in memory: the TV
// downloads less and the server compresses nothing twice.
type staticFiles struct {
	fsys fs.FS
	mu   sync.Mutex
	gz   map[string][]byte
}

func newStatic(fsys fs.FS) *staticFiles { return &staticFiles{fsys: fsys, gz: map[string][]byte{}} }

func compressible(name string) bool {
	switch path.Ext(name) {
	case ".js", ".css", ".html", ".svg", ".json", ".txt", ".webmanifest":
		return true
	}
	return false
}

func (st *staticFiles) serve(w http.ResponseWriter, r *http.Request, name, cache string) bool {
	if st.fsys == nil {
		return false
	}
	data, err := fs.ReadFile(st.fsys, name)
	if err != nil {
		return false
	}
	ctype := mime.TypeByExtension(path.Ext(name))
	if ctype == "" {
		ctype = http.DetectContentType(data)
	}
	h := w.Header()
	h.Set("Content-Type", ctype)
	h.Set("Cache-Control", cache)
	h.Set("X-Content-Type-Options", "nosniff")
	if compressible(name) && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") && len(data) > 512 {
		h.Set("Content-Encoding", "gzip")
		h.Add("Vary", "Accept-Encoding")
		data = st.gzipped(name, data)
	}
	w.Write(data)
	return true
}

func (st *staticFiles) gzipped(name string, data []byte) []byte {
	st.mu.Lock()
	defer st.mu.Unlock()
	if z, ok := st.gz[name]; ok {
		return z
	}
	var b bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
	zw.Write(data)
	zw.Close()
	st.gz[name] = b.Bytes()
	return st.gz[name]
}

const notBuilt = `<!DOCTYPE html><html lang="pt-BR"><meta charset="utf-8"><title>Playline</title>
<body style="font:20px system-ui;background:#121212;color:#fff;padding:40px">
<h1>Playline</h1><p>A interface não foi compilada neste executável.</p>
<p>Rode <code>npm ci &amp;&amp; npm run build</code> na pasta <code>web/</code> e compile de novo, ou baixe a versão da Release.</p>`

// page serves one of the front's HTML pages with the page security headers.
func (s *Server) page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		securityHeaders(w, pageCSP)
		if !s.static.serve(w, r, name, "no-cache") {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			io.WriteString(w, notBuilt)
		}
	}
}

func (s *Server) jamPage(w http.ResponseWriter, r *http.Request) {
	if !s.d.Settings.Get().Jam {
		http.NotFound(w, r)
		return
	}
	s.page("jam.html")(w, r)
}

// asset serves /assets/* (file names carry a content hash, so they are cached forever).
func (s *Server) asset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if !s.static.serve(w, r, name, "public, max-age=31536000, immutable") {
		http.NotFound(w, r)
	}
}

// rootFile serves other files at the root of the front (favicon…), never the HTML pages.
func (s *Server) rootFile(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" || strings.Contains(name, "/") || strings.HasSuffix(name, ".html") ||
		!s.static.serve(w, r, name, "public, max-age=86400") {
		http.NotFound(w, r)
	}
}

// customPage serves the HTML mounted at creation (/config/page.html or playline-data/page.html),
// sandboxed. It is read on every request, so editing the file needs no restart.
func (s *Server) customPage(w http.ResponseWriter, r *http.Request) {
	p := s.d.Config.PagePath
	if p == "" {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	securityHeaders(w, customCSP)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	io.Copy(w, io.LimitReader(f, 5<<20))
}
