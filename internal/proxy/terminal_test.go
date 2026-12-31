package proxy

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/routing"
	"portlyn/internal/store"
	"portlyn/internal/webterm"
)

const boxHost = "box.other.test"

func terminalRoute(change func(*routing.RouteConfig)) routing.RouteConfig {
	route := routing.RouteConfig{
		ID: "3", ServiceID: 3, ServiceName: "Box", Host: boxHost, Path: "/", TargetURL: "ssh://192.168.1.20:22",
		Service:         domain.Service{ID: 3, Name: "Box", Path: "/", TargetURL: "ssh://192.168.1.20:22"},
		EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModeAuthenticated},
	}
	if change != nil {
		change(&route)
	}
	return route
}

func terminalGate(t *testing.T, change func(*routing.RouteConfig)) *gate {
	t.Helper()
	pages := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "page %s cookie=%q", r.URL.Path, r.Header.Get("Cookie"))
	})
	return terminalGateWith(t, ManagerOptions{EmbeddedAdminUI: pages}, change)
}

func terminalGateWith(t *testing.T, options ManagerOptions, change func(*routing.RouteConfig)) *gate {
	t.Helper()
	return newGate(t, options, terminalRoute(change))
}

func TestTerminalPageIsServedOnTheHostOfTheService(t *testing.T) {
	gate := terminalGate(t, nil)
	_, handover := gate.signIn(t, "lena@example.com", boxHost, "/")
	cookie := hostCookie(t, handover)
	get := func(path string) *httptest.ResponseRecorder {
		return gate.serve(http.MethodGet, "https://"+boxHost+path, asBrowser, cookie)
	}
	if rec := get("/"); rec.Header().Get("Location") != "/terminal/" {
		t.Fatalf("status %d, location %q", rec.Code, rec.Header().Get("Location"))
	}
	for _, path := range []string{"/terminal/", "/_next/static/chunks/a.js"} {
		if rec := get(path); rec.Body.String() != "page "+path+` cookie=""` {
			t.Errorf("%s answered %d %q", path, rec.Code, rec.Body.String())
		}
	}
	if rec := get("/_portlyn/terminal/info"); !strings.Contains(rec.Body.String(), `"kind":"ssh"`) || strings.Contains(rec.Body.String(), "192.168") {
		t.Errorf("info answered %q", rec.Body.String())
	}
	for _, path := range []string{"/users/", "/api/v1/me", "/_portlyn/terminal/connect"} {
		if rec := get(path); rec.Code != http.StatusNotFound {
			t.Errorf("%s answered %d", path, rec.Code)
		}
	}
}

func TestTerminalAlwaysNeedsAnAccount(t *testing.T) {
	settings := map[string]func(*routing.RouteConfig){
		"public": func(r *routing.RouteConfig) { r.EffectivePolicy.AccessMode = domain.AccessModePublic },
		"PIN": func(r *routing.RouteConfig) {
			r.EffectiveMethod = domain.AccessMethodPIN
			r.EffectivePolicy.AccessMode = domain.AccessModePublic
		},
		"rule that skips the sign-in": func(r *routing.RouteConfig) {
			r.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleAllow}}
		},
	}
	for name, change := range settings {
		t.Run(name, func(t *testing.T) {
			gate := terminalGate(t, change)
			for _, path := range []string{"/terminal/", "/_portlyn/terminal/info", "/_portlyn/terminal/connect"} {
				if rec := gate.serve(http.MethodGet, "https://"+boxHost+path, nil); rec.Code != http.StatusUnauthorized {
					t.Errorf("%s answered %d", path, rec.Code)
				}
			}
			preflight := http.Header{"Origin": {"https://a.test"}, "Access-Control-Request-Method": {"GET"}}
			if rec := gate.serve(http.MethodOptions, "https://"+boxHost+"/", preflight); rec.Code != http.StatusUnauthorized {
				t.Errorf("preflight answered %d", rec.Code)
			}
			_, handover := gate.signIn(t, "lena@example.com", boxHost, "/")
			if rec := gate.serve(http.MethodGet, "https://"+boxHost+"/terminal/", nil, hostCookie(t, handover)); rec.Code != http.StatusOK {
				t.Errorf("signed in answered %d", rec.Code)
			}
		})
	}
}

