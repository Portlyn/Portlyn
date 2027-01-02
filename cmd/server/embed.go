package main

import (
	"embed"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

//go:embed all:frontend_dist
var embeddedFrontend embed.FS

func init() {
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

func embeddedFrontendHandler() http.Handler {
	sub, err := fs.Sub(embeddedFrontend, "frontend_dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !serveEmbeddedFile(w, r, sub, embeddedFileFor(sub, r.URL.Path)) {
			http.NotFound(w, r)
		}
	})
}

// embeddedFileFor finds the file of an address, the start page for unknown ones.
func embeddedFileFor(sub fs.FS, address string) string {
	clean := strings.TrimPrefix(address, "/")
	trimmed := strings.TrimSuffix(clean, "/")
	if clean != "" {
		for _, name := range []string{clean, trimmed + "/index.html", trimmed + ".html"} {
			if info, err := fs.Stat(sub, name); err == nil && !info.IsDir() {
				return name
			}
		}
	}
	return "index.html"
}

func serveEmbeddedFile(w http.ResponseWriter, r *http.Request, sub fs.FS, name string) bool {
	f, err := sub.Open(name)
	if err != nil {
		return false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		return false
	}
	contentType := mime.TypeByExtension(path.Ext(name))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return true
	}
	_, _ = io.Copy(w, f)
	return true
}
