package http

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/auth"
	"portlyn/internal/clientcert"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	"portlyn/internal/games/gamestest"
	"portlyn/internal/lockdown"
	"portlyn/internal/portforward"
	"portlyn/internal/store"
)

type gameHub struct {
	*Server
	t     *testing.T
	token string
}

func newGameHub(t *testing.T, names map[string]string, gateway string) *gameHub {
	t.Helper()
	server, cleanup := newIntegrationServer(t, func(cfg *config.Config) { cfg.FrontendBaseURL = "https://hub.example.com" })
	t.Cleanup(cleanup)
	server.playNames.lookup = func(_ context.Context, host string) ([]netip.Addr, error) {
		var out []netip.Addr
		for _, value := range strings.Fields(names[host]) {
			out = append(out, netip.MustParseAddr(value))
		}
		if out == nil {
			return nil, errors.New("no such host")
		}
		return out, nil
	}
	opts := portforward.Options{
		List:       server.portForwards.List,
		Grants:     server.joins.Grants,
		DialLocal:  portforward.LocalDialer(false, nil),
		ListenHost: "127.0.0.1",
	}
	if gateway != "" {
		opts.Gateway = netip.MustParseAddr(gateway)
	}
	ports := portforward.New(opts)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	server.SetPortForwards(ports)
	ports.Start(ctx)
	return &gameHub{server, t, loginAsAdmin(t, server, "owner@example.com", "StrongPass123!")}
}

func (h *gameHub) call(method, path, from string, body, out any) int {
	h.t.Helper()
	raw, _ := json.Marshal(body)
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if from == "" {
		req.Header.Set("Authorization", "Bearer "+h.token)
	} else {
		req.RemoteAddr = netip.AddrPortFrom(netip.MustParseAddr(from), 4000).String()
	}
	csrf := mustIssueCSRFToken(h.t, h.Server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	h.Router().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			h.t.Fatalf("%s %s: %d %q", method, path, rec.Code, rec.Body)
		}
	}
	return rec.Code
}

func (h *gameHub) port(body map[string]any) portForwardResponse {
	h.t.Helper()
	var out portForwardResponse
	body["target_host"] = "127.0.0.1"
	if status := h.call(http.MethodPost, "/port-forwards", "", body, &out); status != http.StatusCreated {
		h.t.Fatalf("port: %d", status)
	}
	return out
}

func (h *gameHub) link(body map[string]any) (joinLinkResponse, string) {
	h.t.Helper()
	var out joinLinkResponse
	if status := h.call(http.MethodPost, "/join-links", "", body, &out); status != http.StatusCreated {
		h.t.Fatalf("link: %d", status)
	}
	token, ok := strings.CutPrefix(out.URL, "https://hub.example.com/join#")
	if !ok || len(token) != 32 {
		h.t.Fatalf("url %q", out.URL)
	}
	return out, token
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port
}

func plays(port int, host string) bool {
	conn, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = conn.Write(gamestest.Hello(host, false))
	got, _ := io.ReadAll(conn)
	return bytes.Contains(got, []byte("says hello"))
}

