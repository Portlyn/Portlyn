package setup

import (
	"fmt"
	"slices"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// Import is a setup from another program and what did not fit into it.
type Import struct {
	File    *File
	LeftOut []string
}

func newImport() *Import {
	return &Import{File: &File{Entries: map[string][]Entry{}}}
}

func (i *Import) leaveOut(name, format string, args ...any) {
	i.LeftOut = append(i.LeftOut, name+": "+fmt.Sprintf(format, args...))
}

func (i *Import) add(section string, entry Entry) {
	i.File.Entries[section] = append(i.File.Entries[section], entry)
}

// ensure adds an entry that only has a name, once.
func (i *Import) ensure(section, name string) {
	if !slices.ContainsFunc(i.File.Entries[section], func(entry Entry) bool { return entry["name"] == name }) {
		i.add(section, Entry{"name": name})
	}
}

// address splits a host into the domain, which gets added, and the rest.
func (i *Import) address(entry Entry, host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	plain := strings.TrimPrefix(host, "*.")
	domain, err := publicsuffix.EffectiveTLDPlusOne(plain)
	if err != nil {
		// Names of the own network such as nas.lan or fritz.box.
		labels := strings.Split(plain, ".")
		if len(labels) < 2 {
			return false
		}
		domain = strings.Join(labels[len(labels)-2:], ".")
	}
	i.ensure(Domains, domain)
	entry["domain"] = domain
	if subdomain := strings.TrimSuffix(strings.TrimSuffix(host, domain), "."); subdomain != "" {
		entry["subdomain"] = subdomain
	}
	return true
}

func target(scheme, host string, port any) string {
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	return fmt.Sprintf("%s://%s:%v", scheme, host, port)
}

func policy(mode string) map[string]any {
	return map[string]any{"access_mode": mode}
}

func anyList(values []string) []any {
	out := make([]any, 0, len(values))
	for _, value := range values {
		out = append(out, value)
	}
	return out
}
