package http

import (
	"context"
	"errors"
	stdhttp "net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"

	"portlyn/internal/acme"
	"portlyn/internal/dnscheck"
	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
)

// wildcardLabel stands in for every name that has no record of its own.
const wildcardLabel = "portlyn-check."

type dnsRecord struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Value string `json:"value"`
}

type nameStatus struct {
	dnscheck.Status
	// Needed is true for names that the services of the domain use.
	Needed bool `json:"needed"`
}

type domainDNS struct {
	DomainID uint           `json:"domain_id"`
	Domain   string         `json:"domain"`
	State    dnscheck.State `json:"state"`
	// Addresses are those of the name that decides the state.
	Addresses  []netip.Addr `json:"addresses"`
	Names      []nameStatus `json:"names"`
	Records    []dnsRecord  `json:"records"`
	ProviderID *uint        `json:"dns_provider_id"`
	// CreatesRecords is true when the hub can write the records by itself.
	CreatesRecords bool     `json:"creates_records"`
	SuggestedType  string   `json:"suggested_provider_type"`
	NameServers    []string `json:"name_servers"`
}

func (s *Server) names() acme.Names {
	if s.acme == nil {
		return nil
	}
	return s.acme.Names()
}

func (s *Server) handleListDomainDNS(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), providerTimeout)
	defer cancel()
	domains, err := s.domains.List(ctx)
	if err != nil {
		s.internalError(w, err)
		return
	}
	services, err := s.services.List(ctx)
	if err != nil {
		s.internalError(w, err)
		return
	}
	domains = slices.DeleteFunc(domains, func(item domain.Domain) bool { return !domain.PublicHost(item.Name) })
	out := make([]domainDNS, len(domains))
	if s.names() == nil {
		out = out[:0]
	} else {
		fresh := parseBoolQuery(r, "fresh")
		var group sync.WaitGroup
		slots := make(chan struct{}, 8)
		for i, item := range domains {
			group.Go(func() {
				slots <- struct{}{}
				defer func() { <-slots }()
				if fresh {
					names, _ := wantedNames(item, services)
					s.names().Forget(lookupNames(names)...)
				}
				out[i] = s.domainDNS(ctx, item, services)
			})
		}
		group.Wait()
	}
	writeJSON(w, stdhttp.StatusOK, out)
}

func (s *Server) domainDNS(ctx context.Context, item domain.Domain, services []domain.Service) domainDNS {
	names, needed := wantedNames(item, services)
	out := domainDNS{DomainID: item.ID, Domain: item.Name, State: dnscheck.StateHere, Addresses: []netip.Addr{}, Records: []dnsRecord{}, NameServers: []string{}}
	for i, status := range s.names().CheckAll(ctx, lookupNames(names)) {
		status.Name = names[i]
		out.Names = append(out.Names, nameStatus{Status: status, Needed: needed[names[i]]})
	}
	out.State, out.Addresses = summary(out.Names)
	out.Names = worthShowing(out.Names)

	public, fixed := s.names().Public(ctx)
	for _, item := range out.Names {
		for _, address := range dnscheck.ForRecords(public, fixed) {
			out.Records = append(out.Records, dnsRecord{Type: recordType(address), Name: item.Name, Value: address.String()})
		}
	}
	if _, servers, err := s.names().Zone(ctx, item.Name); err == nil {
		out.NameServers = servers
		if kind, ok := dnsprovider.ByNameServers(servers); ok {
			out.SuggestedType = kind.Type
		}
	}
	if provider, err := s.acme.ProviderFor(ctx, item); err == nil && provider != nil {
		out.ProviderID = &provider.ID
		kind, _ := dnsprovider.TypeOf(provider.Type)
		out.CreatesRecords = kind.CreatesRecords
	}
	return out
}

func lookupNames(names []string) []string {
	out := make([]string, len(names))
	for i, name := range names {
		out[i] = strings.Replace(name, "*.", wildcardLabel, 1)
	}
	return out
}

// wantedNames returns the domain, its wildcard and every service that neither of
// the two covers. Needed are the names that somebody opens.
func wantedNames(item domain.Domain, services []domain.Service) ([]string, map[string]bool) {
	names := []string{item.Name, "*." + item.Name}
	needed := map[string]bool{}
	hosts := []string{}
	if host := item.RedirectedHost(); host != "" {
		hosts = append(hosts, host)
	}
	for _, service := range services {
		if service.DomainID == item.ID {
			hosts = append(hosts, domain.ServiceHost(service))
		}
	}
	for _, host := range hosts {
		needed[host] = true
		if !slices.Contains(names, host) {
			names = append(names, host)
		}
	}
	return names, needed
}

// worthShowing leaves out services that lead where the wildcard leads anyway.
func worthShowing(names []nameStatus) []nameStatus {
	wildcard := names[1].State
	return append(slices.Clone(names[:2]), slices.DeleteFunc(slices.Clone(names[2:]), func(item nameStatus) bool {
		return item.State == dnscheck.StateHere || item.State == wildcard
	})...)
}

