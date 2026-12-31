package geoip

import (
	"crypto/sha256"
	"encoding/hex"
	"net/netip"
	"testing"

	"github.com/oschwald/maxminddb-golang/v2"

	"portlyn/internal/geoip/geoiptest"
)

const (
	primaryCountries  = geoiptest.PrimaryCountries
	primaryOperators  = geoiptest.PrimaryOperators
	fallbackCountries = geoiptest.FallbackCountries
)

type table = geoiptest.Table

var (
	build     = geoiptest.Build
	country   = geoiptest.Country
	operator  = geoiptest.Operator
	countries = geoiptest.Countries
	operators = geoiptest.Operators
)

func sumOf(content []byte) string {
	sum := sha256.Sum256(content)
	return hex.EncodeToString(sum[:])
}

func opened(t testing.TB, content []byte) *file {
	t.Helper()
	reader, err := maxminddb.OpenBytes(content)
	if err != nil {
		t.Fatal(err)
	}
	return newFile(reader, sumOf(content), "")
}

func addr(value string) netip.Addr { return netip.MustParseAddr(value) }