func TestFriendsJoinByLink(t *testing.T) {
	hub := newGameHub(t, map[string]string{"hub.example.com": "203.0.113.1 2001:db8::1"}, "")
	port := hub.port(map[string]any{
		"name": "Survival", "protocol": "tcp", "listen_port": freeTCPPort(t), "target_port": gamestest.Minecraft(t, "survival", 3), "game": "minecraft-java",
	})
	if port.JoinRequired || port.ProxyProtocolVersion != 2 || !plays(port.ListenPort, "x") {
		t.Fatalf("the port is not open: %+v", port)
	}
	link, token := hub.link(map[string]any{"name": "Friends", "port_forward_ids": []uint{port.ID, port.ID}, "expires_at": time.Now().Add(time.Hour)})
	if !link.Active || len(link.PortForwardIDs) != 1 || plays(port.ListenPort, "x") {
		t.Fatalf("the port stays open: %+v", link)
	}

	var look map[string]any
	if status := hub.call(http.MethodPost, "/join", "127.0.0.1", map[string]any{"token": token}, &look); status != http.StatusOK || look["joined"] != false || look["ports"] != nil || look["key"] != nil {
		t.Fatalf("a look at the link: %d %v", status, look)
	}
	var joined joinResponse
	if status := hub.call(http.MethodPost, "/join", "127.0.0.1", map[string]any{"token": token, "name": "  Tom\u202e  B "}, &joined); status != http.StatusOK {
		t.Fatalf("join: %d", status)
	}
	if !joined.Joined || joined.GuestName != "Tom B" || joined.Key == "" || !joined.IPv4 || joined.IPv6 || joined.MissingIPv4 || len(joined.Ports) != 1 {
		t.Fatalf("joined: %+v", joined)
	}
	got := joined.Ports[0]
	if got.Address != fmt.Sprintf("hub.example.com:%d", port.ListenPort) || got.Refused || got.Status == nil || !got.Status.Online || got.Status.Players != 3 {
		t.Fatalf("port: %+v %+v", got, got.Status)
	}
	if joined.Probe == nil || joined.Probe.URL != fmt.Sprintf("turn:[2001:db8::1]:%d?transport=tcp", port.ListenPort) {
		t.Fatalf("probe: %+v", joined.Probe)
	}
	if !plays(port.ListenPort, "x") {
		t.Fatal("the friend does not get in")
	}

	hub.takeJoinTicket(joined.Probe.Ticket+"x", netip.MustParseAddr("2001:db8:5::1"))
	hub.takeJoinTicket(hub.signJoinTicket(link.ID, 1, time.Now().Add(-time.Second)), netip.MustParseAddr("2001:db8:6::1"))
	hub.takeJoinTicket(joined.Probe.Ticket, netip.MustParseAddr("2001:db8:7:8::1"))
	var links []joinLinkResponse
	hub.call(http.MethodGet, "/join-links", "", nil, &links)
	if len(links) != 1 || links[0].URL != link.URL || len(links[0].Guests) != 1 || !slices.Equal(links[0].Guests[0].Addresses, []string{"127.0.0.1", "2001:db8:7:8::/64"}) {
		t.Fatalf("the owner sees %+v", links)
	}

	guest := fmt.Sprintf("/join-links/%d/guests/%d", link.ID, links[0].Guests[0].ID)
	if status := hub.call(http.MethodPatch, guest, "", map[string]any{"allowed": false}, nil); status != http.StatusOK || plays(port.ListenPort, "x") {
		t.Fatalf("removed: %d", status)
	}
	for name, body := range map[string]map[string]any{
		"same browser": {"token": token, "key": joined.Key},
		"same address": {"token": token, "name": "Other"},
	} {
		if status := hub.call(http.MethodPost, "/join", "127.0.0.1", body, nil); status != http.StatusForbidden {
			t.Errorf("%s comes back after removal: %d", name, status)
		}
	}
	if status := hub.call(http.MethodPatch, guest, "", map[string]any{"allowed": true}, nil); status != http.StatusOK || !plays(port.ListenPort, "x") {
		t.Fatalf("allowed again: %d", status)
	}
	if status := hub.call(http.MethodDelete, fmt.Sprintf("/join-links/%d", link.ID), "", nil, nil); status != http.StatusNoContent || plays(port.ListenPort, "x") {
		t.Fatalf("ended: %d", status)
	}
}

