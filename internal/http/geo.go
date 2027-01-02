package http

import (
	"fmt"
	stdhttp "net/http"
	"net/netip"
	"slices"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/limits"
	"portlyn/internal/proxy"
)

type placeResponse struct {
	IP string `json:"ip"`
	// Network is what to allow when somebody means "from here". It is empty on
	// the hub itself.
	Network string `json:"network,omitempty"`
	geoip.Place
	// Credit names a source whose licence asks for a link next to its data.
	Credit string `json:"credit,omitempty"`
}

func (s *Server) handleGeoLookup(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	value := strings.TrimSpace(r.URL.Query().Get("ip"))
	if value == "" {
		value = s.clientIPForRequest(r)
	}
	addr, err := netip.ParseAddr(value)
	if err != nil {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "validation_error", "ip is not an IP address")
		return
	}
	writeJSON(w, stdhttp.StatusOK, s.placeResponse(addr))
}

func (s *Server) placeResponse(addr netip.Addr) placeResponse {
	addr = addr.Unmap().WithZone("")
	out := placeResponse{IP: addr.String(), Network: networkAround(addr), Place: s.geoip.Find(addr)}
	if status := s.countryDatabaseStatus(); status.Source == geoip.SourceFallback || status.OperatorSource == geoip.SourceFallback {
		out.Credit = geoip.SourceFallback
	}
	return out
}

// networkAround guesses what one household shares: a single public IPv4
// address, a /64 with IPv6 and the usual /24 inside the home.
func networkAround(addr netip.Addr) string {
	bits := addr.BitLen()
	switch {
	case addr.IsLoopback():
		return ""
	case addr.Is6():
		bits = 64
	case addr.IsPrivate():
		bits = 24
	default:
		return addr.String()
	}
	return netip.PrefixFrom(addr, bits).Masked().String()
}

func (s *Server) handleGeoOperators(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items := s.geoip.SearchOperators(r.URL.Query().Get("q"), 30)
	if raw := r.URL.Query().Get("asn"); raw != "" {
		var numbers []uint32
		for _, value := range strings.Split(raw, ",") {
			number, ok := geoip.ParseASN(value)
			if !ok || len(numbers) >= 500 {
				writeErrorRequest(w, r, stdhttp.StatusBadRequest, "validation_error", "asn must be a list of numbers")
				return
			}
			numbers = append(numbers, number)
		}
		items = s.geoip.NameOperators(numbers)
	}
	writeJSON(w, stdhttp.StatusOK, map[string]any{"items": items})
}

type geoCheckRequest struct {
	IPAllowlist      []string `json:"ip_allowlist" validate:"max=500"`
	IPBlocklist      []string `json:"ip_blocklist" validate:"max=500"`
	AllowedCountries []string `json:"allowed_countries" validate:"max=300"`
	BlockedCountries []string `json:"blocked_countries" validate:"max=300"`
	BlockedASNs      []uint   `json:"blocked_asns" validate:"max=500"`
}

// handleGeoCheck answers whether limits that are not saved yet would refuse
// the person who is about to save them.
func (s *Server) handleGeoCheck(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req geoCheckRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	response := struct {
		placeResponse
		Refused limits.Reason `json:"refused,omitempty"`
	}{}
	if addr, err := netip.ParseAddr(s.clientIPForRequest(r)); err == nil {
		response.placeResponse = s.placeResponse(addr)
		// Behind an SSH tunnel the address says nothing about the person.
		if !addr.Unmap().IsLoopback() {
			rules := limits.ParseLists(req.IPAllowlist, req.IPBlocklist)
			rules.AllowedCountries = geoip.NormalizeCountryList(req.AllowedCountries)
			rules.BlockedCountries = geoip.NormalizeCountryList(req.BlockedCountries)
			rules.BlockedASNs = req.BlockedASNs
			response.Refused = s.limits().CheckRules(rules, addr)
		}
	}
	writeJSON(w, stdhttp.StatusOK, response)
}

func (s *Server) limits() limits.Checker {
	checker := limits.Checker{Places: s.geoip, Networks: s.networks, GeoIPFailOpen: s.cfg.GeoIPFailOpen, CrowdSecFailOpen: s.cfg.CrowdSecFailOpen}
	if s.crowdsec != nil {
		checker.Reputation = s.crowdsec
	}
	return checker
}

// placeRules are the limits that need the country database.
type placeRules struct {
	countries []string
	asns      []uint
}

func placeRulesOf(item domain.Service) placeRules {
	inRules := rulePlaces(item.AccessRules)
	return placeRules{slices.Concat(item.AllowedCountries, item.BlockedCountries, inRules.countries), slices.Concat(item.BlockedASNs, inRules.asns)}
}

func rulePlaces(rules domain.AccessRuleList) placeRules {
	countries, asns := proxy.RulePlaces(rules)
	return placeRules{countries, asns}
}

func portPlaceRules(item domain.PortForward) placeRules {
	return placeRules{slices.Concat(item.AllowedCountries, item.BlockedCountries), item.BlockedASNs}
}

func (p placeRules) any() bool {
	return len(p.countries) > 0 || len(p.asns) > 0
}

// checkPlaceRules refuses unknown codes, and new rules as long as the files
// for them are missing: the service would be closed to everybody. Rules that
// were there before stay as they are, so that the rest can still be edited.
func (s *Server) checkPlaceRules(w stdhttp.ResponseWriter, before, after placeRules) bool {
	var newCountry, newOperator bool
	for _, code := range after.countries {
		if slices.Contains(before.countries, code) {
			continue
		}
		if !geoip.IsCountry(code) {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", fmt.Sprintf("%q is not a country code", code))
			return false
		}
		newCountry = true
	}
	for _, number := range after.asns {
		if slices.Contains(before.asns, number) {
			continue
		}
		if number == 0 || uint64(number) > 1<<32-1 {
			writeError(w, stdhttp.StatusBadRequest, "validation_error", fmt.Sprintf("%d is not the number of a network operator", number))
			return false
		}
		newOperator = true
	}
	if (!newCountry || s.geoip.Available()) && (!newOperator || s.geoip.HasOperators()) {
		return true
	}
	if s.setup.rehearsal && s.countryDatabaseEnabled() {
		return true
	}
	code, message := "country_database_failed", "the country database could not be loaded"
	switch status := s.countryDatabaseStatus(); {
	case !status.Enabled:
		code, message = "country_database_off", "turn on the country database first"
	case status.State == geoip.StateLoading || status.Updating:
		code, message = "country_database_loading", "the country database is still loading, try again in a moment"
	case s.geoip.Available():
		code, message = "network_operators_missing", "there is no file with network operators"
	}
	writeError(w, stdhttp.StatusConflict, code, message)
	return false
}
