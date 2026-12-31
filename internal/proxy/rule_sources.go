package proxy

import (
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/geoip"
	"portlyn/internal/limits"
)

const (
	countrySource  = "country:"
	operatorSource = "as:"
)

// ruleSource is one place a rule names: a network, a named network, a country
// or a network operator.
type ruleSource struct {
	prefix  netip.Prefix
	network uint
	country string
	asn     uint32
}

// answer has a third value for places that cannot be looked up, because the
// country database is missing.
type answer int

const (
	no answer = iota
	unsure
	yes
)

func answerOf(value bool) answer {
	if value {
		return yes
	}
	return no
}

func (a answer) not() answer { return yes - a }

func parseRuleSource(value string) (ruleSource, error) {
	lower := strings.ToLower(value)
	if code, ok := strings.CutPrefix(lower, countrySource); ok {
		code = strings.ToUpper(strings.TrimSpace(code))
		if !geoip.IsCountry(code) {
			return ruleSource{}, fmt.Errorf("%q is not a country code", code)
		}
		return ruleSource{country: code}, nil
	}
	if number, ok := strings.CutPrefix(lower, operatorSource); ok {
		asn, ok := geoip.ParseASN(number)
		if !ok || asn == 0 {
			return ruleSource{}, fmt.Errorf("%q is not the number of a network operator", number)
		}
		return ruleSource{asn: asn}, nil
	}
	if id, ok := limits.ParseNetworkRef(value); ok {
		return ruleSource{network: id}, nil
	}
	if prefix, ok := limits.ParsePrefix(value); ok {
		return ruleSource{prefix: prefix}, nil
	}
	return ruleSource{}, fmt.Errorf("invalid source %q", value)
}

func (s ruleSource) String() string {
	switch {
	case s.country != "":
		return countrySource + s.country
	case s.asn != 0:
		return operatorSource + strconv.FormatUint(uint64(s.asn), 10)
	case s.network != 0:
		return limits.NetworkRef(s.network)
	default:
		return s.prefix.String()
	}
}

func parseRuleSources(values []string) (include, exclude []ruleSource, err error) {
	for _, raw := range values {
		value := strings.TrimSpace(raw)
		if value == "" {
			continue
		}
		body, negated := strings.CutPrefix(value, "!")
		source, err := parseRuleSource(strings.TrimSpace(body))
		if err != nil {
			return nil, nil, err
		}
		if negated {
			exclude = append(exclude, source)
		} else {
			include = append(include, source)
		}
	}
	return include, exclude, nil
}

// RulePlaces lists the countries and operators that rules ask for.
func RulePlaces(rules []domain.AccessRule) (countries []string, asns []uint) {
	for _, rule := range rules {
		include, exclude, _ := parseRuleSources(rule.Sources)
		for _, source := range append(include, exclude...) {
			if source.country != "" {
				countries = append(countries, source.country)
			}
			if source.asn != 0 {
				asns = append(asns, uint(source.asn))
			}
		}
	}
	return countries, asns
}

// comesFrom answers whether the visitor is in one of the places of the rule and
// in none of those it leaves out.
func (r compiledAccessRule) comesFrom(checker limits.Checker, addr netip.Addr) answer {
	included, excluded := answerOf(len(r.Include) == 0), no
	for _, source := range r.Include {
		included = max(included, source.holds(checker, addr, no, no))
	}
	// A rule that lets people in must not cover somebody from an unknown place.
	// Limits never refuse local addresses, so the other rules do not either.
	unknown, local := yes, no
	if r.Action != domain.AccessRuleAllow {
		unknown, local = no, yes
	}
	for _, source := range r.Exclude {
		excluded = max(excluded, source.holds(checker, addr, unknown, local))
	}
	return min(included, excluded.not())
}

func (s ruleSource) holds(checker limits.Checker, addr netip.Addr, unknown, local answer) answer {
	switch {
	case s.network != 0:
		return answerOf(checker.InNamed([]uint{s.network}, addr))
	case s.prefix.IsValid():
		return answerOf(limits.Contains([]netip.Prefix{s.prefix}, addr))
	case geoip.IsLocal(addr):
		return local
	}
	var place geoip.Place
	if checker.Places != nil {
		place = checker.Places.Find(addr.Unmap().WithZone(""))
	}
	found, value, wanted := place.HasCountries, place.Country, s.country
	if s.asn != 0 {
		found, value, wanted = place.HasOperators, "", strconv.FormatUint(uint64(s.asn), 10)
		if place.ASN != 0 {
			value = strconv.FormatUint(uint64(place.ASN), 10)
		}
	}
	switch {
	case !found:
		return unsure
	case value == "":
		return unknown
	default:
		return answerOf(value == wanted)
	}
}
