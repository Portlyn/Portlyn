package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/games/gamestest"
	"portlyn/internal/lockdown"
	"portlyn/internal/store"
)

type startPageVisitor struct {
	*gameHub
	token string
	user  domain.User
}

func (h *gameHub) person(name string) *startPageVisitor {
	h.t.Helper()
	email := name + "@example.com"
	visitor := &startPageVisitor{gameHub: h, token: loginAsAdmin(h.t, h.Server, email, "StrongPass123!")}
	if err := h.db.Model(&domain.User{}).Where("email = ?", email).Updates(map[string]any{"role": domain.RoleViewer, "display_name": strings.ToUpper(name[:1]) + name[1:]}).Error; err != nil {
		h.t.Fatal(err)
	}
	if err := h.db.Where("email = ?", email).First(&visitor.user).Error; err != nil {
		h.t.Fatal(err)
	}
	return visitor
}

func (v *startPageVisitor) ask(method, path, from string, out any) int {
	v.t.Helper()
	req := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(nil))
	req.Header.Set("Authorization", "Bearer "+v.token)
	req.RemoteAddr = netip.AddrPortFrom(netip.MustParseAddr(from), 4000).String()
	csrf := mustIssueCSRFToken(v.t, v.Server)
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	rec := httptest.NewRecorder()
	v.Router().ServeHTTP(rec, req)
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			v.t.Fatalf("%s %s: %d %q", method, path, rec.Code, rec.Body)
		}
	}
	return rec.Code
}

func (v *startPageVisitor) ports(from string) []myPort {
	v.t.Helper()
	var out struct{ Ports []myPort }
	if status := v.ask(http.MethodGet, "/me/ports", from, &out); status != http.StatusOK {
		v.t.Fatalf("status %d", status)
	}
	return out.Ports
}

func (h *gameHub) patch(path string, body any) {
	h.t.Helper()
	if status := h.call(http.MethodPatch, path, "", body, nil); status != http.StatusOK {
		h.t.Fatalf("%s: %d", path, status)
	}
}

func (h *gameHub) lockdownOn(on bool) {
	h.t.Helper()
	if status := h.call(http.MethodPut, "/system/lockdown", "", map[string]any{"active": on}, nil); status != http.StatusOK {
		h.t.Fatal(status)
	}
}

func (h *gameHub) startPageLinks() []joinLinkResponse {
	h.t.Helper()
	var out []joinLinkResponse
	h.call(http.MethodGet, "/join-links", "", nil, &out)
	return out
}

func TestGameServersOnTheStartPage(t *testing.T) {
	hub := newGameHub(t, map[string]string{"hub.example.com": "203.0.113.1"}, "")
	lena, tom := hub.person("lena"), hub.person("tom")
	group := domain.Group{Name: "Players"}
	if err := hub.db.Create(&group).Error; err != nil {
		t.Fatal(err)
	}
	if err := hub.db.Create(&domain.GroupMembership{GroupID: group.ID, UserID: tom.user.ID}).Error; err != nil {
		t.Fatal(err)
	}
	listen := freeTCPPort(t)
	port := hub.port(map[string]any{"name": "Survival", "protocol": "tcp", "listen_port": listen, "target_port": gamestest.Minecraft(t, "survival", 3), "game": "minecraft-java"})
	path := fmt.Sprintf("/port-forwards/%d", port.ID)

	seen := func() string {
		return fmt.Sprint(len(lena.ports("127.0.0.1")), len(tom.ports("127.0.0.1")))
	}
	if got := seen(); got != "0 0" {
		t.Fatalf("shown without being asked: %s", got)
	}
	for _, step := range []struct {
		body map[string]any
		want string
	}{
		{map[string]any{"start_page": "everyone"}, "1 1"},
		{map[string]any{"start_page": "some"}, "0 0"},
		{map[string]any{"start_page_groups": []uint{group.ID}}, "0 1"},
		{map[string]any{"start_page_users": []uint{lena.user.ID, 999}}, "1 1"},
		{map[string]any{"name": "Survival 2"}, "1 1"},
		{map[string]any{"enabled": false}, "0 0"},
		{map[string]any{"enabled": true, "start_page_groups": []uint{}}, "1 0"},
	} {
		hub.patch(path, step.body)
		if got := seen(); got != step.want {
			t.Errorf("%v: %s, want %s", step.body, got, step.want)
		}
	}
	if status := hub.call(http.MethodPatch, path, "", map[string]any{"start_page": "nobody"}, nil); status != http.StatusBadRequest {
		t.Errorf("unknown mode: %d", status)
	}
	got := lena.ports("127.0.0.1")[0]
	if got.Address != fmt.Sprintf("hub.example.com:%d", listen) || got.Status == nil || got.Status.Players != 3 || got.Join || got.Refused {
		t.Errorf("%+v", got)
	}
	if status := lena.ask(http.MethodPost, fmt.Sprintf("/me/ports/%d/join", port.ID), "127.0.0.1", nil); status != http.StatusNotFound {
		t.Errorf("joining an open port: %d", status)
	}
	if err := hub.users.Delete(t.Context(), lena.user.ID); err != nil {
		t.Fatal(err)
	}
	if item, _ := hub.portForwards.GetByID(t.Context(), port.ID); len(item.StartPageUsers) != 0 {
		t.Errorf("a deleted person is still named: %v", item.StartPageUsers)
	}
}

