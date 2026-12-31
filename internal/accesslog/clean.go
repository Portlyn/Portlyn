package accesslog

import (
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

const (
	maxPath   = 2048
	maxHeader = 512
	maxShort  = 255
)

// clean prepares a request for storing. Visitors choose most of these values,
// so their length is limited, and addresses of pages lose the part after the
// question mark, which often holds secrets.
func clean(entry Entry, addresses string) Entry {
	entry.Method = cut(entry.Method, 32)
	entry.Host = cut(entry.Host, maxShort)
	entry.Path = cut(WithoutToken(entry.Path), maxPath)
	entry.UserAgent = cut(entry.UserAgent, maxHeader)
	entry.Referer = cut(WithoutToken(withoutQuery(entry.Referer)), maxHeader)
	entry.Device = cut(entry.Device, maxShort)
	entry.RequestID = cut(entry.RequestID, maxShort)
	entry.RemoteAddr = storedAddress(entry.RemoteAddr, addresses)
	entry.PeerAddr = storedAddress(entry.PeerAddr, addresses)
	return entry
}

func cut(value string, limit int) string {
	if len(value) > limit {
		value = value[:limit]
	}
	return strings.ToValidUTF8(value, "")
}

// The proxy opens a shared link with doubled slashes and backslashes as well.
var sharedLinkPath = regexp.MustCompile(`[/\\]_portlyn[/\\]+magic[/\\]`)

// WithoutToken cuts off what opens a shared link.
func WithoutToken(path string) string {
	if found := sharedLinkPath.FindStringIndex(path); found != nil {
		return path[:found[1]]
	}
	return path
}

func withoutQuery(raw string) string {
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return ""
	}
	return parsed.Scheme + "://" + parsed.Host + parsed.EscapedPath()
}

// storedAddress shortens to the network, which is written as one so that
// nobody takes it for the address of a visitor.
func storedAddress(raw, mode string) string {
	switch mode {
	case AddressesFull, "":
		return raw
	case AddressesShort:
		addr, err := netip.ParseAddr(raw)
		if err != nil {
			return ""
		}
		addr = addr.Unmap().WithZone("")
		bits := 48
		if addr.Is4() {
			bits = 24
		}
		network, err := addr.Prefix(bits)
		if err != nil {
			return ""
		}
		return network.String()
	default:
		return ""
	}
}