func TestDeadLinksLookLikeUnknownOnes(t *testing.T) {
	hub := newGameHub(t, nil, "")
	port := hub.port(map[string]any{"name": "Game", "protocol": "tcp", "listen_port": freeTCPPort(t)})
	link, token := hub.link(map[string]any{"name": "Friends", "port_forward_ids": []uint{port.ID}})
	past := time.Now().Add(-time.Minute)
	if err := hub.db.Model(&domain.JoinLink{}).Where("id = ?", link.ID).Update("expires_at", past.UTC()).Error; err != nil {
		t.Fatal(err)
	}
	var ended, unknown map[string]any
	first := hub.call(http.MethodPost, "/join", "192.0.2.1", map[string]any{"token": token, "name": "Tom"}, &ended)
	second := hub.call(http.MethodPost, "/join", "192.0.2.1", map[string]any{"token": "guess", "name": "Tom"}, &unknown)
	for _, answer := range []map[string]any{ended, unknown} {
		delete(answer["error"].(map[string]any), "timestamp")
		delete(answer["error"].(map[string]any), "request_id")
	}
	if first != http.StatusNotFound || second != first || fmt.Sprint(ended) != fmt.Sprint(unknown) {
		t.Fatalf("%d %v, %d %v", first, ended, second, unknown)
	}

	for name, body := range map[string]map[string]any{
		"no port":        {"name": "Friends", "port_forward_ids": []uint{}},
		"unknown port":   {"name": "Friends", "port_forward_ids": []uint{99}},
		"already ended":  {"name": "Friends", "port_forward_ids": []uint{port.ID}, "expires_at": past},
		"without a name": {"port_forward_ids": []uint{port.ID}},
	} {
		if status := hub.call(http.MethodPost, "/join-links", "", body, nil); status != http.StatusBadRequest {
			t.Errorf("%s: %d", name, status)
		}
	}
	var changed joinLinkResponse
	if status := hub.call(http.MethodPatch, fmt.Sprintf("/join-links/%d", link.ID), "", map[string]any{"clear_expires_at": true}, &changed); status != http.StatusOK || !changed.Active || changed.ExpiresAt != nil || len(changed.PortForwardIDs) != 1 {
		t.Fatalf("extended: %d %+v", status, changed)
	}
	if status := hub.call(http.MethodPost, "/join", "192.0.2.1", map[string]any{"token": token, "name": "Tom"}, nil); status != http.StatusOK {
		t.Fatalf("join after extending: %d", status)
	}
}

func TestJoinIsLimited(t *testing.T) {
	hub := newGameHub(t, nil, "")
	port := hub.port(map[string]any{"name": "Game", "protocol": "tcp", "listen_port": freeTCPPort(t)})
	_, token := hub.link(map[string]any{"name": "Friends", "port_forward_ids": []uint{port.ID}})
	last := 0
	for i := range joinRequestsPerMinute + 1 {
		last = hub.call(http.MethodPost, "/join", fmt.Sprintf("2001:db8:1:2::%x", i+1), map[string]any{"token": "guess"}, nil)
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("one network may guess on: %d", last)
	}
	crowd := func(addr string) int {
		return hub.call(http.MethodPost, "/join", addr, map[string]any{"token": token, "name": "Bot"}, nil)
	}
	for range 40 {
		last = crowd("198.51.100.1")
	}
	if last != http.StatusConflict {
		t.Fatalf("one address fills the link: %d", last)
	}
	if status := crowd("192.0.2.1"); status != http.StatusOK {
		t.Fatalf("one address keeps the others out: %d", status)
	}
	for i := range 30 {
		last = crowd(fmt.Sprintf("192.0.2.%d", i+2))
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("a link takes everybody at once: %d", last)
	}
}

