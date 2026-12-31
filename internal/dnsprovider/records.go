package dnsprovider

import (
	"context"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/libdns/libdns"
)

const addressTTL = 5 * time.Minute

// ConflictError names a record that is in the way of a new one.
type ConflictError struct {
	Name     string
	Existing []string
}

func (e *ConflictError) Error() string {
	return fmt.Sprintf("%s already has the record %s", e.Name, strings.Join(e.Existing, " and "))
}

// PointTo creates the address records of the names. A name that already leads
// somewhere else is only changed with replace, otherwise nothing is written and
// a ConflictError comes back.
func (c *Client) PointTo(ctx context.Context, zone string, names []string, addresses []netip.Addr, replace bool) error {
	existing, err := c.GetRecords(ctx, zone)
	if err != nil {
		return err
	}
	type change struct{ old, fresh []libdns.Record }
	changes := make([]change, 0, len(names))
	for _, name := range names {
		relative := libdns.RelativeName(dotted(name), dotted(zone))
		wanted := make(map[netip.Addr]bool, len(addresses))
		for _, address := range addresses {
			wanted[address] = true
		}
		var next change
		var conflicts []string
		for _, record := range existing {
			entry := record.RR()
			if !sameName(entry.Name, relative, zone) {
				continue
			}
			switch entry.Type {
			case "A", "AAAA":
				if address, err := netip.ParseAddr(entry.Data); err == nil && wanted[address] {
					delete(wanted, address)
					continue
				}
			case "CNAME", "ALIAS", "ANAME":
			default:
				continue
			}
			next.old = append(next.old, record)
			conflicts = append(conflicts, entry.Type+" "+entry.Data)
		}
		if len(next.old) > 0 && !replace {
			return &ConflictError{Name: plainName(name), Existing: conflicts}
		}
		for _, address := range addresses {
			if wanted[address] {
				next.fresh = append(next.fresh, libdns.Address{Name: relative, TTL: addressTTL, IP: address})
			}
		}
		changes = append(changes, next)
	}
	for _, item := range changes {
		if err := c.swap(ctx, zone, item.old, item.fresh); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) swap(ctx context.Context, zone string, old, fresh []libdns.Record) error {
	for i, record := range old {
		// One at a time, some providers delete by name and only the first match.
		if _, err := c.DeleteRecords(ctx, zone, []libdns.Record{record}); err != nil {
			if c.gone(ctx, zone, record) {
				continue
			}
			_, _ = c.AppendRecords(context.WithoutCancel(ctx), zone, old[:i])
			return err
		}
	}
	if len(fresh) == 0 {
		return nil
	}
	if _, err := c.AppendRecords(ctx, zone, fresh); err != nil {
		if len(old) > 0 {
			_, _ = c.AppendRecords(context.WithoutCancel(ctx), zone, old)
		}
		return err
	}
	return nil
}

// gone is true when an earlier delete took this record along, some providers
// delete everything with the same name and type.
func (c *Client) gone(ctx context.Context, zone string, record libdns.Record) bool {
	existing, err := c.GetRecords(ctx, zone)
	if err != nil {
		return false
	}
	old := record.RR()
	for _, item := range existing {
		if entry := item.RR(); entry.Type == old.Type && entry.Name == old.Name && entry.Data == old.Data {
			return false
		}
	}
	return true
}

func sameName(name, relative, zone string) bool {
	name = strings.ToLower(libdns.RelativeName(dotted(libdns.AbsoluteName(name, dotted(zone))), dotted(zone)))
	return name == strings.ToLower(relative)
}

func plainName(name string) string { return strings.TrimSuffix(strings.ToLower(name), ".") }
