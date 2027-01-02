package http

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"golang.zx2c4.com/wireguard/conn"
	"golang.zx2c4.com/wireguard/device"
	"golang.zx2c4.com/wireguard/tun/netstack"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
	"portlyn/internal/tunnel"
	"portlyn/internal/tunneldns"
)

// member creates a person without admin rights and signs them in.
func (h *hubFixture) member(email string) (*domain.User, func(method, path, body string, out any) int) {
	h.t.Helper()
	ctx := context.Background()
	user := &domain.User{Email: email, Role: domain.RoleViewer, Active: true, AuthProvider: domain.AuthProviderLocal}
	if err := h.users.Create(ctx, user); err != nil {
		h.t.Fatal(err)
	}
	login, err := h.auth.CompletePasskeyLogin(ctx, user.ID, auth.RequestMetadata{})
	if err != nil {
		h.t.Fatal(err)
	}
	return user, func(method, path, body string, out any) int {
		admin := h.admin
		defer func() { h.admin = admin }()
		h.admin = login.Token
		return h.call(method, path, body, out)
	}
}

func configValue(config, key string) string {
	for line := range strings.Lines(config) {
		if name, value, ok := strings.Cut(line, " = "); ok && name == key {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

// join sets up a WireGuard device the way an app does with its config. A
// source other than the address in the config is an attempt to pose as somebody.
func (h *hubFixture) join(config, source string) *netstack.Net {
	h.t.Helper()
	if source == "" {
		source = strings.TrimSuffix(configValue(config, "Address"), "/32")
	}
	tun, stack, err := netstack.CreateNetTUN([]netip.Addr{netip.MustParseAddr(source)}, nil, 1380)
	if err != nil {
		h.t.Fatal(err)
	}
	peer := device.NewDevice(tun, conn.NewDefaultBind(), device.NewLogger(device.LogLevelSilent, ""))
	h.t.Cleanup(peer.Close)
	hexKey := func(name string) string {
		raw, err := base64.StdEncoding.DecodeString(configValue(config, name))
		if err != nil {
			h.t.Fatal(err)
		}
		return hex.EncodeToString(raw)
	}
	if err := peer.IpcSet(fmt.Sprintf("private_key=%s\npublic_key=%s\nendpoint=127.0.0.1:%d\nallowed_ip=0.0.0.0/0\n", hexKey("PrivateKey"), hexKey("PublicKey"), h.port)); err != nil {
		h.t.Fatal(err)
	}
	if err := peer.Up(); err != nil {
		h.t.Fatal(err)
	}
	return stack
}

func open(stack *netstack.Net, host string) (int, error) {
	client := &http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return stack.DialContext(ctx, "tcp", "10.42.0.1:80")
		},
	}}
	response, err := client.Get("http://" + host + "/")
	if err != nil {
		return 0, err
	}
	defer func() { _ = response.Body.Close() }()
	return response.StatusCode, nil
}