func TestGuestsBehindTheDockerHostAreNotAllowedAsIt(t *testing.T) {
	hub := newGameHub(t, map[string]string{"hub.example.com": "203.0.113.1 2001:db8::1"}, "172.18.0.1")
	port := hub.port(map[string]any{"name": "Game", "protocol": "udp", "listen_port": freeTCPPort(t), "game": "factorio"})
	_, token := hub.link(map[string]any{"name": "Friends", "port_forward_ids": []uint{port.ID}})
	var joined joinResponse
	hub.call(http.MethodPost, "/join", "172.18.0.1", map[string]any{"token": token, "name": "Tom"}, &joined)
	if !joined.Joined || joined.IPv4 || joined.IPv6 || !joined.MissingIPv4 || joined.Probe == nil || !strings.HasPrefix(joined.Probe.URL, "turn:203.0.113.1:") || !strings.HasSuffix(joined.Probe.URL, "transport=udp") {
		t.Fatalf("joined: %+v %+v", joined, joined.Probe)
	}
	hub.takeJoinTicket(joined.Probe.Ticket, netip.MustParseAddr("172.18.0.1"))
	if grants, _ := hub.joins.Grants(context.Background()); len(grants) != 0 {
		t.Fatalf("the Docker host is allowed: %v", grants)
	}
	hub.takeJoinTicket(joined.Probe.Ticket, netip.MustParseAddr("198.51.100.9"))
	var again joinResponse
	hub.call(http.MethodPost, "/join", "172.18.0.1", map[string]any{"token": token, "key": joined.Key}, &again)
	if !again.IPv4 || again.MissingIPv4 || again.GuestName != "Tom" || again.Key != "" {
		t.Fatalf("after the ticket: %+v", again)
	}
}

func TestPlayAddress(t *testing.T) {
	for name, tc := range map[string]struct {
		names map[string]string
		want  string
	}{
		"wildcard record":      {map[string]string{"hub.example.com": "203.0.113.1", "play.example.com": "203.0.113.1"}, "play.example.com"},
		"play leads elsewhere": {map[string]string{"hub.example.com": "203.0.113.1", "play.example.com": "198.51.100.1"}, "hub.example.com"},
		"behind a proxy":       {map[string]string{"hub.example.com": "198.51.100.1", "vpn.example.com": "203.0.113.1"}, "vpn.example.com"},
		"no answer":            {nil, "hub.example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			hub := newGameHub(t, tc.names, "")
			if err := hub.domains.Create(context.Background(), &domain.Domain{Name: "example.com", Type: "root"}); err != nil {
				t.Fatal(err)
			}
			if tc.names["vpn.example.com"] != "" {
				hub.db.Model(&domain.AppSettings{}).Where("1 = 1").Update("tunnel_server_endpoint", "vpn.example.com:51820")
			}
			port := hub.port(map[string]any{"name": "SSH", "protocol": "tcp", "listen_port": freeTCPPort(t)})
			if want := fmt.Sprintf("%s:%d", tc.want, port.ListenPort); port.Address != want {
				t.Fatalf("got %q, want %q", port.Address, want)
			}
		})
	}
	item := func(game, protocol string, port int, host string) domain.PortForward {
		return domain.PortForward{Protocol: protocol, ListenPort: port, PortCount: 1, GameServer: domain.GameServer{Game: game, Hostname: host}}
	}
	for want, forward := range map[string]domain.PortForward{
		"play.example.com":       item("minecraft-java", "tcp", 25565, ""),
		"play.example.com:25566": item("minecraft-java", "tcp", 25566, ""),
		"mc.example.com":         item("minecraft-java", "tcp", 25565, "mc.example.com"),
		"play.example.com:8211":  item("palworld", "udp", 8211, ""),
		"":                       item("teamspeak", "tcp", 30033, ""),
	} {
		if got := playAddress(forward, "play.example.com"); got != want {
			t.Errorf("%+v: got %q, want %q", forward.GameServer, got, want)
		}
	}
}