func TestAPITokenDoesNotOpenATerminal(t *testing.T) {
	gate := terminalGate(t, nil)
	tokens := store.NewAPITokenStore(gate.db)
	gate.auth.SetAPITokenStore(tokens)
	prefix, token, hash, err := auth.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	if err := tokens.Create(context.Background(), &domain.APIToken{Name: "ci", Prefix: prefix, TokenHash: hash, Role: domain.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodGet, "https://"+boxHost+"/", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	if _, _, ok := gate.manager.personOf(r); !ok {
		t.Fatal("the token itself does not work")
	}
	_, handover := gate.signIn(t, "lena@example.com", boxHost, "/")
	for name, cookies := range map[string][]*http.Cookie{"alone": nil, "with a session": {hostCookie(t, handover)}} {
		for _, path := range []string{terminalPage, terminalInfoPath, terminalConnPath} {
			if rec := gate.serve(http.MethodGet, "https://"+boxHost+path, r.Header, cookies...); rec.Code != http.StatusUnauthorized {
				t.Errorf("%s: %s answered %d", name, path, rec.Code)
			}
		}
	}
}

func TestTerminalAccessIsCheckedAgain(t *testing.T) {
	ctx := context.Background()
	changes := map[string]func(gate *gate, user *domain.User, session *domain.Session, route *routing.RouteConfig){
		"nothing": func(*gate, *domain.User, *domain.Session, *routing.RouteConfig) {},
		"signed out": func(gate *gate, user *domain.User, session *domain.Session, _ *routing.RouteConfig) {
			_ = gate.auth.RevokeSession(ctx, user.ID, session.ID)
		},
		"turned off": func(gate *gate, user *domain.User, _ *domain.Session, _ *routing.RouteConfig) {
			_ = gate.users.UpdateColumns(ctx, user.ID, map[string]any{"active": false})
			gate.auth.InvalidateUser(user.ID)
		},
		"only for admins now": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedRoles: domain.JSONStringSlice{domain.RoleAdmin}}
		},
		"network blocked": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.BlockCIDRs = []string{"203.0.113.0/24"}
		},
		"refused by a rule": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Sources: []string{"203.0.113.5"}}}
		},
		"refused by a rule against changes": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Methods: []string{http.MethodPost}}}
		},
		"a rule needs the missing country database": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.AccessRules = []domain.AccessRule{{Action: domain.AccessRuleDeny, Sources: []string{"country:FR"}}}
		},
		"outside the hours": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			now := time.Now().UTC()
			route.AccessWindows = []domain.AccessWindow{{StartTime: now.Add(2 * time.Hour).Format("15:04"), EndTime: now.Add(3 * time.Hour).Format("15:04")}}
		},
		"a certificate is needed now": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.EffectiveMethodConfig = domain.JSONObject{domain.ClientCertKey: domain.ClientCertRequired}
		},
		"only for devices now": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.Service.DevicesOnly = true
		},
		"another way to sign in": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.EffectiveMethod = domain.AccessMethodOIDCOnly
		},
		"somebody else is let in now": func(_ *gate, user *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedUsers: domain.JSONUintSlice{user.ID + 1}}
		},
		"named directly": func(_ *gate, user *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.EffectivePolicy = domain.AccessPolicy{AccessMode: domain.AccessModeRestricted, AllowedUsers: domain.JSONUintSlice{user.ID}}
		},
		"another machine": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.Service.TargetURL = "ssh://192.168.1.21:22"
		},
		"paused": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.Paused = true
		},
		"under maintenance": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.Delivery.Maintenance.On = true
		},
		"under maintenance, but from the own network": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.Delivery.Maintenance = domain.Maintenance{On: true, Networks: []string{"203.0.113.0/24"}}
		},
		"one more machine": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.Service.TargetURL = "ssh://192.168.1.21:22"
			route.Service.Targets = []domain.ServiceTarget{{ID: 1, URL: "ssh://192.168.1.21:22"}, {ID: 2, URL: "ssh://192.168.1.20:22"}}
		},
		"service gone": func(_ *gate, _ *domain.User, _ *domain.Session, route *routing.RouteConfig) {
			route.Host = "elsewhere.other.test"
		},
	}
	stays := []string{"nothing", "named directly", "one more machine", "under maintenance, but from the own network"}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			gate := terminalGate(t, nil)
			login, handover := gate.signIn(t, "lena@example.com", boxHost, "/")
			r := httptest.NewRequest(http.MethodGet, "https://"+boxHost+terminalConnPath, nil)
			r.RemoteAddr = "203.0.113.5:12345"
			r.Header.Set("Upgrade", "websocket")
			r.AddCookie(hostCookie(t, handover))
			opened, ok := gate.manager.matchRoute(ctx, boxHost, "/")
			if !ok {
				t.Fatal("no route")
			}
			refused := gate.manager.terminalRefused(r, opened, login.User.ID)
			if refused(ctx, opened.Service) != "" {
				t.Fatal("not allowed before")
			}
			route := terminalRoute(nil)
			change(gate, login.User, login.Session, &route)
			gate.manager.routes = newFakeRoutingStore(route)
			gate.manager.cache = NewInMemoryConfigCache()
			gate.manager.localCache.Purge()
			if got := refused(ctx, opened.Service) == ""; got != slices.Contains(stays, name) {
				t.Fatalf("allowed is %v", got)
			}
		})
	}
}

