package proxy

import (
	"net"
	"net/http"
	"net/url"
	"strings"

	"portlyn/internal/domain"
)

// permanentFor limits how long browsers remember a permanent redirect. Without
// it nobody who followed one could be sent somewhere else later.
const permanentFor = "max-age=3600"

func (m *Manager) redirectHandler(target *url.URL, routePath string, redirect domain.ServiceRedirect) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		to := *target
		if to.Scheme == "" {
			to.Scheme = m.forwardedProto(r)
			if _, port, err := net.SplitHostPort(r.Host); err == nil {
				to.Host = net.JoinHostPort(to.Host, port)
			}
		}
		if redirect.KeepPath {
			rest := stripRoutePrefix(routePath, r.URL.EscapedPath())
			if base := strings.TrimSuffix(to.EscapedPath(), "/"); base == "" || rest != "/" {
				if path, err := url.PathUnescape(base + rest); err == nil {
					to.Path, to.RawPath = path, base+rest
				}
			}
			to.RawQuery = strings.Trim(to.RawQuery+"&"+r.URL.RawQuery, "&")
		}
		if to.Host == r.Host && to.Scheme == m.forwardedProto(r) && to.RequestURI() == r.URL.RequestURI() {
			refuse(w, r, http.StatusLoopDetected, "redirect_loop", "the redirect leads to itself", visitorPage{Title: "This address leads to itself"})
			return
		}
		status := http.StatusTemporaryRedirect
		w.Header().Set("Cache-Control", "no-store")
		if redirect.Permanent {
			status = http.StatusPermanentRedirect
			w.Header().Set("Cache-Control", permanentFor)
		}
		http.Redirect(w, r, to.String(), status)
	})
}
