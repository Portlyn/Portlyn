package geoip

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var clock = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

func gz(t testing.TB, content []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	writer := gzip.NewWriter(&out)
	_, _ = writer.Write(content)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// hub is an updater with its own web server in place of the two sources.
type hub struct {
	*Updater
	t       *testing.T
	dir     string
	mu      sync.Mutex
	files   map[string][]byte
	asked   []string
	config  Config
	uploads map[Kind][]byte
	time    time.Time
}

func newHub(t *testing.T) *hub {
	h := &hub{t: t, dir: t.TempDir(), files: map[string][]byte{}, config: Config{Enabled: true}, uploads: map[Kind][]byte{}, time: clock}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.mu.Lock()
		h.asked = append(h.asked, strings.TrimPrefix(r.URL.Path, "/"))
		content, ok := h.files[r.URL.Path]
		h.mu.Unlock()
		if agent := r.UserAgent(); agent != "portlyn" {
			t.Errorf("the request says more than it has to: %q", agent)
		}
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(content)
	}))
	t.Cleanup(server.Close)
	client := server.Client()
	client.CheckRedirect = onlyHTTPS
	both := func(pattern string) map[Kind]string {
		return map[Kind]string{Country: server.URL + "/country" + pattern, ASN: server.URL + "/asn" + pattern}
	}
	h.restart(client, sources{primary: both(""), checksum: both(".sha256"), fallback: both("-%s.gz")})
	return h
}

func (h *hub) restart(client *http.Client, from sources) {
	h.Updater = NewUpdater(NewLookup(), Options{
		Dir:      filepath.Join(h.dir, "geo"),
		Config:   func(context.Context) (Config, error) { return h.config, nil },
		Upload:   func(_ context.Context, kind Kind) ([]byte, error) { return h.uploads[kind], nil },
		Client:   client,
		sources:  from,
		minNodes: 10,
		now:      func() time.Time { return h.time },
	})
}

func (h *hub) publish(kind Kind, content []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files["/"+string(kind)] = content
	h.files["/"+string(kind)+".sha256"] = []byte(sumOf(content) + "  file.mmdb\n")
}

func (h *hub) publishFallback(kind Kind, month string, content []byte) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files["/"+string(kind)+"-"+month+".gz"] = content
}

func (h *hub) refresh() {
	h.t.Helper()
	if err := h.Refresh(context.Background()); err != nil {
		h.t.Fatal(err)
	}
}

// step does what the background loop does once and returns the requests.
func (h *hub) step() []string {
	h.t.Helper()
	h.mu.Lock()
	h.asked = nil
	h.mu.Unlock()
	h.refresh()
	if h.due() {
		h.update(context.Background())
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.asked)
}

func (h *hub) wants(state, source, problem string) {
	h.t.Helper()
	if got := h.Status(); got.State != state || got.Source != source || got.Error != problem {
		h.t.Fatalf("got %+v, want %s from %q with problem %q", got, state, source, problem)
	}
}

func (h *hub) countryOf(address string) string {
	return h.lookup.Find(addr(address)).Country
}

func TestNothingIsRequestedWhileOff(t *testing.T) {
	h := newHub(t)
	h.config = Config{}
	if asked := h.step(); len(asked) != 0 {
		t.Fatalf("requested %v", asked)
	}
	h.UpdateNow()
	if asked := h.step(); len(asked) != 0 {
		t.Fatalf("requested %v", asked)
	}
	h.wants(StateOff, "", "")
}

func TestDownloadThenOnlyChecksumsUntilSomethingChanges(t *testing.T) {
	h := newHub(t)
	h.publish(Country, build(t, primaryCountries, clock.Add(-6*day), countries(nil)))
	h.publish(ASN, build(t, primaryOperators, clock.Add(-6*day), operators(nil)))
	h.refresh()
	h.wants(StateLoading, "", "")
	if asked := h.step(); !slices.Equal(asked, []string{"country.sha256", "country", "asn.sha256", "asn"}) {
		t.Fatalf("requested %v", asked)
	}
	h.wants(StateReady, SourcePrimary, "")
	if place := h.lookup.Find(addr("8.8.8.8")); place.Country != "US" || place.ASN != 15169 {
		t.Fatalf("got %+v", place)
	}
	if asked := h.step(); len(asked) != 0 {
		t.Fatalf("requested %v although the next check is tomorrow", asked)
	}
	if next := h.Status().NextCheckAt.Sub(clock); next < day || next > day+checkSpread {
		t.Fatalf("next check in %v", next)
	}

	h.time = clock.Add(2 * day)
	if asked := h.step(); !slices.Equal(asked, []string{"country.sha256", "asn.sha256"}) {
		t.Fatalf("requested %v for unchanged files", asked)
	}
	h.publish(Country, build(t, primaryCountries, clock.Add(day), countries(table{"203.0.113.0/24": country("FR")})))
	h.time = clock.Add(4 * day)
	if asked := h.step(); !slices.Equal(asked, []string{"country.sha256", "country", "asn.sha256"}) {
		t.Fatalf("requested %v", asked)
	}
	if got := h.countryOf("203.0.113.1"); got != "FR" {
		t.Fatalf("still the old file, got %q", got)
	}
}

