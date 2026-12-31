package firststart

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
)

var errAddress = errors.New("enter an address such as portlyn.example.com")

var hostPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// dashboardAddress completes what somebody typed. The address in use may stay
// without HTTPS, any other one gets it.
func dashboardAddress(typed string, r *http.Request) (string, error) {
	typed = strings.ToLower(strings.TrimSpace(typed))
	scheme, rest, found := strings.Cut(typed, "://")
	if !found {
		scheme, rest = "", typed
	} else if scheme != "http" && scheme != "https" {
		return "", errAddress
	}
	parsed, err := url.Parse("https://" + strings.TrimSuffix(rest, "/"))
	if err != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", errAddress
	}
	host := parsed.Hostname()
	if !validHost(host) || len(host) > 253 {
		return "", errAddress
	}
	same := host == requestHost(r)
	switch {
	case scheme == "https", scheme == "" && !same:
		return "https://" + parsed.Host, nil
	case !same:
		return "", errors.New("use https for this address")
	case scheme == "http":
		return "http://" + parsed.Host, nil
	case parsed.Port() == "":
		return pageScheme(r) + "://" + strings.ToLower(r.Host), nil
	default:
		return pageScheme(r) + "://" + parsed.Host, nil
	}
}

// pageScheme is what the browser shows, also behind another proxy with HTTPS.
func pageScheme(r *http.Request) string {
	origin, err := url.Parse(r.Header.Get("Origin"))
	if err == nil && origin.Scheme == "https" && strings.EqualFold(origin.Host, r.Host) {
		return "https"
	}
	return "http"
}

func validHost(host string) bool {
	if _, err := netip.ParseAddr(host); err == nil {
		return true
	}
	return hostPattern.MatchString(host)
}

// requestHost is the name that the browser reached the hub with.
func requestHost(r *http.Request) string {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	return strings.ToLower(strings.Trim(host, "[]"))
}

// temporaryHost is the host to keep open next to the address, if they differ.
func temporaryHost(address string, r *http.Request) string {
	host := requestHost(r)
	if parsed, err := url.Parse(address); (err == nil && parsed.Hostname() == host) || !validHost(host) {
		return ""
	}
	return host
}