func TestOwnDeviceOpensServicesThroughTheTunnel(t *testing.T) {
	hub := newHub(t).on()
	ctx := context.Background()
	lena, asLena := hub.member("lena@example.com")
	_, asOtto := hub.member("otto@example.com")

	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "ok") }))
	t.Cleanup(app.Close)
	site := &domain.Domain{Name: "example.test", Type: "root", Provider: "manual"}
	if err := hub.domains.Create(ctx, site); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	service := &domain.Service{Name: "Wiki", DomainID: site.ID, Subdomain: "wiki", Path: "/", TargetURL: app.URL, TLSMode: "offload", AccessMode: domain.AccessModeAuthenticated, Enabled: true, DevicesOnly: true, LastDeployedAt: &now}
	if err := hub.services.Create(ctx, service); err != nil {
		t.Fatal(err)
	}
	hub.proxy = proxy.NewManager(store.NewRoutingStore(hub.db), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(), hub.auth, nil, nil, nil, proxy.ManagerOptions{ServiceDeploymentStore: hub.services})
	names := tunneldns.New(tunneldns.Options{Load: func(context.Context) (tunneldns.Settings, error) {
		return tunneldns.Settings{Enabled: true, Address: netip.MustParseAddr("10.42.0.1"), Names: []string{"wiki.example.test"}}, nil
	}})
	if err := hub.tunnel.Server().Offer(tunnel.HubServices{
		TCP: map[int]func(net.Listener){80: func(l net.Listener) {
			_ = (&http.Server{Handler: proxy.FromTunnel(hub.ProxyHandler(), hub.tunnel.DeviceAt)}).Serve(l)
		}},
		UDP: map[int]func(net.PacketConn){53: names.ServeUDP},
	}); err != nil {
		t.Fatal(err)
	}

	if status := asLena(http.MethodPost, "/me/devices", `{"name":"Phone"}`, nil); status != http.StatusForbidden {
		t.Fatalf("a device was added although nobody allowed it: %d", status)
	}
	if status := hub.call(http.MethodPatch, "/tunnel/settings", `{"devices_per_person":1,"dns_enabled":true}`, nil); status != http.StatusOK {
		t.Fatalf("allow devices: %d", status)
	}
	var phone, tablet, laptop myDeviceConfigResponse
	if status := asLena(http.MethodPost, "/me/devices", `{"name":"Phone"}`, &phone); status != http.StatusCreated {
		t.Fatalf("add device: %d", status)
	}
	if status := asLena(http.MethodPost, "/me/devices", `{"name":"Second"}`, nil); status != http.StatusConflict {
		t.Fatalf("more devices than allowed: %d", status)
	}
	if configValue(phone.ConfigText, "DNS") != "10.42.0.1" || configValue(phone.ConfigText, "AllowedIPs") != "10.42.0.1/32" {
		t.Fatalf("config:\n%s", strings.ReplaceAll(phone.ConfigText, configValue(phone.ConfigText, "PrivateKey"), "key"))
	}
	if status := asOtto(http.MethodPost, "/me/devices", `{"name":"Tablet"}`, &tablet); status != http.StatusCreated {
		t.Fatal(status)
	}
	if status := hub.call(http.MethodPost, "/clients", `{"name":"Laptop"}`, &laptop); status != http.StatusCreated {
		t.Fatal(status)
	}

	var mine myDevicesResponse
	if asLena(http.MethodGet, "/me/devices", "", &mine); mine.Limit != 1 || len(mine.Devices) != 1 || mine.Devices[0].Name != "Phone" {
		t.Fatalf("her devices: %+v", mine)
	}
	path := fmt.Sprintf("/me/devices/%d", mine.Devices[0].ID)
	if asOtto(http.MethodPatch, path, `{"name":"Mine"}`, nil) != http.StatusNotFound || asOtto(http.MethodPost, path+"/rotate", "", nil) != http.StatusNotFound || asOtto(http.MethodDelete, path, "", nil) != http.StatusNotFound {
		t.Fatal("somebody else can change her device")
	}
	if asLena(http.MethodPatch, path, `{"name":"Phone Lena"}`, nil) != http.StatusOK {
		t.Fatal("she cannot rename her device")
	}

	old := phone
	if status := asLena(http.MethodPost, path+"/rotate", "", &phone); status != http.StatusOK || configValue(phone.ConfigText, "Address") != configValue(old.ConfigText, "Address") {
		t.Fatalf("new config: %d", status)
	}
	if status, err := open(hub.join(old.ConfigText, ""), "wiki.example.test"); err == nil {
		t.Errorf("the replaced config still got %d", status)
	}
	onPhone := hub.join(phone.ConfigText, "")
	if status, err := open(onPhone, "wiki.example.test"); err != nil || status != http.StatusOK {
		t.Fatalf("her phone is asked to sign in: %d, %v", status, err)
	}
	if status, _ := open(hub.join(laptop.ConfigText, ""), "wiki.example.test"); status != http.StatusUnauthorized {
		t.Errorf("a device of nobody got %d", status)
	}
	lenasAddress := strings.TrimSuffix(configValue(phone.ConfigText, "Address"), "/32")
	if status, err := open(hub.join(tablet.ConfigText, lenasAddress), "wiki.example.test"); err == nil {
		t.Errorf("another device got %d with the address of her phone", status)
	}
	if status, err := open(hub.join(tablet.ConfigText, ""), "wiki.example.test"); status != http.StatusOK {
		t.Errorf("the same device with its own address got %d, %v", status, err)
	}

	lookup, err := onPhone.DialUDP(nil, &net.UDPAddr{IP: net.IPv4(10, 42, 0, 1), Port: 53})
	if err != nil {
		t.Fatal(err)
	}
	resolver := &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) { return lookup, nil }}
	if found, err := resolver.LookupNetIP(ctx, "ip4", "wiki.example.test."); err != nil || len(found) != 1 || found[0].Unmap().String() != "10.42.0.1" {
		t.Errorf("name leads to %v, %v", found, err)
	}

	account := fmt.Sprintf("/users/%d", lena.ID)
	if status := hub.call(http.MethodPatch, account, `{"active":false}`, nil); status != http.StatusOK {
		t.Fatal(status)
	}
	if status, err := open(onPhone, "wiki.example.test"); err == nil {
		t.Errorf("the device of a deactivated person got %d", status)
	}
	if hub.call(http.MethodPatch, account, `{"active":true}`, nil); hub.call(http.MethodDelete, account, "", nil) != http.StatusNoContent {
		t.Fatal("delete person")
	}
	if left, err := hub.clients.List(ctx); err != nil || len(left) != 2 {
		t.Errorf("devices of a deleted person stay: %d, %v", len(left), err)
	}
}

