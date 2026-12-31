package http

import (
	stdhttp "net/http"
	"strings"

	"portlyn/internal/domain"
)

// routeIsFree refuses a second service on the same host and path, only one of
// the two would ever be reached. A service that stays where it was passes, pairs
// from earlier versions have to stay editable. Callers hold s.routes until the
// service is stored.
func (s *Server) routeIsFree(w stdhttp.ResponseWriter, r *stdhttp.Request, item domain.Service, before *domain.Service) bool {
	if before != nil && before.DomainID == item.DomainID && before.Subdomain == item.Subdomain && routePath(before.Path) == routePath(item.Path) {
		return true
	}
	base, err := s.domains.GetByID(r.Context(), item.DomainID)
	if err != nil {
		s.handleStoreError(w, err)
		return false
	}
	others, err := s.services.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return false
	}
	host := domain.ServiceHostname(base.Name, item.Subdomain)
	for _, other := range others {
		if other.ID != item.ID && domain.ServiceHost(other) == host && routePath(other.Path) == routePath(item.Path) {
			writeError(w, stdhttp.StatusConflict, "route_taken", "The service "+other.Name+" already uses "+host+strings.TrimSuffix(routePath(item.Path), "/"))
			return false
		}
	}
	return true
}

func routePath(value string) string {
	return "/" + strings.Join(strings.FieldsFunc(value, func(char rune) bool { return char == '/' }), "/")
}
