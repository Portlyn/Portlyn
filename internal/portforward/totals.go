package portforward

import "sync"

// Totals count everything a port has seen since the hub started. Unlike the
// numbers in Status they go on when the settings of the port change.
type Totals struct {
	Connections int64
	Refused     int64
	BytesIn     int64
	BytesOut    int64
}

func (t Totals) plus(status Status) Totals {
	t.Connections += status.Total
	t.Refused += status.Denied
	t.BytesIn += status.RxBytes
	t.BytesOut += status.TxBytes
	return t
}

// ended holds the numbers of runners that were replaced.
type ended struct {
	mu     sync.Mutex
	totals map[uint]Totals
}

func (e *ended) add(id uint, status Status) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.totals == nil {
		e.totals = make(map[uint]Totals)
	}
	e.totals[id] = e.totals[id].plus(status)
}

func (m *Manager) Totals() map[uint]Totals {
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.ended.mu.Lock()
	defer m.ended.mu.Unlock()
	out := make(map[uint]Totals, len(m.runners)+len(m.ended.totals))
	for id, totals := range m.ended.totals {
		out[id] = totals
	}
	for id, current := range m.runners {
		out[id] = out[id].plus(current.status())
	}
	return out
}
