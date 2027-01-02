package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/domain"
)

// delivery is what happens to requests and answers around the app itself.
type delivery struct {
	domain.ServiceDelivery
	manager   *Manager
	serviceID uint
	// routePath is cut off before the app gets the request, basePath is added.
	routePath string
	basePath  string
}

// visitor is what the proxy knows about a request before it is rewritten.
type visitor struct {
	host      string
	address   string
	email     string
	uri       string
	encodings string
	https     bool
}

type visitorKey struct{}

func (m *Manager) deliver(proxy *httputil.ReverseProxy, config RouteConfig, target *url.URL, strippedPath string) http.Handler {
	d := &delivery{
		ServiceDelivery: domain.ServiceDelivery(config.Delivery),
		manager:         m,
		serviceID:       config.ServiceID,
		routePath:       strippedPath,
		basePath:        normalizePath(target.Path),
	}
	if d.Redirect != nil {
		return m.redirectHandler(target, normalizePath(config.Path), *d.Redirect)
	}
	if d.HTTP2 && target.Scheme == "http" {
		proxy.Transport = upgradeTransport{RoundTripper: proxy.Transport, upgrades: m.transportWithout2(proxy.Transport)}
	}
	director, modify := proxy.Director, proxy.ModifyResponse
	proxy.Director = func(req *http.Request) {
		director(req)
		d.changeRequest(req)
	}
	proxy.ModifyResponse = func(resp *http.Response) error {
		if err := modify(resp); err != nil {
			return err
		}
		d.changeResponse(resp)
		if try := attemptOf(resp.Request.Context()); try != nil && !isMarkedPreflight(resp.Request) {
			try.stick(resp.Header)
		}
		return nil
	}
	limit := int64(d.UploadMB) << 20
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if limit > 0 && r.ContentLength != 0 {
			if r.ContentLength > limit {
				refuseUpload(w, r, limit)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		proxy.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, visitor{
			host:      normalizeHost(r.Host),
			address:   m.authoritativeClientIP(r),
			email:     r.Header.Get("X-Portlyn-User-Email"),
			uri:       r.URL.RequestURI(),
			encodings: strings.Join(r.Header.Values("Accept-Encoding"), ","),
			https:     m.forwardedProto(r) == "https",
		})))
	})
}

func visitorOf(ctx context.Context) visitor {
	found, _ := ctx.Value(visitorKey{}).(visitor)
	return found
}

// keepListedHeaders stops visitors from naming headers in Connection that the
// proxy sets itself, it would drop them on the way to the app. An upgrade to
// h2c would carry further requests past every check.
func keepListedHeaders(headers http.Header) {
	upgrade := false
	for _, line := range headers.Values("Connection") {
		for _, token := range strings.Split(line, ",") {
			upgrade = upgrade || strings.EqualFold(strings.TrimSpace(token), "upgrade")
		}
	}
	headers.Del("Connection")
	if !upgrade || strings.Contains(strings.ToLower(strings.Join(headers.Values("Upgrade"), ",")), "h2c") {
		headers.Del("Upgrade")
		return
	}
	headers.Set("Connection", "Upgrade")
}

func (d *delivery) changeResponse(resp *http.Response) {
	dropPortlynCookies(resp.Header)
	if resp.StatusCode == http.StatusSwitchingProtocols {
		return
	}
	from := visitorOf(resp.Request.Context())
	d.rewriteLocation(resp, from)
	d.rewriteCookiePaths(resp.Header)
	if d.SecurityHeaders {
		addSecurityHeaders(resp.Header, from.https)
	}
	for _, rule := range d.ResponseHeaders {
		dropHeader(resp.Header, rule.Name)
		if value, ok := from.expand(rule.Value); ok && !rule.Remove {
			resp.Header.Set(rule.Name, value)
		}
	}
	if d.Compress {
		compressAnswer(resp, from.encodings)
	}
}

// withDelivery gives services with own limits or HTTP/2 their own connections.
func (m *Manager) withDelivery(base *http.Transport, settings domain.StoredDelivery, scheme string) *http.Transport {
	if settings.AnswerSeconds == 0 && !settings.HTTP2 {
		return base
	}
	kind := fmt.Sprintf("answer %d http2 %t %s", settings.AnswerSeconds, settings.HTTP2, scheme)
	return m.sharedTransport(base, kind, func(base *http.Transport) *http.Transport {
		transport := base.Clone()
		if settings.AnswerSeconds > 0 {
			transport.ResponseHeaderTimeout = time.Duration(settings.AnswerSeconds) * time.Second
		}
		if settings.HTTP2 {
			UseHTTP2(transport, scheme)
		}
		return transport
	})
}

// UseHTTP2 talks HTTP/2 to a target, also without TLS as gRPC servers expect it.
func UseHTTP2(transport *http.Transport, scheme string) {
	protocols := new(http.Protocols)
	if scheme == "https" {
		protocols.SetHTTP1(true)
		protocols.SetHTTP2(true)
	} else {
		protocols.SetUnencryptedHTTP2(true)
	}
	transport.Protocols = protocols
}

const silentTarget = 15 * time.Second

// noticeSilence lets go of an HTTP/2 connection when the target is gone without
// closing it. All requests share one connection, so they would all wait until
// the system gives up on it.
func noticeSilence(transport *http.Transport, after time.Duration) {
	transport.HTTP2 = &http.HTTP2Config{SendPingTimeout: after, PingTimeout: after}
}

// upgradeTransport sends websockets over HTTP/1.1, HTTP/2 cannot carry them.
type upgradeTransport struct {
	http.RoundTripper
	upgrades http.RoundTripper
}

func (t upgradeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Header.Get("Upgrade") != "" {
		return t.upgrades.RoundTrip(req)
	}
	return t.RoundTripper.RoundTrip(req)
}

func (m *Manager) transportWithout2(current http.RoundTripper) http.RoundTripper {
	retry, ok := current.(*retryTransport)
	if !ok {
		return current
	}
	base, ok := retry.base.(*http.Transport)
	if !ok {
		return current
	}
	plain := m.sharedTransport(base, "http1", func(base *http.Transport) *http.Transport {
		transport := base.Clone()
		transport.Protocols = new(http.Protocols)
		transport.Protocols.SetHTTP1(true)
		return transport
	})
	return &retryTransport{base: plain, retries: retry.retries, backoff: retry.backoff}
}

func refuseUpload(w http.ResponseWriter, r *http.Request, limit int64) {
	size := strconv.FormatInt(limit>>20, 10)
	refuse(w, r, http.StatusRequestEntityTooLarge, "too_large", "at most "+size+" MB can be sent at once",
		visitorPage{Title: say("page.tooLarge"), Text: say("page.uploadLimit", "size", size)})
}

// unanswered replies when the target did not, or when the request broke off.
func (m *Manager) unanswered(w http.ResponseWriter, r *http.Request, route Route, err error) {
	var (
		tooLarge *http.MaxBytesError
		slow     net.Error
	)
	switch {
	case errors.As(err, &tooLarge):
		refuseUpload(w, r, tooLarge.Limit)
	case route.Standby.WhenDown:
		refuseForMaintenance(w, r, route)
	case errors.As(err, &slow) && slow.Timeout() && !hangs(err):
		refuse(w, r, http.StatusGatewayTimeout, "upstream_timeout", "upstream target did not answer in time",
			visitorPage{Title: say("page.tooSlow", "service", route.ServiceName), Text: say("page.retryLater"), Retry: true})
	default:
		refuse(w, r, http.StatusBadGateway, "upstream_unavailable", "upstream target request failed", notAnswering(route))
	}
}
