// Package geoiptest builds small databases for tests.
package geoiptest

import (
	"bytes"
	"maps"
	"net"
	"testing"
	"time"

	"github.com/maxmind/mmdbwriter"
	"github.com/maxmind/mmdbwriter/mmdbtype"
)

const (
	PrimaryCountries  = "Country (compat=GeoLite2-Country)"
	PrimaryOperators  = "ASN (compat=GeoLite2-ASN)"
	FallbackCountries = "DBIP-Country-Lite"
)

// Table maps networks to what the database knows about them.
type Table map[string]mmdbtype.Map

func Country(code string) mmdbtype.Map {
	return mmdbtype.Map{"country": mmdbtype.Map{"iso_code": mmdbtype.String(code)}}
}

func Operator(number uint32, name string) mmdbtype.Map {
	return mmdbtype.Map{"autonomous_system_number": mmdbtype.Uint32(number), "autonomous_system_organization": mmdbtype.String(name)}
}

// Countries adds the addresses that are looked up before a file is used.
func Countries(more Table) Table {
	out := Table{"8.8.8.0/24": Country("US"), "193.0.0.0/21": Country("NL"), "133.11.0.0/16": Country("JP"), "2001:67c:2e8::/48": Country("NL")}
	maps.Copy(out, more)
	return out
}

// Operators does the same for network operators.
func Operators(more Table) Table {
	out := Table{
		"8.8.8.0/24":        Operator(15169, "Google LLC"),
		"193.0.0.0/21":      Operator(3333, "RIPE NCC"),
		"133.11.0.0/16":     Operator(2501, "The University of Tokyo"),
		"2001:67c:2e8::/48": Operator(3333, "RIPE NCC"),
	}
	maps.Copy(out, more)
	return out
}

func Build(t testing.TB, databaseType string, built time.Time, records Table) []byte {
	t.Helper()
	tree, err := mmdbwriter.New(mmdbwriter.Options{
		DatabaseType:            databaseType,
		Description:             map[string]string{"en": "test"},
		BuildEpoch:              built.Unix(),
		RecordSize:              24,
		IncludeReservedNetworks: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for network, record := range records {
		_, parsed, err := net.ParseCIDR(network)
		if err != nil {
			t.Fatal(err)
		}
		if err := tree.Insert(parsed, record); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	if _, err := tree.WriteTo(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}
