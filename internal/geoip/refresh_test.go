package geoip

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOwnFileIsReadAgainWhenItChanges(t *testing.T) {
	h := newHub(t)
	path := filepath.Join(h.dir, "own.mmdb")
	h.config = Config{Enabled: true, Path: path}
	if asked := h.step(); len(asked) != 0 {
		t.Fatalf("requested %v with an own file", asked)
	}
	h.wants(StateFailed, "", ProblemOwnFile)

	write := func(content []byte, changed time.Time) {
		t.Helper()
		if err := os.WriteFile(path, content, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, changed, changed); err != nil {
			t.Fatal(err)
		}
	}
	write(build(t, "GeoLite2-Country", clock, countries(nil)), clock)
	h.step()
	h.wants(StateReady, SourceOwnFile, "")
	write(build(t, "GeoLite2-Country", clock, countries(table{"203.0.113.0/24": country("FR")})), clock.Add(time.Hour))
	h.step()
	if got := h.countryOf("203.0.113.1"); got != "FR" {
		t.Fatalf("still the old file, got %q", got)
	}

	write([]byte("copying"), clock.Add(2*time.Hour))
	h.step()
	h.wants(StateReady, SourceOwnFile, ProblemOwnFile)
	if got := h.countryOf("203.0.113.1"); got != "FR" {
		t.Fatal("dropped the last good file")
	}
	for _, other := range []string{path + ".gone", h.dir, "/dev/zero"} {
		h.config.Path = other
		h.step()
		h.wants(StateFailed, "", ProblemOwnFile)
	}
}

func TestUploadReachesEveryHubAndStopsDownloads(t *testing.T) {
	content := build(t, "GeoLite2-Country", clock, countries(table{"203.0.113.0/24": country("FR")}))
	upload, err := readUpload(bytes.NewReader(gz(t, content)), 10)
	if err != nil || upload.Kind != Country || upload.SHA256 != sumOf(content) {
		t.Fatalf("got %+v, %v", upload, err)
	}
	for range 2 {
		h := newHub(t)
		h.publish(Country, build(t, primaryCountries, clock, countries(nil)))
		h.config.Uploads = map[Kind]string{Country: upload.SHA256}
		h.uploads[Country] = upload.Packed
		if asked := h.step(); len(asked) != 0 {
			t.Fatalf("requested %v", asked)
		}
		h.wants(StateReady, SourceUpload, "")
		if got := h.countryOf("203.0.113.1"); got != "FR" {
			t.Fatalf("got %q", got)
		}

		h.uploads = nil
		h.restart(h.opts.Client, h.opts.sources)
		h.step()
		h.wants(StateReady, SourceUpload, "")

		h.config.Uploads = nil
		h.step()
		h.wants(StateReady, SourcePrimary, ProblemMissing)
	}
}

func TestOldFileStaysUntilTheUploadIsThere(t *testing.T) {
	h := newHub(t)
	h.publish(Country, build(t, primaryCountries, clock, countries(nil)))
	h.step()
	content := build(t, "GeoLite2-Country", clock, countries(table{"203.0.113.0/24": country("FR")}))
	h.config.Uploads = map[Kind]string{Country: sumOf(content)}
	h.step()
	if h.Status().Error == "" || h.countryOf("8.8.8.8") != "US" {
		t.Fatalf("got %+v", h.Status())
	}
	h.uploads[Country] = gz(t, content)
	h.step()
	h.wants(StateReady, SourceUpload, "")
	if got := h.countryOf("203.0.113.1"); got != "FR" {
		t.Fatalf("got %q", got)
	}
}

func TestUploadOfTheCurrentFileCountsAsAutomaticLater(t *testing.T) {
	h := newHub(t)
	content := build(t, primaryCountries, clock.Add(-day), countries(nil))
	h.publish(Country, content)
	h.publish(ASN, build(t, primaryOperators, clock.Add(-day), operators(nil)))
	h.config.Uploads = map[Kind]string{Country: sumOf(content)}
	h.uploads[Country] = gz(t, content)
	h.step()
	h.wants(StateReady, SourceUpload, "")
	h.config.Uploads = nil
	if asked := h.step(); slices.Contains(asked, "country") {
		t.Fatalf("downloaded the same file again: %v", asked)
	}
	h.wants(StateReady, SourcePrimary, "")
}

func TestReadUploadExplainsWhatIsWrong(t *testing.T) {
	for want, content := range map[string][]byte{
		"not an .mmdb file": []byte("hello"),
		"not complete":      build(t, primaryCountries, clock, countries(nil)),
	} {
		if _, err := ReadUpload(bytes.NewReader(content)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
	}
}
