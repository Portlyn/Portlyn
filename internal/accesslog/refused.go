package accesslog

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"time"
)

// RefusedAddress is a visitor who was turned away, and how often.
type RefusedAddress struct {
	Address   string    `json:"address"`
	Count     int       `json:"count"`
	Last      time.Time `json:"last"`
	ServiceID uint      `json:"service_id,omitempty"`
	Device    string    `json:"device,omitempty"`
	Country   string    `json:"country,omitempty"`
	ASN       uint32    `json:"asn,omitempty"`
	Operator  string    `json:"operator,omitempty"`
}

// Refused lists who was turned away most often since a moment. It reads only
// what the index says.
func (r *Recorder) Refused(ctx context.Context, since time.Time) ([]RefusedAddress, error) {
	if r == nil {
		return nil, nil
	}
	found := map[string]refusal{}
	var err error
	if r.files != nil {
		err = r.files.refused(ctx, since, found)
	} else {
		_, _, err = r.memory.scan(ctx, Filter{Outcome: ResultRefused, Since: since}, span{}, nil, func(entry Entry, _ Cursor) bool {
			if entry.RemoteAddr != "" {
				found[entry.RemoteAddr] = found[entry.RemoteAddr].with(entry)
			}
			return true
		})
	}
	if err != nil {
		return nil, err
	}
	addresses := slices.SortedFunc(maps.Keys(found), func(x, y string) int {
		return cmp.Or(cmp.Compare(found[y].Count, found[x].Count), found[y].Last.Compare(found[x].Last), cmp.Compare(x, y))
	})
	out := make([]RefusedAddress, 0, min(len(addresses), refusedTop))
	for _, address := range addresses[:min(len(addresses), refusedTop)] {
		item := found[address]
		out = append(out, RefusedAddress{address, item.Count, item.Last, item.ServiceID, item.Device, item.Country, item.ASN, item.Operator})
	}
	return out, nil
}

func (s *fileStore) refused(ctx context.Context, since time.Time, found map[string]refusal) error {
	now, _ := s.live()
	segments, err := listSegments(s.dir)
	if err != nil {
		return err
	}
	for _, item := range segments {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if item.day < dayOf(since.Add(-lateBy)) {
			continue
		}
		blocks := now.blocks
		if item.segment != now.segment {
			if blocks, _, err = readIndex(s.dir, item.segment); err != nil {
				continue
			}
		}
		for _, b := range blocks {
			if b.To.Before(since) {
				continue
			}
			for address, item := range b.Refused {
				found[address] = found[address].plus(item)
			}
		}
	}
	return nil
}