// summary is the state of the names that matter: the worst one of the services,
// or without any the better one of the domain and its wildcard.
func summary(names []nameStatus) (dnscheck.State, []netip.Addr) {
	rank := map[dnscheck.State]int{
		dnscheck.StateHere: 0, dnscheck.StateCloudflare: 1, dnscheck.StateUnknown: 2,
		dnscheck.StatePrivate: 3, dnscheck.StateElsewhere: 4, dnscheck.StateMissing: 5,
	}
	used := slices.ContainsFunc(names, func(item nameStatus) bool { return item.Needed })
	best := nameStatus{Status: dnscheck.Status{State: dnscheck.StateUnknown, Addresses: []netip.Addr{}}}
	for i, item := range names {
		switch {
		case used && !item.Needed:
			continue
		case i == 0 || (used && !best.Needed),
			used && rank[item.State] > rank[best.State],
			!used && rank[item.State] < rank[best.State]:
			best = item
		}
	}
	return best.State, best.Addresses
}

func recordType(address netip.Addr) string {
	if address.Is4() {
		return "A"
	}
	return "AAAA"
}

// handleLookupName tells an admin about a name before it is added.
func (s *Server) handleLookupName(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	name := normalizeHostname(r.URL.Query().Get("name"))
	if !isValidCertificateDNSName(name) || domain.IsWildcardHost(name) {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "A name such as example.com")
		return
	}
	if !domain.PublicHost(name) || s.names() == nil {
		writeJSON(w, stdhttp.StatusOK, map[string]any{"name": name, "public": false})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), providerTimeout)
	defer cancel()
	if parseBoolQuery(r, "fresh") {
		s.names().Forget(name, wildcardLabel+name)
	}
	out := s.domainDNS(ctx, domain.Domain{Name: name}, nil)
	public, _ := s.names().Public(ctx)
	writeJSON(w, stdhttp.StatusOK, map[string]any{
		"name":                    name,
		"public":                  true,
		"state":                   out.Names[0].State,
		"addresses":               out.Names[0].Addresses,
		"records":                 out.Records,
		"dns_provider_id":         out.ProviderID,
		"creates_records":         out.CreatesRecords,
		"suggested_provider_type": out.SuggestedType,
		"name_servers":            out.NameServers,
		"public_addresses":        nonNil(public),
	})
}

// handleCreateDomainRecords points names to this hub through the DNS provider.
func (s *Server) handleCreateDomainRecords(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	item, ok := s.loadDomain(w, r)
	if !ok {
		return
	}
	var req createRecordsRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	names := make([]string, 0, len(req.Names))
	for _, name := range req.Names {
		name = normalizeHostname(name)
		if !isValidCertificateDNSName(name) || domain.DomainOf(name, []domain.Domain{*item}) == nil {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", name+" does not belong to "+item.Name)
			return
		}
		names = append(names, name)
	}
	if s.acme == nil {
		writeError(w, stdhttp.StatusConflict, "dns_provider_missing", "No DNS provider manages "+item.Name)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), providerTimeout)
	defer cancel()
	public, fixed := s.names().Public(ctx)
	addresses := dnscheck.ForRecords(public, fixed)
	if len(addresses) == 0 {
		writeError(w, stdhttp.StatusConflict, "public_address_unknown", "Enter the public address of this server first")
		return
	}
	provider, err := s.acme.ProviderFor(ctx, *item)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if provider == nil {
		writeError(w, stdhttp.StatusConflict, "dns_provider_missing", "No DNS provider manages "+item.Name)
		return
	}
	if kind, _ := dnsprovider.TypeOf(provider.Type); !kind.CreatesRecords {
		writeError(w, stdhttp.StatusConflict, "dns_provider_read_only", "The records at "+kind.Label+" have to be changed there")
		return
	}
	client, err := s.dnsClientFor(provider)
	if err != nil {
		writeError(w, stdhttp.StatusConflict, "dns_provider_failed", capitalized(err.Error()))
		return
	}
	zone := dnsprovider.ZoneFor(item.Name, provider.Zones)
	if zone == "" {
		if zone, _, err = s.names().Zone(ctx, item.Name); err != nil {
			zone = item.Name
		}
	}
	if err := client.PointTo(ctx, zone, names, addresses, req.Replace); err != nil {
		var conflict *dnsprovider.ConflictError
		if errors.As(err, &conflict) {
			writeError(w, stdhttp.StatusConflict, "record_exists", conflict.Error())
			return
		}
		writeError(w, stdhttp.StatusBadGateway, "dns_provider_failed", err.Error())
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "create_records", "domain", &item.ID, map[string]any{
		"domain": item.Name, "names": names, "addresses": addresses, "replaced": req.Replace,
	})
	s.names().Forget(lookupNames(names)...)
	s.retryNames(r.Context())
	w.WriteHeader(stdhttp.StatusNoContent)
}

// retryNames looks again at certificates that failed because of a record.
func (s *Server) retryNames(ctx context.Context) {
	if s.acme == nil {
		return
	}
	s.acme.RetryFailed(ctx, func(item domain.Certificate) bool {
		switch item.FailureCode {
		case domain.CertificateFailureNoRecord, domain.CertificateFailurePointsElsewhere,
			domain.CertificateFailureAddressUnknown, domain.CertificateFailurePrivateAddress, domain.CertificateFailureNotReachable:
			return true
		}
		return false
	})
}

func nonNil(items []netip.Addr) []netip.Addr {
	if items == nil {
		return []netip.Addr{}
	}
	return items
}
