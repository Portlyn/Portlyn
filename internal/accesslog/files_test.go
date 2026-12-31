package accesslog

import (
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

var day = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

// newFiles leaves out the background work, which looks at the real date.
func newFiles(t *testing.T, dir string) *Recorder {
	t.Helper()
	files, err := openFileStore(dir, 0, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(files.close)
	rec := &Recorder{files: files, scans: make(chan struct{}, 1), exports: make(chan struct{}, 1)}
	rec.settings.Store(&Settings{})
	return rec
}

func write(t *testing.T, rec *Recorder, entries ...Entry) {
	t.Helper()
	for _, entry := range entries {
		rec.write(entry)
	}
	if err := rec.files.flush(); err != nil {
		t.Fatal(err)
	}
}

func numbered(from, count int, start time.Time, step time.Duration) []Entry {
	out := make([]Entry, count)
	for i := range out {
		out[i] = Entry{Time: start.Add(time.Duration(i) * step), Host: "app.example.com", Path: "/" + strconv.Itoa(from+i), Method: "GET", Status: 200, Outcome: OutcomeProxied, ServiceID: 1, RemoteAddr: "203.0.113.7"}
	}
	return out
}

func paths(entries []Entry) string {
	out := make([]string, len(entries))
	for i, entry := range entries {
		out[i] = strings.TrimPrefix(entry.Path, "/")
	}
	return strings.Join(out, " ")
}

// readAll follows the cursors and fails when a page repeats or skips something.
func readAll(t *testing.T, rec *Recorder, f Filter, size int) []Entry {
	t.Helper()
	var out []Entry
	for before := ""; ; {
		page, err := rec.Read(context.Background(), f, before, "", size)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, page.Items...)
		if page.Next == "" {
			return out
		}
		before = page.Next
	}
}

func TestRequestsSurviveARestart(t *testing.T) {
	dir := t.TempDir()
	start := func() *Recorder {
		rec, err := New(Options{Dir: dir})
		if err != nil || rec.files == nil {
			t.Fatal("the folder was not used", err)
		}
		return rec
	}
	now := time.Now()
	rec := start()
	for _, entry := range numbered(1, 3, now, time.Millisecond) {
		rec.Record(entry)
	}
	rec.Close()
	rec.Record(Entry{Time: now, Path: "/late"})

	rec = start()
	for _, entry := range numbered(4, 2, now, time.Millisecond) {
		rec.Record(entry)
	}
	rec.Close()
	rec = start()
	defer rec.Close()
	if got := paths(rec.List(Filter{}, 10)); got != "5 4 3 2 1" {
		t.Fatalf("got %q", got)
	}
}

func TestPagingSeesEveryRequestOnce(t *testing.T) {
	dir := t.TempDir()
	rec := newFiles(t, dir)
	// Three days, the first two get compressed between the pages.
	write(t, rec, numbered(1, 500, day.Add(-48*time.Hour), time.Minute)...)
	write(t, rec, numbered(501, 500, day.Add(-24*time.Hour), time.Minute)...)
	write(t, rec, numbered(1001, 500, day, time.Second)...)

	first, err := rec.Read(context.Background(), Filter{}, "", "", 700)
	if err != nil || len(first.Items) != 700 || first.Next == "" {
		t.Fatalf("%d items, next %q, %v", len(first.Items), first.Next, err)
	}
	if err := rec.files.tidy(day.Add(time.Hour), 30); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "2026-12-28.log.gz")); err != nil {
		t.Fatalf("yesterday is not compressed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "2026-12-28.log")); !os.IsNotExist(err) {
		t.Fatal("the plain file stayed")
	}
	second, err := rec.Read(context.Background(), Filter{}, first.Next, "", 1000)
	if err != nil || second.Next != "" {
		t.Fatalf("next %q, %v", second.Next, err)
	}
	all := append(first.Items, second.Items...)
	if len(all) != 1500 {
		t.Fatalf("%d requests", len(all))
	}
	for i, entry := range all {
		if want := "/" + strconv.Itoa(1500-i); entry.Path != want {
			t.Fatalf("place %d has %s, want %s", i, entry.Path, want)
		}
	}
}

