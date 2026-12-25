package httpapi

import (
	"bytes"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

// explicitMIMETypes guarantees offline-safe MIME types regardless of host /etc/mime.types.
var explicitMIMETypes = map[string]string{
	".js":   "text/javascript; charset=utf-8",
	".mjs":  "text/javascript; charset=utf-8",
	".css":  "text/css; charset=utf-8",
	".html": "text/html; charset=utf-8",
	".htm":  "text/html; charset=utf-8",
	".json": "application/json; charset=utf-8",
	".svg":  "image/svg+xml",
	".png":  "image/png",
	".ico":  "image/x-icon",
}

func contentTypeForExt(ext string) string {
	lower := strings.ToLower(ext)
	if ct, ok := explicitMIMETypes[lower]; ok {
		return ct
	}
	return mime.TypeByExtension(lower)
}

// hasDotSegment returns true if any path segment starts with '.' (e.g. .keep, .env, .git).
func hasDotSegment(rel string) bool {
	if rel == "" {
		return false
	}
	for _, seg := range strings.Split(rel, "/") {
		if strings.HasPrefix(seg, ".") {
			return true
		}
	}
	return false
}

func (s *Server) staticHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Safety guard: never serve HTML for any /api or /api/* route.
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			s.handleAPINotFound(w, r)
			return
		}

		// Method guard: only GET and HEAD are valid for static SPA assets.
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
			return
		}

		if s.staticFS == nil {
			http.NotFound(w, r)
			return
		}

		cleaned := path.Clean("/" + r.URL.Path)
		rel := strings.TrimPrefix(cleaned, "/")

		// Reject any dot-prefixed path segment (e.g. /css/.keep, /js/.keep, /.env).
		if hasDotSegment(rel) {
			http.NotFound(w, r)
			return
		}

		if rel == "" {
			rel = "index.html"
		}
		if !fs.ValidPath(rel) {
			http.NotFound(w, r)
			return
		}

		if s.tryServeAsset(w, r, rel) {
			return
		}

		// Missing asset with an explicit file extension returns 404 (never index.html).
		if path.Ext(rel) != "" {
			http.NotFound(w, r)
			return
		}

		// Extensionless client-side SPA route falls back to index.html.
		if !s.tryServeAsset(w, r, "index.html") {
			http.NotFound(w, r)
		}
	})
}

func (s *Server) tryServeAsset(w http.ResponseWriter, r *http.Request, name string) bool {
	f, err := s.staticFS.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return false
	}

	ext := strings.ToLower(path.Ext(name))
	if ct := contentTypeForExt(ext); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if ext == ".html" || ext == ".htm" {
		w.Header().Set("Cache-Control", "no-cache")
	}

	modTime := info.ModTime()
	if modTime.IsZero() {
		modTime = time.Time{}
	}

	if rs, ok := f.(io.ReadSeeker); ok {
		http.ServeContent(w, r, info.Name(), modTime, rs)
		return true
	}

	data, err := io.ReadAll(f)
	if err != nil {
		return false
	}
	http.ServeContent(w, r, info.Name(), modTime, bytes.NewReader(data))
	return true
}
