package proxy

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
)

func deliveredRoute(target, path string, settings domain.StoredDelivery) routing.RouteConfig {
	route := publicRoute(1, "app.example.com", path, target)
	route.Delivery = settings
	return route
}

func startApp(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	app := httptest.NewServer(handler)
	t.Cleanup(app.Close)
	return app
}

func askWith(m *Manager, method, target string, body io.Reader, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, body)
	req.RemoteAddr = "203.0.113.5:12345"
	for name, value := range headers {
		req.Header.Set(name, value)
	}
	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, req)
	return rec
}

func TestOwnRequestHeaders(t *testing.T) {
	var got *http.Request
	app := startApp(t, func(_ http.ResponseWriter, r *http.Request) { got = r })
	m := newRuntimeManager(deliveredRoute(app.URL, "/", domain.StoredDelivery{RequestHeaders: []domain.HeaderRule{
		{Name: "X-From", Value: "{client_ip} on {host}"},
		{Name: "Remote-User", Value: "{user_email}"},
		{Name: "X-Forwarded-For", Remove: true},
		{Name: "Host", Value: "inside.lan"},
	}}))
	askWith(m, http.MethodGet, "http://app.example.com/", nil, map[string]string{
		"Remote-User": "admin@example.com", "Remote_user": "admin@example.com", "X-Kept": "yes",
	})
	if got.Header.Get("X-From") != "203.0.113.5 on app.example.com" || got.Host != "inside.lan" || got.Header.Get("X-Kept") != "yes" {
		t.Errorf("host %q, headers %v", got.Host, got.Header)
	}
	for _, name := range []string{"Remote-User", "Remote_user", "X-Forwarded-For"} {
		if _, sent := got.Header[http.CanonicalHeaderKey(name)]; sent {
			t.Errorf("%s reached the app: %v", name, got.Header)
		}
	}
}

func TestVisitorsCannotDropHeadersOfTheProxy(t *testing.T) {
	var got http.Header
	app := startApp(t, func(_ http.ResponseWriter, r *http.Request) { got = r.Header })
	m := newRuntimeManager(deliveredRoute(app.URL, "/", domain.StoredDelivery{RequestHeaders: []domain.HeaderRule{{Name: "X-Tenant", Value: "guests"}}}))
	askWith(m, http.MethodGet, "http://app.example.com/", nil, map[string]string{"Connection": "close, X-Tenant, X-Real-Ip"})
	if got.Get("X-Tenant") != "guests" || got.Get("X-Real-Ip") != "203.0.113.5" {
		t.Errorf("headers %v", got)
	}
	req := requestFrom("http://hub.example.com/api/v1/me", "203.0.113.5:1")
	req.Header.Set("Connection", "X-Real-Ip, X-Forwarded-Proto")
	record(func(w http.ResponseWriter) {
		m.adminProxy(app.URL, http.DefaultTransport.(*http.Transport).Clone()).ServeHTTP(w, req)
	})
	if got.Get("X-Real-Ip") != "203.0.113.5" || got.Get("X-Forwarded-Proto") != "http" {
		t.Errorf("the API does not learn where the request comes from: %v", got)
	}
	askWith(m, http.MethodGet, "http://app.example.com/", nil, map[string]string{"Connection": "Upgrade, HTTP2-Settings", "Upgrade": "h2c", "HTTP2-Settings": "AAMAAABkAARAAAAAAAIAAAAA"})
	if got.Get("Upgrade") != "" || got.Get("Connection") != "" {
		t.Errorf("an upgrade to h2c goes past the checks: %v", got)
	}
}

func TestOwnAnswerHeaders(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Server", "old/1.0")
		w.Header().Set("X-Frame-Options", "DENY")
	})
	m := newRuntimeManager(deliveredRoute(app.URL, "/", domain.StoredDelivery{
		SecurityHeaders: true,
		ResponseHeaders: []domain.HeaderRule{{Name: "server", Remove: true}, {Name: "Access-Control-Allow-Origin", Value: "https://{host}"}, {Name: "Referrer-Policy", Value: "no-referrer"}},
	}))
	header := ask(m, http.MethodGet, "http://app.example.com/").Header()
	for name, want := range map[string]string{
		"Server": "", "Access-Control-Allow-Origin": "https://app.example.com", "X-Frame-Options": "DENY",
		"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Strict-Transport-Security": "",
	} {
		if got := header.Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if header := ask(m, http.MethodGet, "https://app.example.com/").Header(); header.Get("Strict-Transport-Security") == "" {
		t.Error("no HSTS over HTTPS")
	}
}

