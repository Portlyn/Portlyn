package http

import (
	"context"
	"net"
	"sync"
	"time"
)

// lookups remembers answers of the name server for a moment, so that a file
// with many services asks once, before it holds the database.
var lookups = struct {
	sync.Mutex
	items map[string]lookupAnswer
}{items: map[string]lookupAnswer{}}

type lookupAnswer struct {
	at  time.Time
	ips []net.IP
	err error
}

const (
	lookupTimeout = 5 * time.Second
	lookupMemory  = 30 * time.Second
)

func lookUpHost(host string) ([]net.IP, error) {
	lookups.Lock()
	answer, known := lookups.items[host]
	lookups.Unlock()
	if known && time.Since(answer.at) < lookupMemory {
		return answer.ips, answer.err
	}
	ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
	defer cancel()
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip", host)
	now := time.Now()
	lookups.Lock()
	defer lookups.Unlock()
	for name, item := range lookups.items {
		if now.Sub(item.at) >= lookupMemory {
			delete(lookups.items, name)
		}
	}
	lookups.items[host] = lookupAnswer{at: now, ips: ips, err: err}
	return ips, err
}
