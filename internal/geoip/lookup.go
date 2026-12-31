// Package geoip finds the country and the network operator of an address and
// keeps the files it needs for that up to date.
package geoip

import (
	"net/netip"
	"strings"
	"sync/atomic"

	"github.com/oschwald/maxminddb-golang/v2"
)

// Kind is one of the two files a hub uses.
type Kind string

const (
	Country Kind = "country"
	ASN     Kind = "asn"
)

var kinds = []Kind{Country, ASN}

// Place is what is known about an address.
type Place struct {
	// Local addresses have no country, they come from the own network.
	Local    bool   `json:"local"`
	Country  string `json:"country,omitempty"`
	ASN      uint32 `json:"asn,omitempty"`
	Operator string `json:"operator,omitempty"`

	// HasCountries and HasOperators tell a missing file from an unknown address.
	HasCountries bool `json:"-"`
	HasOperators bool `json:"-"`
}

// Lookup is safe for concurrent use. Its files are replaced as a whole, so
// requests never wait for an update.
type Lookup struct {
	files atomic.Pointer[files]
}

type files struct {
	country, asn *file
}

func (f *files) get(kind Kind) *file {
	if f == nil {
		return nil
	}
	if kind == ASN {
		return f.asn
	}
	return f.country
}

func NewLookup() *Lookup {
	return &Lookup{}
}

func (l *Lookup) get(kind Kind) *file {
	return l.files.Load().get(kind)
}

// set never closes the file it replaces, a request may still read it. The
// reader gives its memory back once nothing refers to it.
func (l *Lookup) set(kind Kind, next *file) {
	for {
		old := l.files.Load()
		changed := files{country: old.get(Country), asn: old.get(ASN)}
		if kind == ASN {
			changed.asn = next
		} else {
			changed.country = next
		}
		if l.files.CompareAndSwap(old, &changed) {
			return
		}
	}
}

// Available tells whether countries can be looked up.
func (l *Lookup) Available() bool {
	return l != nil && l.get(Country) != nil
}

// HasOperators tells whether network operators can be looked up.
func (l *Lookup) HasOperators() bool {
	return l != nil && l.get(ASN) != nil
}

func (l *Lookup) Find(addr netip.Addr) Place {
	addr = addr.Unmap().WithZone("")
	place := Place{Local: IsLocal(addr)}
	if l == nil {
		return place
	}
	current := l.files.Load()
	country, asn := current.get(Country), current.get(ASN)
	place.HasCountries, place.HasOperators = country != nil, asn != nil
	if place.Local || !addr.IsValid() {
		return place
	}
	if country != nil {
		place.Country = countryOf(country.reader, addr)
	}
	if asn != nil {
		place.ASN, place.Operator = operatorOf(asn.reader, addr)
	}
	return place
}

var carrierNAT = netip.MustParsePrefix("100.64.0.0/10")

// IsLocal is true for addresses that do not exist on the public internet:
// home networks, the tunnel, providers with a shared address and this host.
func IsLocal(addr netip.Addr) bool {
	addr = addr.Unmap()
	return addr.IsPrivate() || addr.IsLoopback() || addr.IsLinkLocalUnicast() || carrierNAT.Contains(addr)
}

func countryOf(reader *maxminddb.Reader, addr netip.Addr) string {
	result := reader.Lookup(addr)
	var code string
	if err := result.DecodePath(&code, "country", "iso_code"); err != nil || code == "" {
		_ = result.DecodePath(&code, "country_code")
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if !IsCountry(code) {
		return ""
	}
	return code
}

func operatorOf(reader *maxminddb.Reader, addr netip.Addr) (uint32, string) {
	return decodeOperator(reader.Lookup(addr))
}

func decodeOperator(result maxminddb.Result) (uint32, string) {
	var record struct {
		Number uint32 `maxminddb:"autonomous_system_number"`
		Name   string `maxminddb:"autonomous_system_organization"`
	}
	if err := result.Decode(&record); err != nil || record.Number == 0 {
		return 0, ""
	}
	return record.Number, strings.TrimSpace(record.Name)
}