func TestGameServerFields(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	token := loginAsAdmin(t, server, "ports@example.com", "StrongPass123!")
	for _, tc := range []struct {
		name, fields string
		status       int
		message      string
	}{
		{"first server", `"listen_port":25565,"game":"minecraft-java","hostname":"A.example.com."`, 201, `"hostname":"a.example.com"`},
		{"second server", `"listen_port":25565,"game":"minecraft-java","hostname":"b.example.com"`, 201, ""},
		{"same name", `"listen_port":25565,"game":"minecraft-java","hostname":"a.example.com"`, 409, "already used"},
		{"no name", `"listen_port":25565,"game":"minecraft-java"`, 409, "host name of their own"},
		{"unknown game", `"listen_port":4000,"game":"pong"`, 400, "not known"},
		{"name for another game", `"listen_port":4000,"game":"terraria","hostname":"t.example.com"`, 400, "minecraft-java"},
		{"name for a range", `"listen_port":4000,"port_count":2,"game":"minecraft-java","hostname":"c.example.com"`, 400, "single tcp port"},
		{"bad name", `"listen_port":4000,"game":"minecraft-java","hostname":"bad name"`, 400, "full name"},
		{"wildcard", `"listen_port":4000,"game":"minecraft-java","hostname":"*.example.com"`, 400, "full name"},
		{"proxy protocol 1", `"listen_port":4000,"proxy_protocol":true,"proxy_protocol_version":1`, 201, `"proxy_protocol_version":1`},
		{"proxy protocol 3", `"listen_port":4001,"proxy_protocol":true,"proxy_protocol_version":3`, 400, "proxy_protocol_version"},
	} {
		var body json.RawMessage
		status := portForwardCall(t, server, token, http.MethodPost, "", `{"name":"game","protocol":"tcp","target_host":"192.168.1.5",`+tc.fields+`}`, &body)
		if status != tc.status || !strings.Contains(string(body), tc.message) {
			t.Errorf("%s: %d %s", tc.name, status, body)
		}
	}
	var games []map[string]any
	if status := portForwardCall(t, server, token, http.MethodGet, "/games", "", &games); status != http.StatusOK || len(games) < 25 {
		t.Fatalf("games: %d, %d", status, len(games))
	}
}

func TestLocalHubLinksToTheVisitedName(t *testing.T) {
	server := &Server{cfg: config.Config{FrontendBaseURL: "http://localhost:8080", TrustedProxyCIDRs: []string{"127.0.0.0/8"}}}
	request := func(from string) *http.Request {
		r := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:18080/", nil)
		r.RemoteAddr = from + ":4000"
		r.Header.Set("X-Forwarded-Host", "hub.lan")
		return r
	}
	if got := server.joinBaseURL(request("127.0.0.1")); got != "http://hub.lan:8080" {
		t.Fatalf("through the proxy: %q", got)
	}
	if got := server.joinBaseURL(request("192.0.2.1")); got != "http://127.0.0.1:18080" {
		t.Fatalf("header of a stranger: %q", got)
	}
}

