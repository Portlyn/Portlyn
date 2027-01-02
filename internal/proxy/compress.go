package proxy

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/klauspost/compress/zstd"
)

// Below this size the answer fits into one packet anyway.
const compressFrom = 1024

type encoder interface {
	io.WriteCloser
	Flush() error
	Reset(io.Writer)
}

var encoders = map[string]*sync.Pool{
	"gzip": {New: func() any { return gzip.NewWriter(io.Discard) }},
	"zstd": {New: func() any {
		writer, _ := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(512<<10), zstd.WithLowerEncoderMem(true))
		return writer
	}},
}

// compressAnswer packs text that the app sends uncompressed.
func compressAnswer(resp *http.Response, accepted string) {
	header := resp.Header
	if !compressible(header.Get("Content-Type")) || header.Get("Content-Encoding") != "" || header.Get("Content-Range") != "" ||
		resp.StatusCode < 200 || resp.StatusCode == http.StatusNoContent || resp.StatusCode == http.StatusPartialContent || resp.StatusCode == http.StatusNotModified ||
		resp.ContentLength >= 0 && resp.ContentLength < compressFrom || len(resp.Trailer) > 0 ||
		strings.Contains(strings.ToLower(strings.Join(header.Values("Cache-Control"), ",")), "no-transform") {
		return
	}
	header.Add("Vary", "Accept-Encoding")
	name := chooseEncoding(accepted)
	if name == "" || resp.Request.Method == http.MethodHead {
		return
	}
	body := &compressedBody{source: resp.Body, pool: encoders[name], chunk: make([]byte, 32<<10), live: resp.ContentLength < 0}
	body.encoder = body.pool.Get().(encoder)
	body.encoder.Reset(&body.packed)
	resp.Body, resp.ContentLength = body, -1
	header.Del("Content-Length")
	header.Del("Accept-Ranges")
	header.Set("Content-Encoding", name)
	if tag := header.Get("ETag"); strings.HasPrefix(tag, `"`) {
		header.Set("ETag", "W/"+tag)
	}
}

func compressible(contentType string) bool {
	kind, _, err := mime.ParseMediaType(contentType)
	if err != nil || kind == "text/event-stream" {
		return false
	}
	switch kind {
	case "application/json", "application/javascript", "application/xml", "application/wasm":
		return true
	}
	return strings.HasPrefix(kind, "text/") || strings.HasSuffix(kind, "+json") || strings.HasSuffix(kind, "+xml")
}

func chooseEncoding(accepted string) string {
	quality := map[string]float64{}
	for _, part := range strings.Split(accepted, ",") {
		name, params, _ := strings.Cut(strings.ToLower(strings.TrimSpace(part)), ";")
		weight := 1.0
		if raw, ok := strings.CutPrefix(strings.TrimSpace(params), "q="); ok {
			weight, _ = strconv.ParseFloat(strings.TrimSpace(raw), 64)
		}
		quality[strings.TrimSpace(name)] = weight
	}
	switch {
	case quality["zstd"] > 0 && quality["zstd"] >= quality["gzip"]:
		return "zstd"
	case quality["gzip"] > 0:
		return "gzip"
	}
	return ""
}

type compressedBody struct {
	source  io.ReadCloser
	encoder encoder
	pool    *sync.Pool
	packed  bytes.Buffer
	chunk   []byte
	// live answers of unknown length are passed on piece by piece.
	live bool
	err  error
}

func (b *compressedBody) Read(p []byte) (int, error) {
	for b.packed.Len() == 0 {
		if b.err != nil {
			return 0, b.err
		}
		n, err := b.source.Read(b.chunk)
		b.err = err
		if _, packErr := b.encoder.Write(b.chunk[:n]); packErr != nil {
			b.err = packErr
		}
		switch {
		case errors.Is(b.err, io.EOF):
			if packErr := b.encoder.Close(); packErr != nil {
				b.err = packErr
			}
		case b.live && n > 0 && b.err == nil:
			b.err = b.encoder.Flush()
		}
	}
	return b.packed.Read(p)
}

func (b *compressedBody) Close() error {
	if b.pool != nil {
		b.encoder.Reset(io.Discard)
		b.pool.Put(b.encoder)
		b.pool = nil
	}
	if b.err == nil {
		b.err = http.ErrBodyReadAfterClose
	}
	return b.source.Close()
}