func TestFilesSurviveRestart(t *testing.T) {
	h := newHub(t)
	h.publish(Country, build(t, primaryCountries, clock.Add(-day), countries(nil)))
	h.publish(ASN, build(t, primaryOperators, clock.Add(-day), operators(nil)))
	h.step()
	h.restart(h.opts.Client, h.opts.sources)
	h.refresh()
	h.wants(StateReady, SourcePrimary, "")
	if asked := h.step(); len(asked) != 0 {
		t.Fatalf("requested %v for files of yesterday", asked)
	}
	h.UpdateNow()
	if !h.Status().Updating {
		t.Fatal("does not show that it is checking")
	}
	if asked := h.step(); !slices.Equal(asked, []string{"country.sha256", "asn.sha256"}) {
		t.Fatalf("update now requested %v", asked)
	}

	path := filepath.Join(h.dir, "geo", "country.mmdb")
	if err := os.WriteFile(path, []byte("half a file"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.restart(h.opts.Client, h.opts.sources)
	h.step()
	h.wants(StateReady, SourcePrimary, "")
}

func TestBadDownloadsNeverReplaceTheFile(t *testing.T) {
	old := func() []byte { return build(t, primaryCountries, clock.Add(-20*day), countries(nil)) }
	newer := clock.Add(-day)
	good := build(t, primaryCountries, newer, countries(table{"203.0.113.0/24": country("FR")}))
	wrong := countries(nil)
	wrong["8.8.8.0/24"], wrong["133.11.0.0/16"] = country("DE"), country("DE")
	for name, tc := range map[string]struct {
		content []byte
		sum     string
		problem string
	}{
		"other checksum":     {good, sumOf([]byte("something else")), ProblemChecksum},
		"no checksum":        {good, "<html>sorry</html>", ProblemChecksum},
		"cut off":            {good[:len(good)/2], "", ProblemInvalid},
		"web page":           {[]byte("<!doctype html><title>Sign in</title>"), "", ProblemInvalid},
		"wrong countries":    {build(t, primaryCountries, newer, wrong), "", ProblemInvalid},
		"operators":          {build(t, primaryOperators, newer, operators(nil)), "", ProblemInvalid},
		"places home in AU":  {build(t, primaryCountries, newer, countries(table{"192.168.1.0/24": country("AU")})), "", ProblemInvalid},
		"built in future":    {build(t, primaryCountries, clock.Add(9*day), countries(nil)), "", ProblemInvalid},
		"older than current": {build(t, primaryCountries, clock.Add(-30*day), countries(table{"203.0.113.0/24": country("FR")})), "", ""},
		"too large":          {make([]byte, maxFileBytes+1), "", ProblemInvalid},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHub(t)
			h.publish(ASN, build(t, primaryOperators, newer, operators(nil)))
			h.publish(Country, old())
			h.step()
			h.publish(Country, tc.content)
			if tc.sum != "" {
				h.files["/country.sha256"] = []byte(tc.sum)
			}
			h.time = clock.Add(2 * day)
			h.step()
			h.wants(StateReady, SourcePrimary, tc.problem)
			if h.countryOf("8.8.8.8") != "US" || h.countryOf("203.0.113.1") != "" {
				t.Fatal("the file was replaced")
			}
			left, _ := filepath.Glob(filepath.Join(h.dir, "geo", "download-*"))
			if len(left) != 0 {
				t.Fatalf("left %v behind", left)
			}
		})
	}
}

func TestRetriesSlowDown(t *testing.T) {
	h := newHub(t)
	for i, want := range []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, day, day} {
		if len(h.step()) == 0 {
			t.Fatalf("attempt %d was not made", i)
		}
		h.wants(StateFailed, "", ProblemMissing)
		if got := h.Status().NextCheckAt.Sub(h.time); got != want {
			t.Fatalf("attempt %d waits %v, want %v", i, got, want)
		}
		h.time = h.time.Add(want)
	}
	h.config = Config{}
	h.step()
	h.config = Config{Enabled: true}
	h.refresh()
	h.wants(StateLoading, "", "")
	if !h.due() {
		t.Fatal("turning it on again has to try at once")
	}
}

