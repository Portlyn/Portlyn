package proxy

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"portlyn/internal/accesslog"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

const wikiAgent = "Mozilla/5.0 (iPhone) Safari/604.1"

func (g *gate) share(t *testing.T, link domain.SharedLink) (*domain.SharedLink, string) {
	t.Helper()
	link.ServiceID = 3
	token, err := g.auth.CreateSharedLink(context.Background(), &link)
	if err != nil {
		t.Fatal(err)
	}
	return &link, wiki + "/_portlyn/magic/" + token + "?service=3"
}

func (g *gate) open(t *testing.T, address string) *http.Cookie {
	t.Helper()
	rec := g.serve(http.MethodPost, address, http.Header{"User-Agent": {wikiAgent}})
	if rec.Code != http.StatusSeeOther || len(rec.Result().Cookies()) != 1 {
		t.Fatalf("the link did not open: %d", rec.Code)
	}
	return rec.Result().Cookies()[0]
}

// enter comes back from the page that asked for a PIN or a code.
func (g *gate) enter(t *testing.T, host string, grant auth.RouteGrant) *http.Cookie {
	t.Helper()
	token, err := g.auth.IssueRouteAccessBridgeToken(grant, host, "")
	if err != nil {
		t.Fatal(err)
	}
	cookies := g.serve(http.MethodGet, "https://"+host+"/_portlyn/route-access?token="+token, nil).Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("%d cookies", len(cookies))
	}
	return cookies[0]
}

func (g *gate) visits(t *testing.T) []domain.Visit {
	t.Helper()
	visits, err := g.auth.Visits(context.Background(), 3)
	if err != nil {
		t.Fatal(err)
	}
	return visits
}

func TestEndingALinkThrowsEverybodyOut(t *testing.T) {
	gate := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	soon := time.Now().UTC().Add(10 * time.Minute)
	link, address := gate.share(t, domain.SharedLink{Name: "Party", MaxUses: 2, ExpiresAt: &soon})
	_, other := gate.share(t, domain.SharedLink{Name: "Lena"})

	guests := []*http.Cookie{gate.open(t, address), gate.open(t, address)}
	lena := gate.open(t, other)
	if guests[0].MaxAge > 600 || guests[0].MaxAge < 590 || !guests[0].HttpOnly || !guests[0].Secure {
		t.Fatalf("the cookie does not end with the link: %+v", guests[0])
	}
	if rec := gate.serve(http.MethodPost, address, asBrowser); rec.Code != http.StatusForbidden {
		t.Fatalf("a third person got in with a link for two: %d", rec.Code)
	}
	if rec := gate.serve(http.MethodGet, address, asBrowser, guests[0]); rec.Code != http.StatusSeeOther {
		t.Fatalf("who is in cannot open the link again: %d", rec.Code)
	}
	if visits := gate.visits(t); len(visits) != 3 || visits[0].Method != domain.VisitMethodLink || visits[0].UserAgent != wikiAgent || visits[0].RemoteAddr != "203.0.113.5" {
		t.Fatalf("%+v", visits)
	}

	if _, err := gate.auth.EndSharedLink(context.Background(), 3, link.ID); err != nil {
		t.Fatal(err)
	}
	for _, guest := range guests {
		if rec := gate.serve(http.MethodGet, wiki+"/", nil, guest); rec.Code != http.StatusUnauthorized {
			t.Fatalf("a guest is still in: %d", rec.Code)
		}
	}
	if rec := gate.serve(http.MethodGet, address, asBrowser); rec.Code != http.StatusForbidden {
		t.Fatalf("the ended link still opens: %d", rec.Code)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/", nil, lena); rec.Code != http.StatusOK {
		t.Fatalf("somebody with another link was thrown out: %d", rec.Code)
	}
}

func TestAccessEndsWithTheLink(t *testing.T) {
	gate := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	soon := time.Now().UTC().Add(time.Hour)
	_, address := gate.share(t, domain.SharedLink{ExpiresAt: &soon})
	guest := gate.open(t, address)
	if rec := gate.serve(http.MethodGet, wiki+"/", nil, guest); rec.Code != http.StatusOK {
		t.Fatalf("no access before the end: %d", rec.Code)
	}
	past := time.Now().UTC().Add(-time.Second)
	if err := gate.db.Model(&domain.Visit{}).Where("1 = 1").Update("expires_at", past).Error; err != nil {
		t.Fatal(err)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/", nil, guest); rec.Code != http.StatusUnauthorized {
		t.Fatalf("access goes on after the end: %d", rec.Code)
	}
}