func TestSavingAPortDoesNotReopenIt(t *testing.T) {
	hub := newGameHub(t, nil, "")
	port := hub.port(map[string]any{"name": "game", "protocol": "tcp", "listen_port": freeTCPPort(t)})
	created := false
	// The owner creates a link while the change of the port is on its way.
	err := hub.db.Callback().Query().After("gorm:query").Register("test:link", func(db *gorm.DB) {
		if !created && db.Statement.Table == "port_forwards" {
			created = true
			db.Session(&gorm.Session{NewDB: true}).Exec("UPDATE port_forwards SET join_required = true WHERE id = ?", port.ID)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var saved portForwardResponse
	path := fmt.Sprintf("/port-forwards/%d", port.ID)
	if status := hub.call(http.MethodPatch, path, "", map[string]any{"name": "other"}, &saved); status != http.StatusOK || !created {
		t.Fatalf("patch: %d", status)
	}
	if !saved.JoinRequired || saved.Name != "other" {
		t.Fatalf("the port is open again: %+v", saved.PortForward)
	}
	if status := hub.call(http.MethodPatch, path, "", map[string]any{"join_required": false}, &saved); status != http.StatusOK || saved.JoinRequired {
		t.Fatalf("the owner cannot open the port: %d", status)
	}
}

func TestJoinLinksDuringALockdown(t *testing.T) {
	hub := newGameHub(t, map[string]string{"hub.example.com": "203.0.113.1 2001:db8::1"}, "")
	lock, err := lockdown.New(context.Background(), store.NewLockdownStore(hub.db), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	hub.SetAccessControl(hub.networks, lock)
	closing := hub.port(map[string]any{"name": "Survival", "protocol": "tcp", "listen_port": freeTCPPort(t), "game": "minecraft-java"})
	staying := hub.port(map[string]any{"name": "Creative", "protocol": "tcp", "listen_port": freeTCPPort(t), "stays_open": true})
	link, token := hub.link(map[string]any{"name": "Friends", "port_forward_ids": []uint{closing.ID}})
	_, both := hub.link(map[string]any{"name": "Everything", "port_forward_ids": []uint{closing.ID, staying.ID}})
	var guest joinResponse
	hub.call(http.MethodPost, "/join", "198.51.100.7", map[string]any{"token": token, "name": "Tom"}, &guest)
	if !guest.Joined || guest.Probe == nil {
		t.Fatalf("before: %+v", guest)
	}

	if status := hub.call(http.MethodPut, "/system/lockdown", "", map[string]any{"active": true}, nil); status != http.StatusOK {
		t.Fatal(status)
	}
	for name, body := range map[string]map[string]any{"a new guest": {"token": token, "name": "Lena"}, "a known guest": {"token": token, "key": guest.Key}} {
		if status := hub.call(http.MethodPost, "/join", "198.51.100.8", body, nil); status != http.StatusForbidden {
			t.Errorf("%s joins: %d", name, status)
		}
	}
	hub.takeJoinTicket(guest.Probe.Ticket, netip.MustParseAddr("2001:db8:7:8::1"))
	if grants, _ := hub.joins.Grants(context.Background()); len(grants) != 1 || grants[0].Network.String() != "198.51.100.7/32" {
		t.Errorf("an address was added: %v", grants)
	}
	var open joinResponse
	if status := hub.call(http.MethodPost, "/join", "198.51.100.8", map[string]any{"token": both, "name": "Lena"}, &open); status != http.StatusOK || len(open.Ports) != 2 {
		t.Fatalf("a link with a port that stays open: %d %+v", status, open)
	}
	for _, port := range open.Ports {
		if port.Paused != (port.Name == closing.Name) {
			t.Errorf("%s: paused %t", port.Name, port.Paused)
		}
	}
	if status := hub.call(http.MethodPost, "/join-links", "", map[string]any{"name": "New", "port_forward_ids": []uint{closing.ID}}, nil); status != http.StatusConflict {
		t.Errorf("a new link: %d", status)
	}
	if status := hub.call(http.MethodDelete, fmt.Sprintf("/join-links/%d", link.ID), "", nil, nil); status != http.StatusNoContent {
		t.Errorf("ending a link: %d", status)
	}
}

func TestGuestsBehindAnUnknownProxyAreNotAllowedAsIt(t *testing.T) {
	hub := newGameHub(t, map[string]string{"hub.example.com": "203.0.113.1"}, "")
	port := hub.port(map[string]any{"name": "Game", "protocol": "udp", "listen_port": freeTCPPort(t), "game": "factorio"})
	_, token := hub.link(map[string]any{"name": "Friends", "port_forward_ids": []uint{port.ID}})
	raw, _ := json.Marshal(map[string]any{"token": token, "name": "Tom"})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/join", bytes.NewReader(raw))
	req.RemoteAddr = "198.51.100.9:4000"
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(clientcert.UnknownClientHeader, "1")
	csrf := mustIssueCSRFToken(t, hub.Server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	hub.Router().ServeHTTP(rec, req)
	if grants, _ := hub.joins.Grants(context.Background()); rec.Code != http.StatusOK || len(grants) != 0 {
		t.Fatalf("got %d, allowed %v", rec.Code, grants)
	}
}