func TestJoiningFromTheStartPage(t *testing.T) {
	hub := newGameHub(t, map[string]string{"hub.example.com": "203.0.113.1"}, "")
	lena, tom := hub.person("lena"), hub.person("tom")
	listen := freeTCPPort(t)
	port := hub.port(map[string]any{
		"name": "Survival", "protocol": "tcp", "listen_port": listen, "target_port": gamestest.Minecraft(t, "survival", 3), "game": "minecraft-java",
		"join_required": true, "start_page": "some", "start_page_users": []uint{lena.user.ID},
	})
	join := fmt.Sprintf("/me/ports/%d/join", port.ID)

	if status := tom.ask(http.MethodPost, join, "127.0.0.1", nil); status != http.StatusNotFound {
		t.Fatalf("somebody who does not see the port: %d", status)
	}
	if got := lena.ports("127.0.0.1")[0]; !got.Join || got.Refused {
		t.Fatalf("before: %+v", got)
	}
	if plays(listen, "x") {
		t.Fatal("open before anybody joined")
	}
	var view joinResponse
	if status := lena.ask(http.MethodPost, join, "127.0.0.1", &view); status != http.StatusOK || !view.IPv4 || view.Key != "" || view.GuestName != "Lena" {
		t.Fatalf("%d %+v", status, view)
	}
	if got := lena.ports("127.0.0.1")[0]; got.Join || got.Refused || !plays(listen, "x") {
		t.Fatalf("after: %+v", got)
	}
	if status := lena.ask(http.MethodPost, join, "127.0.0.1", nil); status != http.StatusOK {
		t.Fatalf("again: %d", status)
	}
	links := hub.startPageLinks()
	if len(links) != 1 || !links[0].StartPage || links[0].URL != "" || links[0].Name != "Survival" || len(links[0].Guests) != 1 || links[0].Guests[0].Name != "Lena" {
		t.Fatalf("%+v", links)
	}

	// The key of an account is no secret, so a browser must not be able to use it.
	_, token := hub.link(map[string]any{"name": "Friends", "port_forward_ids": []uint{port.ID}})
	var stranger joinResponse
	hub.call(http.MethodPost, "/join", "127.0.0.1", map[string]any{"token": token, "key": domain.AccountGuestKey(lena.user.ID)}, &stranger)
	if stranger.Joined {
		t.Fatal("a browser passed for an account")
	}

	link, guest := fmt.Sprintf("/join-links/%d", links[0].ID), fmt.Sprintf("/join-links/%d/guests/%d", links[0].ID, links[0].Guests[0].ID)
	refused := func(what string) {
		t.Helper()
		if got := lena.ports("127.0.0.1"); len(got) != 1 || got[0].Join || !got[0].Refused {
			t.Errorf("%s: %+v", what, got)
		}
		if status := lena.ask(http.MethodPost, join, "127.0.0.1", nil); status == http.StatusOK || plays(listen, "x") {
			t.Errorf("%s: still in", what)
		}
	}
	hub.patch(guest, map[string]any{"allowed": false})
	refused("removed")
	hub.patch(guest, map[string]any{"allowed": true})
	if !plays(listen, "x") {
		t.Fatal("not let in again")
	}
	hub.db.Model(&domain.JoinLink{}).Where("id = ?", links[0].ID).Update("expires_at", time.Now().Add(-time.Minute))
	hub.syncPorts(t.Context())
	refused("over")
	hub.patch(link, map[string]any{"clear_expires_at": true})
	if !plays(listen, "x") {
		t.Fatal("not open without an end")
	}

	hub.patch(fmt.Sprintf("/port-forwards/%d", port.ID), map[string]any{"start_page": ""})
	if plays(listen, "x") {
		t.Error("in although the port is not on the start page any more")
	}
	hub.patch(fmt.Sprintf("/port-forwards/%d", port.ID), map[string]any{"start_page": "everyone"})
	if !plays(listen, "x") {
		t.Fatal("not open to everyone")
	}
	hub.db.Model(&domain.User{}).Where("id = ?", lena.user.ID).Update("active", false)
	hub.syncPorts(t.Context())
	if plays(listen, "x") {
		t.Error("in with an account that is turned off")
	}
	if status := hub.call(http.MethodDelete, fmt.Sprintf("/port-forwards/%d", port.ID), "", nil, nil); status != http.StatusNoContent {
		t.Fatalf("delete: %d", status)
	}
	var left int64
	hub.db.Model(&domain.JoinLink{}).Where("start_page_port_id IS NOT NULL").Count(&left)
	if left != 0 {
		t.Error("the link outlived its port")
	}
}

