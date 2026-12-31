package domain

import (
	"net/netip"
	"strings"
)

// Names below these endings never exist on the public internet, so no public
// authority issues certificates for them.
var privateSuffixes = []string{
	"localhost", "local", "lan", "internal", "intranet", "private", "corp", "home",
	"home.arpa", "fritz.box", "speedport.ip", "localdomain", "test", "example", "invalid", "onion", "arpa",
}

// PublicHost tells whether a host name can get a certificate from a public authority.
func PublicHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	host = strings.TrimPrefix(host, "*.")
	if !strings.Contains(host, ".") {
		return false
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return false
	}
	for _, suffix := range privateSuffixes {
		if host == suffix || strings.HasSuffix(host, "."+suffix) {
			return false
		}
	}
	return true
}

// DomainOf returns the domain with the longest name that a host belongs to.
func DomainOf(host string, domains []Domain) *Domain {
	host = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(host)), "*.")
	var best *Domain
	for i := range domains {
		name := strings.ToLower(domains[i].Name)
		if name == "" || (host != name && !strings.HasSuffix(host, "."+name)) {
			continue
		}
		if best == nil || len(name) > len(best.Name) {
			best = &domains[i]
		}
	}
	return best
}

// RedirectedHost is the name that visitors are sent away from, to the name with
// or without www.
func (d Domain) RedirectedHost() string {
	name := strings.ToLower(strings.TrimSpace(d.Name))
	switch {
	case name == "":
		return ""
	case d.WWWRedirect == WWWToBare:
		return "www." + name
	case d.WWWRedirect == WWWToWWW:
		return name
	}
	return ""
}