func TestSecondSource(t *testing.T) {
	h := newHub(t)
	december := build(t, fallbackCountries, time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC), countries(nil))
	h.publishFallback(Country, "2026-12", gz(t, december))
	h.time = time.Date(2027, 1, 1, 1, 0, 0, 0, time.UTC)
	if asked := h.step(); !slices.Contains(asked, "country-2027-01.gz") || !slices.Contains(asked, "country-2026-12.gz") {
		t.Fatalf("requested %v", asked)
	}
	h.wants(StateReady, SourceFallback, ProblemMissing)

	stale := build(t, primaryCountries, clock.Add(-60*day), countries(table{"203.0.113.0/24": country("FR")}))
	h.publish(Country, stale)
	h.time = h.time.Add(2 * day)
	h.step()
	h.time = h.time.Add(2 * day)
	if asked := h.step(); slices.Contains(asked, "country") {
		t.Fatalf("downloads a file again that is older than the current one: %v", asked)
	}
	if got := h.Status().Source; got != SourceFallback {
		t.Fatalf("went back to older data from %s", got)
	}
	h.publish(Country, build(t, primaryCountries, h.time.Add(-day), countries(nil)))
	h.time = h.time.Add(2 * day)
	h.step()
	if got := h.Status().Source; got != SourcePrimary {
		t.Fatalf("still uses %s", got)
	}

	delete(h.files, "/country.sha256")
	h.publishFallback(Country, "2027-01", gz(t, build(t, fallbackCountries, h.time, countries(nil))))
	h.time = h.time.Add(10 * day)
	h.step()
	if got := h.Status(); got.Source != SourcePrimary || got.Error != ProblemMissing {
		t.Fatalf("left recent data for the second source: %+v", got)
	}
	h.time = h.time.Add(45 * day)
	h.publishFallback(Country, h.time.Format("2006-01"), gz(t, build(t, fallbackCountries, h.time.Add(-day), countries(nil))))
	h.step()
	if got := h.Status().Source; got != SourceFallback {
		t.Fatalf("keeps outdated data from %s", got)
	}
}

func TestArchiveThatUnpacksToTooMuchIsRefused(t *testing.T) {
	h := newHub(t)
	h.publishFallback(Country, "2026-12", gz(t, make([]byte, maxFileBytes+1)))
	h.step()
	h.wants(StateFailed, "", ProblemMissing)
}

func TestRedirectAwayFromHTTPSIsRefused(t *testing.T) {
	h := newHub(t)
	server := httptest.NewTLSServer(http.RedirectHandler("http://example.test/file", http.StatusFound))
	defer server.Close()
	h.opts.Client = server.Client()
	h.opts.Client.CheckRedirect = onlyHTTPS
	h.opts.sources.checksum = map[Kind]string{Country: server.URL, ASN: server.URL}
	h.opts.sources.fallback = map[Kind]string{Country: server.URL + "/%s", ASN: server.URL + "/%s"}
	h.step()
	h.wants(StateFailed, "", ProblemUnreachable)
	if problem := h.Updater.problem.Error(); strings.Contains(problem, "example.test") || !strings.Contains(problem, "without https") {
		t.Fatalf("got %q", problem)
	}
}

func TestSwitchingOffStopsADownload(t *testing.T) {
	h := newHub(t)
	h.publish(Country, build(t, primaryCountries, clock, countries(nil)))
	started, finish := make(chan struct{}), make(chan struct{})
	slow := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(started)
		select {
		case <-finish:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer close(finish)
	h.opts.Client = slow.Client()
	h.opts.sources.checksum = map[Kind]string{Country: slow.URL, ASN: slow.URL}
	h.refresh()
	done := make(chan struct{})
	go func() { defer close(done); h.update(context.Background()) }()
	<-started
	h.wants(StateLoading, "", "")
	h.config = Config{}
	h.refresh()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the download goes on")
	}
	h.wants(StateOff, "", "")
	if h.lookup.Available() {
		t.Fatal("still answers")
	}
}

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
	h.config.Path = path + ".gone"
	h.step()
	h.wants(StateFailed, "", ProblemOwnFile)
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

func TestOutdated(t *testing.T) {
	h := newHub(t)
	h.publish(Country, build(t, primaryCountries, clock, countries(nil)))
	h.publish(ASN, build(t, primaryOperators, clock, operators(nil)))
	h.step()
	h.time = clock.Add(46 * day)
	h.wants(StateOutdated, SourcePrimary, "")
}

// The addresses and the layout changed twice in 2026. A weekly job runs this.
func TestRealSources(t *testing.T) {
	if os.Getenv("PORTLYN_TEST_GEO_SOURCES") == "" {
		t.Skip("set PORTLYN_TEST_GEO_SOURCES=1 to download the real files")
	}
	for _, source := range []string{SourcePrimary, SourceFallback} {
		lookup := NewLookup()
		updater := NewUpdater(lookup, Options{Dir: t.TempDir(), Config: func(context.Context) (Config, error) { return Config{Enabled: true}, nil }})
		if err := updater.Refresh(context.Background()); err != nil {
			t.Fatal(err)
		}
		for _, kind := range kinds {
			var err error
			if source == SourcePrimary {
				err = updater.fetchPrimary(context.Background(), kind, nil)
			} else {
				err = updater.fetchFallback(context.Background(), kind, time.Now())
			}
			if err != nil {
				t.Errorf("%s %s: %v", source, kind, err)
			}
		}
		status := updater.Status()
		t.Log(fmt.Sprintf("%+v", status), status.BuiltAt)
		if status.Source != source || status.OperatorSource != source {
			t.Errorf("got %+v", status)
		}
	}
}
