package geoip

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"os"
	"strings"
	"time"

	"github.com/oschwald/maxminddb-golang/v2"
)

// Where a file comes from.
const (
	SourcePrimary  = "ip-location-db"
	SourceFallback = "db-ip"
	SourceUpload   = "upload"
	SourceOwnFile  = "file"
)

// Both sources have more than a million nodes. Anything much smaller is cut
// off or holds only a few countries.
const minNodes = 200_000

const maxFileBytes = 64 << 20

var errTooLarge = errors.New("the file is larger than 64 MB")

type file struct {
	reader  *maxminddb.Reader
	sha256  string
	source  string
	builtAt time.Time
	names   operatorIndex
}

func newFile(reader *maxminddb.Reader, sum, source string) *file {
	if source == "" {
		source = sourceOf(reader.Metadata.DatabaseType)
	}
	return &file{reader: reader, sha256: sum, source: source, builtAt: reader.Metadata.BuildTime().UTC()}
}

func (f *file) automatic() bool {
	return f != nil && (f.source == SourcePrimary || f.source == SourceFallback)
}

func sourceOf(databaseType string) string {
	switch {
	case strings.HasPrefix(databaseType, "DBIP-"):
		return SourceFallback
	case databaseType == "Country (compat=GeoLite2-Country)", databaseType == "ASN (compat=GeoLite2-ASN)":
		return SourcePrimary
	default:
		return SourceUpload
	}
}

// openFile maps the file into memory. Only for files that nobody changes in
// place, see Lookup.set and install.
func openFile(path string) (*file, error) {
	handle, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, handle); err != nil {
		return nil, err
	}
	reader, err := maxminddb.Open(path)
	if err != nil {
		return nil, err
	}
	if err := reader.Verify(); err != nil {
		return nil, err
	}
	return newFile(reader, hex.EncodeToString(hash.Sum(nil)), ""), nil
}

type known struct {
	addr    string
	country string
	asn     uint32
}

// Addresses that both sources agree on and that hardly ever move.
var knownAddresses = []known{
	{"8.8.8.8", "US", 15169},
	{"193.0.6.139", "NL", 3333},
	{"133.11.0.1", "JP", 2501},
	{"2001:67c:2e8:22::c100:68b", "NL", 3333},
}

// kindOf reads the known addresses. One of them may have moved.
func kindOf(reader *maxminddb.Reader) (Kind, bool) {
	countries, operators := 0, 0
	for _, item := range knownAddresses {
		addr := netip.MustParseAddr(item.addr)
		if countryOf(reader, addr) == item.country {
			countries++
		}
		if number, _ := operatorOf(reader, addr); number == item.asn {
			operators++
		}
	}
	switch wanted := len(knownAddresses) - 1; {
	case countries >= wanted:
		return Country, true
	case operators >= wanted:
		return ASN, true
	default:
		return "", false
	}
}

// inspect refuses files that would answer wrongly, however well formed.
func inspect(reader *maxminddb.Reader, nodes uint, now time.Time) (Kind, error) {
	if err := reader.Verify(); err != nil {
		return "", fmt.Errorf("damaged file: %w", err)
	}
	if reader.Metadata.IPVersion != 6 {
		return "", errors.New("the file has no IPv6 addresses")
	}
	if reader.Metadata.NodeCount < nodes {
		return "", errors.New("the file is not complete")
	}
	if reader.Metadata.BuildTime().After(now.Add(48 * time.Hour)) {
		return "", errors.New("the file is dated in the future")
	}
	kind, ok := kindOf(reader)
	if !ok {
		return "", errors.New("the file has neither countries nor network operators")
	}
	home := netip.MustParseAddr("192.168.1.1")
	if number, _ := operatorOf(reader, home); number != 0 || countryOf(reader, home) != "" {
		return "", errors.New("the file places private addresses in a country")
	}
	return kind, nil
}
