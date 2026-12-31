package http

import "slices"

// hiddenVisitorWarnings is about addresses that stand in for all visitors, so
// that country rules, limits and join links hit the wrong one.
func (s *Server) hiddenVisitorWarnings() []map[string]any {
	if s.proxy == nil {
		return nil
	}
	warning := func(code, address string) map[string]any {
		return map[string]any{"code": code, "message": "The addresses of visitors are hidden behind " + address + ".", "address": address}
	}
	var out []map[string]any
	if address, container := s.proxy.HiddenVisitors(); container {
		out = append(out, warning("visitors_hidden_by_container", address.String()))
	} else if address.IsValid() {
		out = append(out, warning("visitors_hidden", address.String()))
	}
	var proxies []string
	for _, finding := range s.proxy.ForwarderReport().Findings {
		if !slices.Contains(proxies, finding.Prefix) {
			proxies = append(proxies, finding.Prefix)
			out = append(out, warning("proxy_not_trusted", finding.Prefix))
		}
	}
	return out
}
