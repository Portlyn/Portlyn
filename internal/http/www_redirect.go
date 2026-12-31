package http

import (
	"context"
	"fmt"

	"portlyn/internal/domain"
)

func wwwName(name string) string {
	if name = normalizeHostname(name); name == "" {
		return ""
	}
	return "www." + name
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// checkWWWRedirect refuses a redirect that would do nothing, because the proxy
// prefers a service at the same address.
func (s *Server) checkWWWRedirect(ctx context.Context, item *domain.Domain) error {
	host := item.RedirectedHost()
	if host == "" {
		return nil
	}
	services, err := s.services.List(ctx)
	if err != nil {
		return err
	}
	for _, service := range services {
		if domain.ServiceHost(service) == host {
			return fmt.Errorf("%s has its own service: %s", host, service.Name)
		}
	}
	return nil
}

// useWWWRedirect makes a changed redirect work right away.
func (s *Server) useWWWRedirect(ctx context.Context, item *domain.Domain) error {
	for _, host := range []string{normalizeHostname(item.Name), wwwName(item.Name)} {
		if err := s.proxy.InvalidateHost(ctx, host); err != nil {
			return err
		}
	}
	return nil
}
