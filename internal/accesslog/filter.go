package accesslog

import (
	"bytes"
	"slices"
	"strconv"
	"strings"
	"time"
)

type Filter struct {
	Host      string
	ServiceID uint
	Status    string
	Method    string
	IP        string
	// Query is a list of words. Each has to appear in the address, the browser,
	// the user, the device, the key, the name of the service or the request ID.
	Query   string
	Outcome string
	// UserID finds what a person or one of their devices opened.
	UserID    uint
	DeviceID  uint
	Countries []string
	ASNs      []uint32
	Since     time.Time
	Before    time.Time
}

func (f Filter) matches(entry Entry) bool {
	switch {
	case entry.Time.IsZero(),
		!f.Before.IsZero() && !entry.Time.Before(f.Before),
		!f.Since.IsZero() && entry.Time.Before(f.Since),
		f.ServiceID != 0 && entry.ServiceID != f.ServiceID,
		f.UserID != 0 && !slices.Contains(entry.people(), f.UserID),
		f.DeviceID != 0 && entry.DeviceID != f.DeviceID,
		f.Method != "" && !strings.EqualFold(entry.Method, f.Method),
		f.Host != "" && !strings.Contains(entry.Host, strings.ToLower(f.Host)),
		f.IP != "" && !strings.HasPrefix(entry.RemoteAddr, f.IP),
		f.Outcome != "" && entry.Outcome != f.Outcome && entry.Result() != f.Outcome,
		len(f.Countries) > 0 && !slices.Contains(f.Countries, entry.Country),
		len(f.ASNs) > 0 && !slices.Contains(f.ASNs, entry.ASN),
		f.Status != "" && !statusMatches(f.Status, entry.Status):
		return false
	}
	if f.Query == "" {
		return true
	}
	text := strings.ToLower(strings.Join([]string{entry.Host + entry.Path, entry.UserAgent, entry.UserEmail, entry.Device, entry.KeyName, entry.ServiceName, entry.RequestID}, " "))
	for _, word := range strings.Fields(strings.ToLower(f.Query)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}

// people are who was signed in and whom the device belongs to.
func (e Entry) people() []uint {
	var out []uint
	if e.UserID != nil {
		out = append(out, *e.UserID)
	}
	if e.DeviceUserID != 0 && !slices.Contains(out, e.DeviceUserID) {
		out = append(out, e.DeviceUserID)
	}
	return out
}

func statusMatches(filter string, status int) bool {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if len(filter) == 3 && strings.HasSuffix(filter, "xx") && filter[0] >= '1' && filter[0] <= '5' {
		return status/100 == int(filter[0]-'0')
	}
	value, err := strconv.Atoi(filter)
	return err == nil && value == status
}

// needles are texts that every matching line contains in lower case. Looking
// for them is much faster than decoding the line.
func (f Filter) needles() [][]byte {
	var out [][]byte
	add := func(value string) {
		value = strings.ToLower(value)
		plain := func(r rune) bool {
			return r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("-._~/:@", r)
		}
		if value != "" && !strings.ContainsFunc(value, func(r rune) bool { return !plain(r) }) {
			out = append(out, []byte(value))
		}
	}
	add(f.Host)
	add(f.IP)
	for word := range strings.FieldsSeq(f.Query) {
		// Host and path are separate fields of a line.
		if at := strings.Index(word, "/"); at > 0 {
			add(word[:at])
			add(word[at:])
			continue
		}
		add(word)
	}
	return out
}

func containsAll(line []byte, needles [][]byte) bool {
	if len(needles) == 0 {
		return true
	}
	lower := bytes.ToLower(line)
	for _, needle := range needles {
		if !bytes.Contains(lower, needle) {
			return false
		}
	}
	return true
}
