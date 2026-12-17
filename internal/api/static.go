package api

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

// static serves the embedded UI with SPA fallback to index.html.
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		fail(w, http.StatusMethodNotAllowed, "metode tidak diizinkan")
		return
	}
	if s.Static == nil {
		http.Error(w, "UI belum dibangun", http.StatusNotFound)
		return
	}
	if _, err := fs.Stat(s.Static, "index.html"); err != nil {
		http.Error(w, "UI belum dibangun: jalankan `make web` lalu build ulang server", http.StatusNotFound)
		return
	}
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p == "" {
		p = "index.html"
	}
	if st, err := fs.Stat(s.Static, p); err != nil || st.IsDir() {
		if strings.HasPrefix(p, "assets/") { // missing hashed asset: real 404
			http.NotFound(w, r)
			return
		}
		p = "index.html"
	}
	if strings.HasPrefix(p, "assets/") {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeFileFS(w, r, s.Static, p)
}