func TestDeliverySettingsAreChecked(t *testing.T) {
	node := uint(3)
	rule := func(name, value string) domain.ServiceDelivery {
		return domain.ServiceDelivery{RequestHeaders: []domain.HeaderRule{{Name: name, Value: value}}}
	}
	for name, item := range map[string]domain.Service{
		"identity":       {Delivery: rule("X-Portlyn-User-Email", "a")},
		"identity as _":  {Delivery: rule("x_portlyn_user_email", "a")},
		"hop by hop":     {Delivery: rule("Transfer-Encoding", "chunked")},
		"length":         {Delivery: rule("Content-Length", "1")},
		"name":           {Delivery: rule("X Foo", "a")},
		"line break":     {Delivery: rule("X-Foo", "a\r\nX-Portlyn-User-Role: admin")},
		"no value":       {Delivery: rule("X-Foo", " ")},
		"placeholder":    {Delivery: rule("X-Foo", "{user}")},
		"host of answer": {Delivery: domain.ServiceDelivery{ResponseHeaders: []domain.HeaderRule{{Name: "Host", Value: "a"}}}},
		"twice":          {Delivery: domain.ServiceDelivery{ResponseHeaders: []domain.HeaderRule{{Name: "X-A", Value: "a"}, {Name: "x-a", Remove: true}}}},
		"time":           {Delivery: domain.ServiceDelivery{AnswerSeconds: -1}},
		"upload":         {Delivery: domain.ServiceDelivery{UploadMB: 1 << 21}},
		"network":        {Delivery: domain.ServiceDelivery{Maintenance: domain.Maintenance{Networks: []string{"home"}}}},
		"time zone":      {Delivery: domain.ServiceDelivery{Maintenance: domain.Maintenance{Timezone: "Europe/Berln"}}},
		"redirect":       {NodeID: &node, Delivery: domain.ServiceDelivery{Redirect: &domain.ServiceRedirect{}}},
	} {
		if err := ValidateService(item); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	good := rule("Permissions-Policy", `camera=(), report={"group":"default"}`)
	good.RequestHeaders = append(good.RequestHeaders, domain.HeaderRule{Name: "Host", Value: "nas.lan"})
	if err := ValidateService(domain.Service{Delivery: good}); err != nil {
		t.Error(err)
	}
}

func TestPathsOfAnApp(t *testing.T) {
	var got string
	app := startApp(t, func(_ http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath() + " " + r.Header.Get("X-Forwarded-Prefix")
	})
	for _, c := range []struct {
		target, path string
		keep         bool
		sent, want   string
	}{
		{"", "/media", false, "/media/a%2Fb", "/a%2Fb /media"},
		{"", "/media", true, "/media/a%2Fb", "/media/a%2Fb "},
		{"/jellyfin", "/", false, "/web/", "/jellyfin/web/ "},
		{"/jellyfin/", "/media", false, "/media/web", "/jellyfin/web /media"},
		{"/apps", "/media", true, "/media/web", "/apps/media/web "},
	} {
		m := newRuntimeManager(deliveredRoute(app.URL+c.target, c.path, domain.StoredDelivery{KeepPath: c.keep}))
		ask(m, http.MethodGet, "http://app.example.com"+c.sent)
		if got != c.want {
			t.Errorf("%+v: the app got %q", c, got)
		}
	}
}

func TestRedirectsOfAnAppStayPublic(t *testing.T) {
	var location string
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", strings.ReplaceAll(location, "SELF", r.Host))
		w.Header().Add("Set-Cookie", "a=1; Path=/jellyfin; HttpOnly")
		w.Header().Add("Set-Cookie", "b=2; Path=/")
		w.WriteHeader(http.StatusFound)
	})
	for _, c := range []struct{ target, path, location, want string }{
		{"/jellyfin", "/", "/jellyfin/web/?a=b%20c#top", "/web/?a=b%20c#top"},
		{"/jellyfin", "/", "http://SELF/jellyfin/web", "/web"},
		{"/jellyfin", "/", "/elsewhere", "/elsewhere"},
		{"", "/media", "/login", "/media/login"},
		{"", "/media", "/media/login", "/media/login"},
		{"", "/media", "/other/start", "/other/start"},
		{"", "/media", "login", "login"},
		{"", "/media", "https://accounts.example.net/login", "https://accounts.example.net/login"},
		{"", "/", "http://SELF/login", "/login"},
		{"", "/", "/login", "/login"},
		{"", "/", "https://SELF/start", "https://SELF/start"},
		{"", "/media", "http://SELF/media/login", "/media/login"},
		{"", "/", "http://SELF//evil.example/", "/evil.example/"},
		{"/jellyfin", "/", "/jellyfin//evil.example/", "/evil.example/"},
	} {
		location = c.location
		start := c.path + "/start"
		other := publicRoute(2, "app.example.com", "/other", app.URL)
		m := newRuntimeManager(deliveredRoute(app.URL+c.target, c.path, domain.StoredDelivery{}), other)
		answer := ask(m, http.MethodGet, "http://app.example.com"+strings.Replace(start, "//", "/", 1))
		want := strings.ReplaceAll(c.want, "SELF", strings.TrimPrefix(app.URL, "http://"))
		if got := answer.Header().Get("Location"); got != want {
			t.Errorf("%+v: got %q", c, got)
		}
		cookies := answer.Header()["Set-Cookie"]
		if c.target != "" && cookies[0] != "a=1; Path=/; HttpOnly" || cookies[1] != "b=2; Path=/" {
			t.Errorf("%+v: cookies %q", c, cookies)
		}
	}
}