func TestVisitsWithAPINEndOneByOne(t *testing.T) {
	ctx := context.Background()
	hash, err := auth.HashPassword("4711")
	if err != nil {
		t.Fatal(err)
	}
	route := protectedRoute(echo(t))
	route.EffectiveMethod, route.EffectiveMethodConfig = domain.AccessMethodPIN, domain.JSONObject{"pin_hash": hash}
	gate := newGate(t, ManagerOptions{}, route)
	enter := func() *http.Cookie {
		return gate.enter(t, "wiki.other.test", auth.RouteGrant{ServiceID: 3, Method: domain.AccessMethodPIN, PINFingerprint: gate.auth.PINFingerprint(hash)})
	}
	first := enter()
	started := gate.visits(t)[0]
	second := enter()

	seen := func(ago time.Duration) time.Time {
		at := time.Now().UTC().Add(-ago)
		if err := gate.db.Model(&domain.Visit{}).Where("id = ?", started.ID).Update("last_seen_at", at).Error; err != nil {
			t.Fatal(err)
		}
		if rec := gate.serve(http.MethodGet, wiki+"/", nil, first); rec.Code != http.StatusOK {
			t.Fatalf("the PIN did not open the service: %d", rec.Code)
		}
		var visit domain.Visit
		if err := gate.db.First(&visit, "id = ?", started.ID).Error; err != nil {
			t.Fatal(err)
		}
		return visit.LastSeenAt
	}
	if at := seen(30 * time.Second); time.Since(at) < 29*time.Second {
		t.Fatal("last seen is written more than once a minute")
	}
	if at := seen(2 * time.Minute); time.Since(at) > 10*time.Second {
		t.Fatalf("last seen stays at %s", at)
	}

	if _, err := gate.auth.EndVisit(ctx, 3, started.ID); err != nil {
		t.Fatal(err)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/", nil, first); rec.Code != http.StatusUnauthorized {
		t.Fatalf("still in: %d", rec.Code)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/", nil, second); rec.Code != http.StatusOK {
		t.Fatalf("somebody else was thrown out: %d", rec.Code)
	}
}

func TestVisitsWithAnAccountEndTheSession(t *testing.T) {
	gate := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	login, handover := gate.signIn(t, "lena@example.com", "wiki.other.test", "/")
	cookie := hostCookie(t, handover)
	for range 3 {
		if rec := gate.serve(http.MethodGet, wiki+"/", nil, cookie); rec.Code != http.StatusOK {
			t.Fatalf("no access: %d", rec.Code)
		}
	}
	visits := gate.visits(t)
	if len(visits) != 1 || visits[0].Email != "lena@example.com" || visits[0].Method != domain.VisitMethodAccount || *visits[0].SessionID != login.Session.ID {
		t.Fatalf("%+v", visits)
	}
	if _, err := gate.auth.EndVisit(context.Background(), 3, visits[0].ID); err != nil {
		t.Fatal(err)
	}
	if rec := gate.serve(http.MethodGet, wiki+"/", nil, cookie); rec.Code != http.StatusUnauthorized {
		t.Fatalf("still in: %d", rec.Code)
	}
	if visits := gate.visits(t); len(visits) != 0 {
		t.Fatalf("%+v", visits)
	}
}

func TestOpenConnectionsEndWithTheVisit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for {
			if _, err := io.WriteString(w, "tick\n"); err != nil || r.Context().Err() != nil {
				return
			}
			w.(http.Flusher).Flush()
			time.Sleep(5 * time.Millisecond)
		}
	}))
	t.Cleanup(upstream.Close)
	gate := newGate(t, ManagerOptions{}, protectedRoute(upstream.URL))
	link, address := gate.share(t, domain.SharedLink{})
	guest := gate.open(t, address)
	hub := httptest.NewServer(gate.manager.Handler())
	t.Cleanup(hub.Close)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, hub.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "wiki.other.test"
	req.AddCookie(guest)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	stream := bufio.NewReader(resp.Body)
	gate.manager.cutEndedVisits(ctx)
	for range 20 {
		if line, err := stream.ReadString('\n'); err != nil || line != "tick\n" {
			t.Fatalf("cut although the visit goes on: %q, %v", line, err)
		}
	}
	for _, ago := range []time.Duration{30 * time.Second, 2 * time.Minute} {
		if err := gate.db.Model(&domain.Visit{}).Where("1 = 1").Update("last_seen_at", time.Now().UTC().Add(-ago)).Error; err != nil {
			t.Fatal(err)
		}
		gate.manager.cutEndedVisits(ctx)
		if written := time.Since(gate.visits(t)[0].LastSeenAt) < 10*time.Second; written != (ago > store.VisitSeenInterval) {
			t.Fatalf("an open connection last seen %s ago: written %t", ago, written)
		}
	}
	if _, err := gate.auth.EndSharedLink(ctx, 3, link.ID); err != nil {
		t.Fatal(err)
	}
	gate.manager.cutEndedVisits(ctx)
	if _, _ = io.Copy(io.Discard, stream); ctx.Err() != nil {
		t.Fatal("the connection stays open after the end")
	}
	for range 100 {
		if len(gate.manager.visits.ids()) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("a finished request is still tracked")
}

