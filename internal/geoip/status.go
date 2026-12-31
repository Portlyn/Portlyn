package geoip

import "time"

const (
	StateOff      = "off"
	StateLoading  = "loading"
	StateReady    = "ready"
	StateOutdated = "outdated"
	StateFailed   = "failed"
)

type Status struct {
	Enabled bool   `json:"enabled"`
	State   string `json:"state"`
	// Automatic is false with an own or uploaded file.
	Automatic bool `json:"automatic"`
	// Updating is true while a check runs, also with a file already loaded.
	Updating       bool       `json:"updating"`
	Source         string     `json:"source,omitempty"`
	OperatorSource string     `json:"operator_source,omitempty"`
	BuiltAt        *time.Time `json:"built_at,omitempty"`
	CheckedAt      *time.Time `json:"checked_at,omitempty"`
	NextCheckAt    *time.Time `json:"next_check_at,omitempty"`
	Error          string     `json:"error,omitempty"`
	ErrorHost      string     `json:"error_host,omitempty"`
}

func (u *Updater) Status() Status {
	u.mu.Lock()
	defer u.mu.Unlock()
	country, asn := u.lookup.get(Country), u.lookup.get(ASN)
	status := Status{
		Enabled:     u.config.Enabled,
		State:       StateOff,
		Automatic:   u.config.automatic(),
		Updating:    u.running,
		CheckedAt:   unlessZero(u.checkedAt),
		NextCheckAt: unlessZero(u.nextCheck),
	}
	if !u.config.Enabled {
		return status
	}
	if u.problem != nil {
		status.Error, status.ErrorHost = u.problem.Code, u.problem.Host
	}
	if asn != nil {
		status.OperatorSource = asn.source
	}
	switch {
	case country != nil:
		status.State, status.Source, status.BuiltAt = StateReady, country.source, &country.builtAt
		if u.opts.now().Sub(country.builtAt) > outdatedAfter {
			status.State = StateOutdated
		}
	case u.problem != nil && !u.running:
		status.State = StateFailed
	default:
		status.State = StateLoading
	}
	return status
}

func unlessZero(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	utc := value.UTC()
	return &utc
}
