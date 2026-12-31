package accesslog

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	blockBytes = 1 << 20
	// keepRefused limits how many addresses a block lists. Whoever tries often
	// is in many blocks.
	keepRefused = 50
)

var knownMethods = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}

// refusal sums up how often an address was turned away.
type refusal struct {
	Count     int       `json:"n"`
	Last      time.Time `json:"last"`
	ServiceID uint      `json:"service,omitempty"`
	Device    string    `json:"device,omitempty"`
	Country   string    `json:"country,omitempty"`
	ASN       uint32    `json:"asn,omitempty"`
	Operator  string    `json:"operator,omitempty"`
}

// block describes a stretch of a file. It covers one hour at most and says
// what is inside, so that a search can pass over it without reading.
type block struct {
	At       int64              `json:"at"`
	Len      int64              `json:"len"`
	PackedAt int64              `json:"packed_at,omitempty"`
	Packed   int64              `json:"packed,omitempty"`
	From     time.Time          `json:"from"`
	To       time.Time          `json:"to"`
	Services map[uint]int       `json:"services"`
	Results  map[string]int     `json:"results"`
	Statuses map[int]int        `json:"statuses"`
	Methods  map[string]int     `json:"methods"`
	Places   map[string]int     `json:"places"`
	Users    map[uint]int       `json:"users,omitempty"`
	Devices  map[uint]int       `json:"devices,omitempty"`
	Refused  map[string]refusal `json:"refused,omitempty"`
}

func newBlock(at int64) *block {
	return &block{
		At: at, Services: map[uint]int{}, Results: map[string]int{}, Statuses: map[int]int{}, Methods: map[string]int{},
		Places: map[string]int{}, Users: map[uint]int{}, Devices: map[uint]int{}, Refused: map[string]refusal{},
	}
}

func (b *block) add(entry Entry, size int64) {
	b.Len += size
	if b.From.IsZero() || entry.Time.Before(b.From) {
		b.From = entry.Time
	}
	if entry.Time.After(b.To) {
		b.To = entry.Time
	}
	b.Services[entry.ServiceID]++
	b.Results[entry.Result()]++
	b.Statuses[entry.Status]++
	b.Methods[methodKey(entry.Method)]++
	b.Places[entry.Country]++
	for _, person := range entry.people() {
		b.Users[person]++
	}
	if entry.DeviceID != 0 {
		b.Devices[entry.DeviceID]++
	}
	if entry.RemoteAddr != "" && entry.Result() == ResultRefused {
		b.Refused[entry.RemoteAddr] = b.Refused[entry.RemoteAddr].with(entry)
	}
}

func (r refusal) with(entry Entry) refusal {
	item := refusal{Count: 1, Last: entry.Time, ServiceID: entry.ServiceID, Device: entry.Device, Country: entry.Country, ASN: entry.ASN, Operator: entry.Operator}
	if strings.Contains(entry.RemoteAddr, "/") {
		// A shortened address stands for many devices.
		item.Device = ""
	}
	return r.plus(item)
}

func (r refusal) plus(other refusal) refusal {
	if other.Last.Before(r.Last) {
		r, other = other, r
	}
	other.Count += r.Count
	return other
}

// methodKey keeps invented methods out of the index.
func methodKey(method string) string {
	if slices.Contains(knownMethods, method) {
		return method
	}
	return "other"
}

func (b *block) clone() block {
	out := *b
	out.Services, out.Results, out.Statuses = maps.Clone(b.Services), maps.Clone(b.Results), maps.Clone(b.Statuses)
	out.Methods, out.Places, out.Users = maps.Clone(b.Methods), maps.Clone(b.Places), maps.Clone(b.Users)
	out.Devices = maps.Clone(b.Devices)
	out.Refused = maps.Clone(b.Refused)
	return out
}

func (b *block) shorten() {
	if len(b.Refused) <= keepRefused {
		return
	}
	addresses := slices.SortedFunc(maps.Keys(b.Refused), func(x, y string) int {
		return cmp.Or(cmp.Compare(b.Refused[y].Count, b.Refused[x].Count), cmp.Compare(x, y))
	})
	for _, address := range addresses[keepRefused:] {
		delete(b.Refused, address)
	}
}

// startsNew is true for a request that does not belong into the block any more.
func (b *block) startsNew(at time.Time) bool {
	return b.Len >= blockBytes || !b.From.Truncate(time.Hour).Equal(at.Truncate(time.Hour))
}

func (b *block) mayMatch(f Filter) bool {
	if !f.Before.IsZero() && !b.From.Before(f.Before) || !f.Since.IsZero() && b.To.Before(f.Since) {
		return false
	}
	if f.ServiceID != 0 && b.Services[f.ServiceID] == 0 || f.UserID != 0 && b.Users[f.UserID] == 0 || f.DeviceID != 0 && b.Devices[f.DeviceID] == 0 {
		return false
	}
	if f.Method != "" && b.Methods[methodKey(strings.ToUpper(f.Method))] == 0 {
		return false
	}
	if f.Outcome != "" && b.Results[f.Outcome] == 0 && (f.Outcome != outcomeDenied || b.Results[ResultRefused]+b.Results[ResultSignIn] == 0) {
		return false
	}
	if len(f.Countries) > 0 && !slices.ContainsFunc(f.Countries, func(code string) bool { return b.Places[code] > 0 }) {
		return false
	}
	if f.Status != "" {
		for status := range b.Statuses {
			if statusMatches(f.Status, status) {
				return true
			}
		}
		return false
	}
	return true
}
