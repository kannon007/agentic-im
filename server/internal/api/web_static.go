package api

import (
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// webStaticHandler serves a prebuilt SPA bundle (e.g. Flutter Web) from a
// root-confined directory via os.Root, preventing path traversal and symlink
// escapes while isolating /v1/* and /healthz from SPA fallback.
type webStaticHandler struct {
	root *os.Root
}

func newWebStaticHandler(webDir string) (*webStaticHandler, error) {
	cleaned := filepath.Clean(strings.TrimSpace(webDir))
	info, err := os.Stat(cleaned)
	if err != nil {
		return nil, fmt.Errorf("open OPENIM_WEB_DIR %q: %w", cleaned, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("OPENIM_WEB_DIR %q is not a directory", cleaned)
	}
	root, err := os.OpenRoot(cleaned)
	if err != nil {
		return nil, fmt.Errorf("confine OPENIM_WEB_DIR %q: %w", cleaned, err)
	}
	indexFile, err := root.Open("index.html")
	if err != nil {
		_ = root.Close()
		return nil, fmt.Errorf("OPENIM_WEB_DIR %q missing index.html: %w", cleaned, err)
	}
	_ = indexFile.Close()
	return &webStaticHandler{root: root}, nil
}

func (h *webStaticHandler) Close() error {
	if h == nil || h.root == nil {
		return nil
	}
	return h.root.Close()
}

func (h *webStaticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	rawPath := r.URL.Path
	if rawPath == "/healthz" || rawPath == "/v1" || strings.HasPrefix(rawPath, "/v1/") {
		http.NotFound(w, r)
		return
	}
	// Reject backslashes and explicit dot-dot traversal segments before cleaning.
	if strings.Contains(rawPath, "\\") || hasDotDotSegment(rawPath) {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")

	rel := strings.TrimPrefix(path.Clean("/"+rawPath), "/")
	if rel == "" || rel == "." {
		h.serveRootFile(w, r, "index.html", true)
		return
	}

	if h.tryServeFile(w, r, rel) {
		return
	}

	// Missing files with an explicit extension (e.g. .js, .html, .wasm) must 404
	// rather than returning index.html with HTTP 200.
	if path.Ext(rel) != "" {
		http.NotFound(w, r)
		return
	}

	// Extensionless SPA route fallback.
	h.serveRootFile(w, r, "index.html", true)
}

func (h *webStaticHandler) tryServeFile(w http.ResponseWriter, r *http.Request, rel string) bool {
	f, err := h.root.Open(rel)
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return false
	}

	if isNoCacheWebEntry(rel) {
		w.Header().Set("Cache-Control", "no-cache")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
}

func (h *webStaticHandler) serveRootFile(w http.ResponseWriter, r *http.Request, name string, noCache bool) {
	f, err := h.root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	if noCache {
		w.Header().Set("Cache-Control", "no-cache")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func hasDotDotSegment(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return true
		}
	}
	return false
}

func isNoCacheWebEntry(rel string) bool {
	switch path.Base(rel) {
	case "index.html", "main.dart.js", "flutter_bootstrap.js", "flutter_service_worker.js", "version.json", "manifest.json":
		return true
	default:
		return false
	}
}