type crowdSec struct{ down, listed bool }

func (c crowdSec) IsBlocked(net.IP) (bool, string) { return c.listed, "" }
func (c crowdSec) Healthy() bool                   { return !c.down }
func (c crowdSec) Enabled() bool                   { return true }

func TestCrowdSecAndOpenTerminals(t *testing.T) {
	gate := terminalGate(t, nil)
	login, handover := gate.signIn(t, "lena@example.com", boxHost, "/")
	r := httptest.NewRequest(http.MethodGet, "https://"+boxHost+terminalConnPath, nil)
	r.RemoteAddr = "203.0.113.5:12345"
	r.AddCookie(hostCookie(t, handover))
	opened, _ := gate.manager.matchRoute(context.Background(), boxHost, "/")
	refused := gate.manager.terminalRefused(r, opened, login.User.ID)
	gate.manager.limits.Reputation = crowdSec{down: true}
	if refused(context.Background(), opened.Service) != "" {
		t.Fatal("an outage ended the session")
	}
	gate.manager.limits.Reputation = crowdSec{listed: true}
	if refused(context.Background(), opened.Service) == "" {
		t.Fatal("a listed address stays connected")
	}
}

func TestTerminalTargetsRespectTheLimitsOfTheProxy(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	service := domain.Service{ID: 3, TargetURL: "ssh://" + listener.Addr().String()}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	node := uint(7)
	tunnel := fakeNodeTunnel{netip.AddrPortFrom(netip.MustParseAddr("10.42.0.3"), uint16(domain.ServiceTunnelPort(3))).String(): listener.Addr().String()}
	manager := NewManager(newFakeRoutingStore(), nil, nil, nil, nil, nil, nil, ManagerOptions{TunnelDialer: tunnel})
	open, closed := manager.TerminalDialer(false), manager.TerminalDialer(true)

	if conn, _, err := open(ctx, service); err != nil {
		t.Fatal(err)
	} else {
		_ = conn.Close()
	}
	if _, _, err := closed(ctx, service); !errors.Is(err, webterm.Blocked) {
		t.Fatalf("private target: %v", err)
	}
	if _, _, err := open(ctx, domain.Service{TargetURL: "ssh://169.254.169.254"}); !errors.Is(err, webterm.Blocked) {
		t.Fatalf("metadata address: %v", err)
	}
	service.NodeID = &node
	if _, _, err := open(ctx, service); !errors.Is(err, webterm.NodeOffline) {
		t.Fatalf("a node without a tunnel must not lead to the hub's own network: %v", err)
	}
	service.Node = &domain.Node{ID: node, WGTunnelIP: "10.42.0.3"}
	if conn, _, err := closed(ctx, service); err != nil {
		t.Fatal(err)
	} else {
		_ = conn.Close()
	}
}
