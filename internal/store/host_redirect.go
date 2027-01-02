package store

import (
	"context"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

// withHostRedirect adds the redirect between a domain and its www name. A
// service at exactly this host comes first, a wildcard service does not.
func (s *SQLRoutingStore) withHostRedirect(ctx context.Context, host string, routes []routing.RouteConfig) ([]routing.RouteConfig, error) {
	if len(routes) > 0 && !domain.IsWildcardHost(routes[0].Host) {
		return routes, nil
	}
	query := s.db.WithContext(ctx).Where("LOWER(name) = ? AND www_redirect = ?", host, domain.WWWToWWW)
	if bare, ok := strings.CutPrefix(host, "www."); ok {
		query = query.Or("LOWER(name) = ? AND www_redirect = ?", bare, domain.WWWToBare)
	}
	var found []domain.Domain
	if err := query.Limit(1).Find(&found).Error; err != nil || len(found) == 0 {
		return routes, err
	}
	item := found[0]
	name := strings.ToLower(item.Name)
	to := name
	if item.WWWRedirect == domain.WWWToWWW {
		to = "www." + name
	}
	// The redirect opens nothing, so it goes on during a lockdown. The service it
	// leads to has its own checks.
	return []routing.RouteConfig{{
		ServiceName:     name,
		DomainID:        item.ID,
		Host:            host,
		Path:            "/",
		TargetURL:       "//" + to,
		Service:         domain.Service{Name: name, DomainID: item.ID, Domain: item, Enabled: true, StaysOpen: true},
		EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic},
		AllowCIDRs:      item.IPAllowlist,
		BlockCIDRs:      item.IPBlocklist,
		Delivery:        domain.StoredDelivery{Redirect: &domain.ServiceRedirect{KeepPath: true, Permanent: true}},
	}}, nil
}