func TestDeviceOwnerAndPortsAreChecked(t *testing.T) {
	hub := newHub(t).on()
	for _, body := range []string{`{"name":"Phone","user_id":999}`, `{"name":"Phone","ports":"0"}`, `{"name":"Phone","ports":"90-80"}`, `{"name":"Phone","ports":"ssh"}`} {
		if status := hub.call(http.MethodPost, "/clients", body, nil); status != http.StatusBadRequest {
			t.Errorf("%s got %d", body, status)
		}
	}
	lena, _ := hub.member("lena@example.com")
	var created struct {
		Client domain.Client `json:"client"`
	}
	if status := hub.call(http.MethodPost, "/clients", fmt.Sprintf(`{"name":"Phone","user_id":%d,"ports":" 443, 8000-8100 "}`, lena.ID), &created); status != http.StatusCreated || created.Client.Ports != "443,8000-8100" || created.Client.UserID == nil {
		t.Fatalf("%d %+v", status, created.Client)
	}
	path := fmt.Sprintf("/clients/%d", created.Client.ID)
	var updated domain.Client
	if status := hub.call(http.MethodPatch, path, `{"user_id":0,"ports":""}`, &updated); status != http.StatusOK || updated.UserID != nil || updated.Ports != "" {
		t.Fatalf("%d %+v", status, updated)
	}
	if !updated.Outdated || !updated.Enabled {
		t.Errorf("taken away: %+v", updated)
	}
	if status := hub.call(http.MethodPatch, path, `{"enabled":false}`, &updated); status != http.StatusOK || updated.Enabled {
		t.Errorf("blocked: %d %+v", status, updated)
	}
	for _, body := range []string{`{"dns_resolver":"pihole"}`, `{"dns_resolver":"10.42.0.1"}`, `{"devices_per_person":-1}`} {
		if status := hub.call(http.MethodPatch, "/tunnel/settings", body, nil); status < 400 || status >= 500 {
			t.Errorf("%s got %d", body, status)
		}
	}
}
