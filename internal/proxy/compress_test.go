package proxy

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"

	"portlyn/internal/domain"
)

func TestTextIsCompressed(t *testing.T) {
	text := strings.Repeat("the same words again ", 500)
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", r.URL.Query().Get("type"))
		w.Header().Set("ETag", `"1"`)
		if encoding := r.URL.Query().Get("encoding"); encoding != "" {
			w.Header().Set("Content-Encoding", encoding)
		}
		if r.URL.Path == "/short" {
			_, _ = io.WriteString(w, "ok")
			return
		}
		_, _ = io.WriteString(w, text)
	})
	m := newRuntimeManager(deliveredRoute(app.URL, "/", domain.StoredDelivery{Compress: true}))
	for _, c := range []struct{ accept, path, want string }{
		{"gzip, deflate, br, zstd", "/?type=text/html", "zstd"},
		{"gzip", "/?type=application/json", "gzip"},
		{"zstd;q=0, gzip;q=0.5", "/?type=image/svg%2Bxml", "gzip"},
		{"br", "/?type=text/css", ""},
		{"gzip;q=0", "/?type=text/css", ""},
		{"gzip", "/?type=image/png", ""},
		{"gzip", "/?type=text/event-stream", ""},
		{"gzip", "/?type=text/html&encoding=br", "br"},
		{"gzip", "/short?type=text/html", ""},
	} {
		rec := askWith(m, http.MethodGet, "http://app.example.com"+c.path, nil, map[string]string{"Accept-Encoding": c.accept})
		if got := rec.Header().Get("Content-Encoding"); got != c.want {
			t.Errorf("%+v: encoded as %q", c, got)
			continue
		}
		var body io.Reader = rec.Body
		switch c.want {
		case "gzip":
			body, _ = gzip.NewReader(rec.Body)
		case "zstd":
			body, _ = zstd.NewReader(rec.Body)
		default:
			continue
		}
		if plain, err := io.ReadAll(body); err != nil || string(plain) != text {
			t.Errorf("%+v: %d bytes, %v", c, len(plain), err)
		}
		if rec.Header().Get("Content-Length") != "" || rec.Header().Get("ETag") != `W/"1"` || rec.Header().Get("Vary") != "Accept-Encoding" {
			t.Errorf("%+v: headers %v", c, rec.Header())
		}
	}
	plain := newRuntimeManager(deliveredRoute(app.URL, "/", domain.StoredDelivery{}))
	if rec := askWith(plain, http.MethodGet, "http://app.example.com/?type=text/html", nil, map[string]string{"Accept-Encoding": "gzip"}); rec.Header().Get("Content-Encoding") != "" {
		t.Error("compressed without being asked to")
	}
}

func TestCompressedPagesStillArrivePieceByPiece(t *testing.T) {
	next := make(chan struct{})
	app := startApp(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = io.WriteString(w, "first")
		_ = http.NewResponseController(w).Flush()
		<-next
	})
	defer close(next)
	hub := httptest.NewServer(newRuntimeManager(deliveredRoute(app.URL, "/", domain.StoredDelivery{Compress: true})).Handler())
	defer hub.Close()
	req, _ := http.NewRequest(http.MethodGet, hub.URL, nil)
	req.Host = "app.example.com"
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	unpacked, err := gzip.NewReader(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	piece := make([]byte, 5)
	if _, err := io.ReadFull(unpacked, piece); err != nil || string(piece) != "first" {
		t.Fatalf("%q %v", piece, err)
	}
}