func TestJoiningFromTheStartPageTakesTheWholeServer(t *testing.T) {
	hub := newGameHub(t, map[string]string{"hub.example.com": "203.0.113.1"}, "")
	lock, err := lockdown.New(t.Context(), store.NewLockdownStore(hub.db), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	hub.SetAccessControl(hub.networks, lock)
	lena := hub.person("lena")
	add := func(name string, listen int, more map[string]any) uint {
		body := map[string]any{"name": name, "protocol": "tcp", "listen_port": listen, "game": "satisfactory", "join_required": true}
		for key, value := range more {
			body[key] = value
		}
		return hub.port(body).ID
	}
	first := freeTCPPort(t)
	main := add("Factory", first, map[string]any{"start_page": "everyone"})
	side := add("Factory side", freeTCPPort(t), nil)
	add("Open", freeTCPPort(t), map[string]any{"join_required": false})
	other := add("Other game", freeTCPPort(t), map[string]any{"game": "terraria"})

	hub.lockdownOn(true)
	if got := lena.ports("127.0.0.1"); len(got) != 0 {
		t.Errorf("shown during a lockdown: %+v", got)
	}
	join := fmt.Sprintf("/me/ports/%d/join", main)
	if status := lena.ask(http.MethodPost, join, "127.0.0.1", nil); status != http.StatusNotFound {
		t.Errorf("joined during a lockdown: %d", status)
	}
	hub.lockdownOn(false)
	if status := lena.ask(http.MethodPost, join, "127.0.0.1", nil); status != http.StatusOK {
		t.Fatalf("%d", status)
	}
	if got := hub.startPageLinks()[0].PortForwardIDs; fmt.Sprint(got) != fmt.Sprint([]uint{main, side}) {
		t.Errorf("ports %v, without %d", got, other)
	}
}

func TestTheStartPageDoesNotLetInTheDockerHost(t *testing.T) {
	hub := newGameHub(t, map[string]string{"hub.example.com": "203.0.113.1"}, "127.0.0.1")
	lena := hub.person("lena")
	listen := freeTCPPort(t)
	port := hub.port(map[string]any{"name": "Survival", "protocol": "tcp", "listen_port": listen, "target_port": gamestest.Minecraft(t, "survival", 3), "join_required": true, "start_page": "everyone"})
	var view joinResponse
	if status := lena.ask(http.MethodPost, fmt.Sprintf("/me/ports/%d/join", port.ID), "127.0.0.1", &view); status != http.StatusOK || view.IPv4 || view.IPv6 {
		t.Errorf("%d %+v", status, view)
	}
	if plays(listen, "x") {
		t.Error("everybody behind the Docker host is in")
	}
}

func TestAFileLeavesTheStartPageOfAPortAlone(t *testing.T) {
	h := &hub{Server: newSetupTestServer(t), t: t}
	_, login := addUser(t, h.Server, "root@example.com", domain.RoleAdmin)
	h.want(http.StatusCreated, http.MethodPost, "/port-forwards", map[string]any{"name": "Survival", "protocol": "tcp", "listen_port": 25565, "target_host": "10.0.0.5", "join_required": true, "start_page": "everyone"}, login.Token, nil)
	exported, err := h.ExportSetup(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	applySetup(t, h.Server, strings.ReplaceAll(string(exported), "10.0.0.5", "10.0.0.6"), SetupOptions{File: "portlyn.yaml"})
	item, err := h.portForwards.GetByID(t.Context(), 1)
	if err != nil || item.TargetHost != "10.0.0.6" || !item.JoinRequired || item.StartPage.StartPage != domain.StartPageEveryone {
		t.Errorf("%+v %v", item, err)
	}
}
