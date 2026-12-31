package limits

import (
	"net/netip"
	"slices"
	"strconv"
	"strings"
)

// NetworkPrefix starts an entry that stands for a named network, as in network:3.
const NetworkPrefix = "network:"

// Networks knows which addresses belong to a named network at this moment.
type Networks interface {
	Contains(id uint, addr netip.Addr) bool
}

// InNamed is false for networks that do not exist or have no address right now.
func (c Checker) InNamed(ids []uint, addr netip.Addr) bool {
	if c.Networks == nil {
		return false
	}
	addr = plain(addr)
	return slices.ContainsFunc(ids, func(id uint) bool { return c.Networks.Contains(id, addr) })
}

func ParseNetworkRef(value string) (uint, bool) {
	number, found := strings.CutPrefix(strings.TrimSpace(value), NetworkPrefix)
	if !found {
		return 0, false
	}
	id, err := strconv.ParseUint(number, 10, 32)
	return uint(id), err == nil && id > 0
}

func NetworkRef(id uint) string {
	return NetworkPrefix + strconv.FormatUint(uint64(id), 10)
}

// ParseLists reads the lists of allowed and blocked addresses.
func ParseLists(allow, block []string) Rules {
	var rules Rules
	rules.Allow, rules.AllowNamed = parseList(allow)
	rules.Block, rules.BlockNamed = parseList(block)
	return rules
}

// parseList turns an entry that cannot be read into network 0, which contains
// nobody. Leaving it out could empty the list, and an empty one allows everybody.
func parseList(values []string) (prefixes []netip.Prefix, named []uint) {
	for _, value := range values {
		if strings.TrimSpace(value) == "" {
			continue
		}
		if prefix, ok := ParsePrefix(value); ok {
			prefixes = append(prefixes, prefix)
			continue
		}
		id, _ := ParseNetworkRef(value)
		named = append(named, id)
	}
	return prefixes, named
}

// ValidEntry tells whether an address list can hold the value.
func ValidEntry(value string) bool {
	_, isAddress := ParsePrefix(value)
	_, isNamed := ParseNetworkRef(value)
	return isAddress || isNamed
}
