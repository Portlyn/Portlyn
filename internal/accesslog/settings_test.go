package accesslog

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAddressesAreStoredAsWanted(t *testing.T) {
	for _, c := range []struct{ mode, in, want string }{
		{AddressesFull, "203.0.113.77", "203.0.113.77"},
		{AddressesShort, "203.0.113.77", "203.0.113.0/24"},
		{AddressesShort, "::ffff:203.0.113.77", "203.0.113.0/24"},
		{AddressesShort, "2001:db8:1:2:3::4", "2001:db8:1::/48"},
		{AddressesShort, "not an address", ""},
		{AddressesNone, "203.0.113.77", ""},
		{"unknown", "203.0.113.77", ""},
	} {
		if got := storedAddress(c.in, c.mode); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.mode, c.in, got, c.want)
		}
	}
}

func TestSecretsInAddressesOfPagesAreNotStored(t *testing.T) {
	got := clean(Entry{Referer: "https://me:secret@example.com/reset?token=secret#secret", UserAgent: strings.Repeat("x", 9000), Path: strings.Repeat("/a", 9000)}, AddressesFull)
	if got.Referer != "https://example.com/reset" || len(got.UserAgent) != maxHeader || len(got.Path) != maxPath {
		t.Fatalf("%q, %d, %d", got.Referer, len(got.UserAgent), len(got.Path))
	}
	got = clean(Entry{Path: "/_portlyn/magic/secret", Referer: "https://app.example.com/_portlyn/magic/secret"}, AddressesFull)
	if strings.Contains(got.Path+got.Referer, "secret") {
		t.Fatalf("%q, %q", got.Path, got.Referer)
	}
	for _, path := range []string{"/_portlyn//magic/secret", `/_portlyn\magic\secret`, "//_portlyn/magic//secret", "/_portlyn/magic/secret/.."} {
		if got := WithoutToken(path); strings.Contains(got, "secret") {
			t.Errorf("%q becomes %q", path, got)
		}
	}
	if got := WithoutToken("/my_portlyn/magic/trick"); got != "/my_portlyn/magic/trick" {
		t.Errorf("%q", got)
	}
}

func TestSettingsApplyWithoutARestart(t *testing.T) {
	dir := t.TempDir()
	var settings atomic.Pointer[Settings]
	settings.Store(&Settings{Off: true})
	seen := 0
	rec, err := New(Options{Dir: dir, Settings: func(context.Context) (Settings, error) { return *settings.Load(), nil }, Observe: func(entry Entry) {
		if entry.RemoteAddr == "203.0.113.77" {
			seen++
		}
	}})
	if err != nil {
		t.Fatal(err)
	}
	entry := Entry{Time: time.Now(), RemoteAddr: "203.0.113.77", PeerAddr: "203.0.113.77", Path: "/"}
	rec.Record(entry)
	settings.Store(&Settings{Addresses: AddressesShort})
	if err := rec.Reload(context.Background()); err != nil {
		t.Fatal(err)
	}
	rec.Record(entry)
	rec.Close()
	content, err := os.ReadFile(filepath.Join(dir, dayOf(entry.Time)+".log"))
	if err != nil || strings.Count(string(content), "\n") != 1 || strings.Contains(string(content), "203.0.113.77") {
		t.Fatalf("%s %v", content, err)
	}
	if seen != 2 {
		t.Fatalf("%d requests were counted with their address, want 2", seen)
	}
}

func TestNothingIsStoredWhileTheSettingsAreUnknown(t *testing.T) {
	rec, err := New(Options{Settings: func(context.Context) (Settings, error) { return Settings{}, errors.New("no database") }})
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	rec.Record(Entry{Time: time.Now()})
	if rec.Enabled() || len(rec.List(Filter{}, 10)) != 0 {
		t.Fatal("a request was stored")
	}
}

func TestAFolderThatCannotBeUsedDoesNotStopTheHub(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rec, err := New(Options{Dir: filepath.Join(path, "requests")})
	if err != nil {
		t.Fatal(err)
	}
	defer rec.Close()
	rec.Record(Entry{Time: time.Now(), Path: "/a"})
	if got := rec.List(Filter{}, 10); len(got) != 1 {
		t.Fatalf("%+v", got)
	}
}