func TestWebSocketsEndWithTheVisit(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		conn, buffered, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\nhello\n")
		_, _ = io.Copy(io.Discard, buffered)
	}))
	t.Cleanup(upstream.Close)
	gate := newGate(t, ManagerOptions{}, protectedRoute(upstream.URL))
	link, address := gate.share(t, domain.SharedLink{})
	guest := gate.open(t, address)
	hub := httptest.NewServer(gate.manager.Handler())
	t.Cleanup(hub.Close)

	conn, err := net.Dial("tcp", hub.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(conn, "GET / HTTP/1.1\r\nHost: wiki.other.test\r\nConnection: Upgrade\r\nUpgrade: websocket\r\nCookie: "+guest.Name+"="+guest.Value+"\r\n\r\n")
	stream := bufio.NewReader(conn)
	for line := ""; line != "hello\n"; {
		if line, err = stream.ReadString('\n'); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := gate.auth.EndSharedLink(context.Background(), 3, link.ID); err != nil {
		t.Fatal(err)
	}
	gate.manager.cutEndedVisits(context.Background())
	if _, err := io.Copy(io.Discard, stream); err != nil {
		t.Fatalf("the WebSocket stays open after the end: %v", err)
	}
}

func TestCookiesOfEarlierVersionsLastUntilTheirEnd(t *testing.T) {
	route := protectedRoute(echo(t))
	route.EffectiveMethod = domain.AccessMethodEmailCode
	gate := newGate(t, ManagerOptions{}, route)
	cookie := func(claims jwt.MapClaims) *http.Cookie {
		claims["service_id"], claims["method"], claims["email"] = 3, domain.AccessMethodEmailCode, "lena@example.com"
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(strings.Repeat("x", 32)))
		if err != nil {
			t.Fatal(err)
		}
		return &http.Cookie{Name: auth.SessionCookieNameForService(3), Value: token}
	}
	for name, tt := range map[string]struct {
		claims jwt.MapClaims
		want   int
	}{
		"1.7.1":         {jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix()}, http.StatusOK},
		"1.7.1 expired": {jwt.MapClaims{"exp": time.Now().Add(-time.Hour).Unix()}, http.StatusUnauthorized},
		"unknown visit": {jwt.MapClaims{"exp": time.Now().Add(time.Hour).Unix(), "visit": "gone"}, http.StatusUnauthorized},
	} {
		if rec := gate.serve(http.MethodGet, wiki+"/", nil, cookie(tt.claims)); rec.Code != tt.want {
			t.Errorf("%s: got %d", name, rec.Code)
		}
	}
}

func TestLinksStayOutOfTheRequestLog(t *testing.T) {
	requests, err := accesslog.New(accesslog.Options{Capacity: 10})
	if err != nil {
		t.Fatal(err)
	}
	gate := newGate(t, ManagerOptions{AccessLog: requests}, protectedRoute(echo(t)))
	_, address := gate.share(t, domain.SharedLink{})
	gate.serve(http.MethodGet, address, asBrowser)
	gate.open(t, address)
	entries := requests.List(accesslog.Filter{}, 10)
	if len(entries) != 2 {
		t.Fatalf("%d requests", len(entries))
	}
	for _, entry := range entries {
		if entry.Path != "/_portlyn/magic/" {
			t.Fatalf("the log shows %q", entry.Path)
		}
	}
}

func TestManyGuestsBehindOneAddress(t *testing.T) {
	gate := newGate(t, ManagerOptions{}, protectedRoute(echo(t)))
	_, address := gate.share(t, domain.SharedLink{})
	for range 200 {
		gate.serve(http.MethodGet, wiki+"/_portlyn/magic/WRONG?service=3", asBrowser)
	}
	const guests = 200
	answers := make(chan int, guests)
	for range guests {
		go func() { answers <- gate.serve(http.MethodPost, address, asBrowser).Code }()
	}
	for range guests {
		if code := <-answers; code != http.StatusSeeOther {
			t.Fatalf("a guest was turned away: %d", code)
		}
	}
}
