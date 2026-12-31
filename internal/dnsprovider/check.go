package dnsprovider

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/libdns/libdns"

	"portlyn/internal/domain"
)

// Result is what a real sign-in at the provider showed.
type Result struct {
	Status string   `json:"status"`
	Error  string   `json:"error"`
	Zones  []string `json:"zones"`
}

const probeRecord = "_portlyn-check"

// Check signs in, lists the domains the key may manage and tries to write one
// record. The known domains are preferred for that, and stand in for the list
// where the provider has none.
func (c *Client) Check(ctx context.Context, known []string) Result {
	zones, err := c.list(ctx, known)
	if err != nil {
		return c.failure(err, "does not accept these credentials")
	}
	if len(zones) == 0 {
		if c.zones == nil {
			if c.signIn != nil {
				return Result{Status: domain.DNSTestOK, Zones: zones}
			}
			return Result{Status: domain.DNSTestUnverified, Error: c.Type.Label + " can only be tested with one of its domains. Add the domain first", Zones: zones}
		}
		message := "The sign-in worked, but no domain is visible"
		if c.Type.permission != "" {
			message += ". Check the permission: " + c.Type.permission
		}
		return Result{Status: domain.DNSTestFailed, Error: message, Zones: zones}
	}
	if c.Type.permission == "" && c.Type.CreatesRecords {
		return Result{Status: domain.DNSTestOK, Zones: zones}
	}
	if err := c.tryWriting(ctx, writable(zones, known)); err != nil {
		result := c.failure(err, "does not let this key change records. It needs the permission "+c.Type.permission)
		if c.Type.permission == "" {
			result = c.failure(err, "does not accept these credentials")
		}
		result.Zones = zones
		return result
	}
	return Result{Status: domain.DNSTestOK, Zones: zones}
}

func (c *Client) list(ctx context.Context, known []string) ([]string, error) {
	zones := []string{}
	if c.zones != nil {
		names, err := bounded(ctx, c, func() ([]string, error) { return c.zones(ctx) })
		if err != nil {
			return nil, err
		}
		for _, name := range names {
			if name = plain(name); name != "" && !slices.Contains(zones, name) {
				zones = append(zones, name)
			}
		}
		slices.Sort(zones)
		return zones, nil
	}
	if c.signIn != nil {
		if _, err := bounded(ctx, c, func() (struct{}, error) { return struct{}{}, c.signIn(ctx) }); err != nil {
			return nil, err
		}
		for _, name := range known {
			if _, err := c.GetRecords(ctx, name); err == nil {
				zones = append(zones, plain(name))
			}
		}
		return zones, nil
	}
	for _, name := range known {
		if CouldHold(c.Type.Type, name) {
			zones = append(zones, plain(name))
		}
	}
	return zones, nil
}

func (c *Client) tryWriting(ctx context.Context, zone string) error {
	record := libdns.TXT{Name: probeRecord, Text: rand.Text(), TTL: 10 * time.Minute}
	written, err := c.AppendRecords(ctx, zone, []libdns.Record{record})
	if err != nil {
		return err
	}
	if len(written) == 0 {
		written = []libdns.Record{record}
	}
	_, err = c.DeleteRecords(ctx, zone, written)
	return err
}

func (c *Client) failure(err error, reason string) Result {
	var known *Error
	message := err.Error()
	if errors.As(err, &known) {
		message = known.Message
		if known.Unreachable {
			return Result{Status: domain.DNSTestUnreachable, Error: c.Type.Label + " cannot be reached", Zones: []string{}}
		}
	}
	return Result{Status: domain.DNSTestFailed, Error: c.Type.Label + " " + reason + ". It answered: " + message, Zones: []string{}}
}

// CouldHold is false for names that can never be at a provider. Duck DNS has only
// its own.
func CouldHold(kind, name string) bool {
	return kind != domain.DNSProviderTypeDuckDNS || strings.HasSuffix(plain(name), ".duckdns.org")
}

// ZoneFor returns the zone that holds the records of a name.
func ZoneFor(name string, zones []string) string {
	name, best := plain(name), ""
	for _, zone := range zones {
		zone = plain(zone)
		if (name == zone || strings.HasSuffix(name, "."+zone)) && len(zone) > len(best) {
			best = zone
		}
	}
	return best
}

func writable(zones, known []string) string {
	for _, name := range known {
		if zone := ZoneFor(name, zones); zone != "" {
			return zone
		}
	}
	return zones[0]
}

func plain(name string) string {
	return strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), "."), "*.")
}