func TestLimitsOfAService(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			select {
			case <-time.After(5 * time.Second):
			case <-r.Context().Done():
			}
		}
		size, _ := io.Copy(io.Discard, r.Body)
		_, _ = fmt.Fprint(w, size)
	})
	m := newRuntimeManager(deliveredRoute(app.URL, "/", domain.StoredDelivery{AnswerSeconds: 1, UploadMB: 1}))
	if rec := ask(m, http.MethodGet, "http://app.example.com/slow"); rec.Code != http.StatusGatewayTimeout {
		t.Errorf("slow answer: %d", rec.Code)
	}
	fits, tooLarge := bytes.Repeat([]byte("a"), 1<<20), bytes.Repeat([]byte("a"), 1<<20+1)
	if rec := askWith(m, http.MethodPost, "http://app.example.com/", bytes.NewReader(fits), nil); rec.Body.String() != strconv.Itoa(len(fits)) {
		t.Errorf("allowed upload: %d %s", rec.Code, rec.Body)
	}
	if rec := askWith(m, http.MethodPost, "http://app.example.com/", bytes.NewReader(tooLarge), nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("announced upload: %d", rec.Code)
	}
	if rec := askWith(m, http.MethodPost, "http://app.example.com/", io.MultiReader(bytes.NewReader(tooLarge)), nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("upload of unknown size: %d", rec.Code)
	}
}

func TestHTTP2Targets(t *testing.T) {
	answer := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Trailer", "Grpc-Status")
		_, _ = io.WriteString(w, r.Proto)
		w.Header().Set("Grpc-Status", "0")
	})
	plain := httptest.NewUnstartedServer(answer)
	plain.Config.Protocols = new(http.Protocols)
	plain.Config.Protocols.SetUnencryptedHTTP2(true)
	plain.Start()
	defer plain.Close()
	secure := httptest.NewUnstartedServer(answer)
	secure.EnableHTTP2 = true
	secure.StartTLS()
	defer secure.Close()

	node := uint(7)
	tunnel := fakeNodeTunnel{fmt.Sprintf("10.42.0.3:%d", domain.ServiceTunnelPort(1)): strings.TrimPrefix(secure.URL, "https://")}
	overNode := deliveredRoute("https://nas.lan", "/", domain.StoredDelivery{HTTP2: true})
	overNode.Service.NodeID, overNode.Service.Node, overNode.Service.UpstreamSkipVerify = &node, &domain.Node{ID: node, WGTunnelIP: "10.42.0.3"}, true
	for name, route := range map[string]routing.RouteConfig{"without TLS": deliveredRoute(plain.URL, "/", domain.StoredDelivery{HTTP2: true}), "over a node": overNode} {
		m := NewManager(newFakeRoutingStore(route), NewInMemoryConfigCache(), NewInMemoryConfigBus(), nil, nil, nil, nil, ManagerOptions{TunnelDialer: tunnel})
		rec := ask(m, http.MethodPost, "http://app.example.com/")
		if rec.Body.String() != "HTTP/2.0" || rec.Result().Trailer.Get("Grpc-Status") != "0" {
			t.Errorf("%s: %d %s %v", name, rec.Code, rec.Body, rec.Result().Trailer)
		}
	}
}

func TestWebsocketsBypassHTTP2(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, _ *http.Request) {
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\nhello")
	})
	hub := httptest.NewServer(newRuntimeManager(deliveredRoute(app.URL, "/", domain.StoredDelivery{HTTP2: true, Compress: true})).Handler())
	defer hub.Close()
	conn, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(context.Background(), "tcp", strings.TrimPrefix(hub.URL, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, _ = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: app.example.com\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n")
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, nil)
	if err != nil || resp.StatusCode != http.StatusSwitchingProtocols {
		t.Fatalf("%v %v", resp, err)
	}
	said := make([]byte, 5)
	if _, err := io.ReadFull(reader, said); err != nil || string(said) != "hello" {
		t.Fatalf("%q %v", said, err)
	}
}

func TestOwnNameInTheHandshake(t *testing.T) {
	var asked string
	app := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { asked = r.TLS.ServerName }))
	app.StartTLS()
	defer app.Close()
	config := publicRoute(1, "app.example.com", "/", app.URL)
	config.Service.UpstreamServerName, config.Service.UpstreamSkipVerify = "inside.example.net", true
	if rec := ask(newRuntimeManager(config), http.MethodGet, "http://app.example.com/"); rec.Code != http.StatusOK || asked != "inside.example.net" {
		t.Errorf("skipping the check: %d, asked for %q", rec.Code, asked)
	}
	config.Service.UpstreamSkipVerify = false
	m := newRuntimeManager(config)
	if _, err := m.routeFromConfig(config); err != nil {
		t.Fatal(err)
	}
	for _, transport := range m.transports {
		if transport.TLSClientConfig.ServerName != "inside.example.net" {
			t.Errorf("asks for %q", transport.TLSClientConfig.ServerName)
		}
	}
	if len(m.transports) != 1 {
		t.Errorf("%d transports", len(m.transports))
	}
}