func TestACompressedDayIsAnOrdinaryGzipFile(t *testing.T) {
	dir := t.TempDir()
	rec := newFiles(t, dir)
	write(t, rec, numbered(1, 200, day, time.Minute)...)
	if err := rec.files.tidy(day.Add(24*time.Hour), 30); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(filepath.Join(dir, "2026-12-30.log.gz"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(reader)
	if err != nil || strings.Count(string(content), "\n") != 200 {
		t.Fatalf("%d lines, %v", strings.Count(string(content), "\n"), err)
	}
}

func TestSearchFindsAndPassesOver(t *testing.T) {
	rec := newFiles(t, t.TempDir())
	person := uint(7)
	write(t, rec, numbered(1, 100, day, time.Minute)...)
	write(t, rec,
		Entry{Time: day.Add(3 * time.Hour), Host: "photos.example.com", Path: "/albums/Summer", Method: "POST", Status: 403, Outcome: "denied", Reason: "blocked_country", ServiceID: 2, RemoteAddr: "198.51.100.4", Country: "FR"},
		Entry{Time: day.Add(3 * time.Hour), Host: "photos.example.com", Path: "/", Method: "GET", Status: 302, Outcome: "denied", Reason: "login_required", ServiceID: 2, RemoteAddr: "198.51.100.5", Country: "DE"},
		Entry{Time: day.Add(4 * time.Hour), Host: "photos.example.com", Path: "/api", Method: "GET", Status: 502, Outcome: OutcomeProxied, ServiceID: 2, UserID: &person, UserEmail: "lena@example.com", UserAgent: "curl/8.5.0", RemoteAddr: "2001:db8::1"},
	)
	if err := rec.files.tidy(day.Add(24*time.Hour), 30); err != nil {
		t.Fatal(err)
	}
	write(t, rec, numbered(101, 5, day.Add(24*time.Hour), time.Minute)...)
	for name, c := range map[string]struct {
		filter Filter
		want   int
	}{
		"everything":         {Filter{}, 108},
		"service":            {Filter{ServiceID: 2}, 3},
		"status class":       {Filter{Status: "5xx"}, 1},
		"method":             {Filter{Method: "post"}, 1},
		"address":            {Filter{IP: "198.51.100."}, 2},
		"refused":            {Filter{Outcome: ResultRefused}, 1},
		"sent to sign in":    {Filter{Outcome: ResultSignIn}, 1},
		"both, as before":    {Filter{Outcome: "denied"}, 2},
		"country":            {Filter{Countries: []string{"FR"}}, 1},
		"user":               {Filter{UserID: 7}, 1},
		"user by name":       {Filter{Query: "LENA@example"}, 1},
		"host and path":      {Filter{Query: "photos.example.com/albums"}, 1},
		"words in any order": {Filter{Query: "summer photos"}, 1},
		"browser":            {Filter{Query: "curl/8.5"}, 1},
		"nothing":            {Filter{Query: "summer curl"}, 0},
		"time":               {Filter{Since: day.Add(3 * time.Hour), Before: day.Add(4 * time.Hour)}, 2},
	} {
		if got := len(readAll(t, rec, c.filter, 2)); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

func TestLiveAsksOnlyForWhatIsNew(t *testing.T) {
	for name, rec := range map[string]*Recorder{"files": newFiles(t, t.TempDir()), "memory": {memory: newMemory(10), scans: make(chan struct{}, 1)}} {
		add := func(entries ...Entry) {
			if rec.files != nil {
				write(t, rec, entries...)
				return
			}
			for _, entry := range entries {
				rec.memory.add(entry)
			}
		}
		start, err := rec.Read(context.Background(), Filter{}, "", "", 10)
		if err != nil || start.Newest == "" {
			t.Fatalf("%s: %+v %v", name, start, err)
		}
		changed := rec.Changed()
		add(numbered(1, 3, day, time.Second)...)
		select {
		case <-changed:
		case <-time.After(time.Second):
			t.Fatalf("%s: nobody was told", name)
		}
		next, err := rec.Read(context.Background(), Filter{}, "", start.Newest, 10)
		if err != nil || paths(next.Items) != "3 2 1" {
			t.Fatalf("%s: got %q, %v", name, paths(next.Items), err)
		}
		add(numbered(4, 1, day.Add(24*time.Hour), time.Second)...)
		last, err := rec.Read(context.Background(), Filter{}, "", next.Newest, 10)
		if err != nil || paths(last.Items) != "4" || last.Next != "" {
			t.Fatalf("%s: got %q, next %q, %v", name, paths(last.Items), last.Next, err)
		}
	}
}

func TestOldDaysGoAndTheFolderStaysSmall(t *testing.T) {
	dir := t.TempDir()
	rec := newFiles(t, dir)
	for back := 9; back >= 0; back-- {
		write(t, rec, numbered(back, 1, day.AddDate(0, 0, -back), time.Second)...)
	}
	if err := rec.files.tidy(day, 7); err != nil {
		t.Fatal(err)
	}
	if got := paths(rec.List(Filter{}, 100)); got != "0 1 2 3 4 5 6" {
		t.Fatalf("got %q", got)
	}

	rec.files.maxBytes, rec.files.partBytes = 60_000, 20_000
	write(t, rec, numbered(1, 2000, day, time.Millisecond)...)
	if err := rec.files.tidy(day, 7); err != nil {
		t.Fatal(err)
	}
	if size, _ := rec.Usage(); size > 60_000+20_000 {
		t.Fatalf("the folder has %d bytes", size)
	}
	got := rec.List(Filter{}, 1000)
	if len(got) != 1000 || got[0].Path != "/2000" || got[999].Path != "/1001" {
		t.Fatalf("a day in parts lost requests: %d", len(got))
	}
}

func TestNothingIsKeptLongerWithoutVisitors(t *testing.T) {
	rec := newFiles(t, t.TempDir())
	write(t, rec, numbered(1, 1, day, time.Second)...)
	if err := rec.files.tidy(day.AddDate(0, 0, 1), 1); err != nil {
		t.Fatal(err)
	}
	if got := rec.List(Filter{}, 10); len(got) != 0 {
		t.Fatalf("%d requests stayed", len(got))
	}
}

func TestACrashCostsOneLineAtMost(t *testing.T) {
	dir := t.TempDir()
	rec := newFiles(t, dir)
	write(t, rec, numbered(1, 300, day, time.Minute)...)
	rec.files.close()
	path := filepath.Join(dir, "2026-12-30.log")
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = file.WriteString(`{"time":"2026-12-30T20:`)
	_ = file.Close()

	for name, damage := range map[string]func() error{
		"torn line":    func() error { return nil },
		"no index":     func() error { return os.Remove(filepath.Join(dir, "2026-12-30.idx")) },
		"broken index": func() error { return os.WriteFile(filepath.Join(dir, "2026-12-30.idx"), []byte("{\"at\":5}\n"), 0o600) },
	} {
		if err := damage(); err != nil {
			t.Fatal(name, err)
		}
		rec = newFiles(t, dir)
		if got := len(readAll(t, rec, Filter{}, 1000)); got != 300 {
			t.Fatalf("%s: %d requests", name, got)
		}
		rec.files.close()
	}

	rec = newFiles(t, dir)
	if err := rec.files.tidy(day.Add(24*time.Hour), 30); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "2026-12-30.idx")); err != nil {
		t.Fatal(err)
	}
	if err := rec.files.tidy(day.Add(24*time.Hour), 30); err != nil {
		t.Fatal(err)
	}
	if got := len(readAll(t, rec, Filter{}, 1000)); got != 300 {
		t.Fatalf("compressed without index: %d requests", got)
	}
}

func TestRefusedAddressesAreCounted(t *testing.T) {
	rec := newFiles(t, t.TempDir())
	refused := func(address string, at time.Time) Entry {
		return Entry{Time: at, RemoteAddr: address, Outcome: "denied", Reason: "blocked_country", Country: "FR", ServiceID: 3}
	}
	write(t, rec, refused("198.51.100.1", day), refused("198.51.100.2", day), refused("198.51.100.1", day.Add(2*time.Hour)))
	write(t, rec, Entry{Time: day, RemoteAddr: "198.51.100.9", Outcome: "denied", Reason: "login_required"})
	if err := rec.files.tidy(day.Add(24*time.Hour), 30); err != nil {
		t.Fatal(err)
	}
	write(t, rec, refused("198.51.100.1", day.Add(25*time.Hour)))
	got, err := rec.Refused(context.Background(), day)
	if err != nil || len(got) != 2 || got[0].Address != "198.51.100.1" || got[0].Count != 3 || !got[0].Last.Equal(day.Add(25*time.Hour)) || got[0].ServiceID != 3 {
		t.Fatalf("%+v %v", got, err)
	}
	if got, _ := rec.Refused(context.Background(), day.Add(24*time.Hour)); len(got) != 1 || got[0].Count != 1 {
		t.Fatalf("%+v", got)
	}
}

func TestDevicesAndTheirPeopleAreFound(t *testing.T) {
	rec := newFiles(t, t.TempDir())
	guest := uint(8)
	phone := Entry{Method: "GET", Status: 200, Outcome: OutcomeProxied, RemoteAddr: "10.42.0.7", Device: "Lena's phone", DeviceID: 1, DeviceUserID: 7}
	entries := make([]Entry, 0, 3)
	for i, change := range []func(*Entry){
		func(*Entry) {},
		func(entry *Entry) { entry.UserID = &guest },
		func(entry *Entry) { entry.Device, entry.DeviceID, entry.DeviceUserID = "", 0, 0 },
	} {
		entry := phone
		// One block each, so that the index has to know the device as well.
		entry.Time, entry.Path = day.Add(time.Duration(i)*time.Hour), "/"+strconv.Itoa(i)
		change(&entry)
		entries = append(entries, entry)
	}
	rec.settings.Store(&Settings{Addresses: AddressesShort})
	write(t, rec, entries...)
	for want, f := range map[string]Filter{
		"1 0":   {DeviceID: 1},
		"1":     {UserID: 8},
		"":      {DeviceID: 2},
		"2 1 0": {IP: "10.42.0.0/24"},
	} {
		if got := paths(readAll(t, rec, f, 10)); got != want {
			t.Errorf("%+v: %q, want %q", f, got, want)
		}
	}
	for _, f := range []Filter{{UserID: 7}, {Query: "phone"}} {
		if got := paths(readAll(t, rec, f, 10)); got != "1 0" {
			t.Errorf("%+v: %q", f, got)
		}
	}
}

func TestARefusedDeviceIsNamedWhileItsAddressIsKnown(t *testing.T) {
	for mode, want := range map[string]RefusedAddress{
		AddressesFull:  {Address: "10.42.0.7", Count: 1, Last: day, Device: "Phone"},
		AddressesShort: {Address: "10.42.0.0/24", Count: 1, Last: day},
	} {
		rec := newFiles(t, t.TempDir())
		rec.settings.Store(&Settings{Addresses: mode})
		write(t, rec, Entry{Time: day, Outcome: outcomeDenied, Reason: "authz", RemoteAddr: "10.42.0.7", Device: "Phone", DeviceID: 1})
		if got, err := rec.Refused(context.Background(), day.Add(-time.Hour)); err != nil || len(got) != 1 || got[0] != want {
			t.Errorf("%s: %+v %v", mode, got, err)
		}
	}
}
