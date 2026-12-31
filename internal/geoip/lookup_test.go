package geoip

import (
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/maxmind/mmdbwriter/mmdbtype"
)

func TestFindPlace(t *testing.T) {
	now := time.Now()
	lookup := NewLookup()
	if place := lookup.Find(addr("8.8.8.8")); place.HasCountries || place.HasOperators || place.Country != "" {
		t.Fatalf("no file, but %+v", place)
	}
	lookup.set(Country, opened(t, build(t, primaryCountries, now, countries(table{
		"203.0.113.0/24":  country("fr"),
		"198.51.100.0/24": country("ZZ"),
		"192.0.2.0/24":    {"country_code": mmdbtype.String("DE")},
		"10.0.0.0/8":      country("AU"),
	}))))
	lookup.set(ASN, opened(t, build(t, primaryOperators, now, operators(table{"203.0.113.0/24": operator(64500, "Example Net")}))))

	for address, want := range map[string]Place{
		"203.0.113.9":        {Country: "FR", ASN: 64500, Operator: "Example Net"},
		"::ffff:203.0.113.9": {Country: "FR", ASN: 64500, Operator: "Example Net"},
		"2001:67c:2e8::1":    {Country: "NL", ASN: 3333, Operator: "RIPE NCC"},
		"192.0.2.7":          {Country: "DE"},
		"198.51.100.7":       {},
		"9.9.9.9":            {},
		"10.1.2.3":           {Local: true},
		"100.64.3.4":         {Local: true},
		"127.0.0.1":          {Local: true},
		"fd00::1":            {Local: true},
		"fe80::1%eth0":       {Local: true},
		"::ffff:192.168.1.5": {Local: true},
	} {
		want.HasCountries, want.HasOperators = true, true
		if got := lookup.Find(addr(address)); got != want {
			t.Errorf("%s: got %+v, want %+v", address, got, want)
		}
	}
}

func TestFilesAreReplacedWhileRequestsRead(t *testing.T) {
	first := build(t, primaryCountries, time.Now(), countries(nil))
	second := build(t, primaryCountries, time.Now(), countries(table{"203.0.113.0/24": country("FR")}))
	lookup := NewLookup()
	lookup.set(Country, opened(t, first))
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for range 4 {
		readers.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					if place := lookup.Find(addr("8.8.8.8")); place.Country != "US" {
						t.Errorf("got %+v", place)
						return
					}
				}
			}
		})
	}
	for range 200 {
		lookup.set(Country, opened(t, second))
		lookup.set(ASN, nil)
		lookup.set(Country, opened(t, first))
	}
	close(stop)
	readers.Wait()
}

func TestSearchOperators(t *testing.T) {
	lookup := NewLookup()
	if got := lookup.SearchOperators("google", 5); len(got) != 0 {
		t.Fatalf("no file, but %+v", got)
	}
	lookup.set(ASN, opened(t, build(t, primaryOperators, time.Now(), operators(table{
		"203.0.113.0/24":  operator(3320, "Deutsche Telekom AG"),
		"198.51.100.0/24": operator(3320, "Deutsche Telekom AG"),
		"192.0.2.0/24":    operator(64500, "Telekom Srbija"),
		"9.9.9.0/24":      operator(64501, "Vodatelekom"),
		"9.10.0.0/20":     operator(64502, "Telekomunikasyon"),
		"9.8.0.0/20":      operator(64502, "Telekomunikasyon"),
		"9.7.0.0/20":      operator(64502, "Telekomunikasyon"),
	}))))
	numbers := func(items []Operator) []uint32 {
		out := []uint32{}
		for _, item := range items {
			out = append(out, item.ASN)
		}
		return out
	}
	for query, want := range map[string][]uint32{
		"telekom":  {3320, 64500, 64502, 64501},
		"AS3320":   {3320},
		" 15169 ":  {15169},
		"nothing":  {},
		"":         {},
		"DEUTSCHE": {3320},
	} {
		got := numbers(lookup.SearchOperators(query, 9))
		if len(got) != len(want) {
			t.Errorf("%q: got %v, want %v", query, got, want)
			continue
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("%q: got %v, want %v", query, got, want)
				break
			}
		}
	}
	if got := lookup.SearchOperators("telekom", 2); len(got) != 2 {
		t.Errorf("limit ignored: %+v", got)
	}
	named := lookup.NameOperators([]uint32{3320, 1})
	if len(named) != 2 || named[0].Name != "Deutsche Telekom AG" || named[1] != (Operator{ASN: 1}) {
		t.Errorf("got %+v", named)
	}
}

func TestNormalizeCountryList(t *testing.T) {
	if got := strings.Join(NormalizeCountryList([]string{" de ", "DE", "fr", ""}), " "); got != "DE FR" {
		t.Fatalf("got %q", got)
	}
}

func TestCountryListMatchesDashboard(t *testing.T) {
	source, err := os.ReadFile("../../frontend/lib/countries.ts")
	if err != nil {
		t.Fatal(err)
	}
	match := regexp.MustCompile(`"((?:[A-Z]{2} ?)+)"`).FindSubmatch(source)
	if match == nil || string(match[1]) != countryCodes {
		t.Fatal("frontend/lib/countries.ts and countries.go list different countries")
	}
}
