package http

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"portlyn/internal/acme"
	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/dnscheck"
	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
	"portlyn/internal/store"
)

type outsideNames struct {
	mu      sync.Mutex
	here    map[string]bool
	public  []netip.Addr
	servers []string
}

func (o *outsideNames) Check(_ context.Context, name string) dnscheck.Status {
	o.mu.Lock()
	defer o.mu.Unlock()
	if !o.here[name] {
		return dnscheck.Status{Name: name, State: dnscheck.StateMissing, Addresses: []netip.Addr{}}
	}
	return dnscheck.Status{Name: name, State: dnscheck.StateHere, Addresses: o.public, Reached: true}
}

func (o *outsideNames) CheckAll(ctx context.Context, names []string) []dnscheck.Status {
	var out []dnscheck.Status
	for _, name := range names {
		out = append(out, o.Check(ctx, name))
	}
	return out
}

func (o *outsideNames) Public(context.Context) ([]netip.Addr, bool)  { return o.public, false }
func (o *outsideNames) Reach(context.Context, dnscheck.Status) bool  { return true }
func (o *outsideNames) Forget(...string)                             {}
func (o *outsideNames) NameServers(context.Context, string) []string { return nil }
func (o *outsideNames) Zone(context.Context, string) (string, []string, error) {
	return "example.com", o.servers, nil
}

type outsideProvider struct {
	result  dnsprovider.Result
	pointed []string
	replace bool
	err     error
}

func (o *outsideProvider) Check(context.Context, []string) dnsprovider.Result { return o.result }

func (o *outsideProvider) PointTo(_ context.Context, zone string, names []string, addresses []netip.Addr, replace bool) error {
	if o.err != nil && !replace {
		return o.err
	}
	for _, name := range names {
		for _, address := range addresses {
			o.pointed = append(o.pointed, zone+" "+name+" "+address.String())
		}
	}
	o.replace = replace
	return nil
}

type certificateServer struct {
	*Server
	token    string
	names    *outsideNames
	provider *outsideProvider
	release  chan struct{}
}

func newCertificateServer(t *testing.T, mutate ...func(*config.Config)) *certificateServer {
	t.Helper()
	server, cleanup := newIntegrationServer(t, append(mutate, func(cfg *config.Config) {
		cfg.ACMEEnabled, cfg.ProxyHTTPSAddr = true, ":443"
	})...)
	manager, err := acme.NewManager(server.cfg, server.db, server.certificates, server.domains, server.dnsProviders, nil)
	if err != nil {
		t.Fatal(err)
	}
	out := &certificateServer{
		Server:   server,
		names:    &outsideNames{here: map[string]bool{}, public: []netip.Addr{netip.MustParseAddr("203.0.113.5")}, servers: []string{"ada.ns.cloudflare.com"}},
		provider: &outsideProvider{result: dnsprovider.Result{Status: domain.DNSTestOK, Zones: []string{"example.com"}}},
		release:  make(chan struct{}),
	}
	manager.SetOutside(out.names, func(ctx context.Context, _ *domain.Certificate, _ string, _ bool) error {
		select {
		case <-out.release:
			return errors.New("refused by the test")
		case <-ctx.Done():
			return ctx.Err()
		}
	})
	server.acme = manager
	server.proxy = proxy.NewManager(store.NewRoutingStore(server.db), proxy.NewInMemoryConfigCache(), proxy.NewInMemoryConfigBus(), server.auth, server.audit, server.logger, nil,
		proxy.ManagerOptions{LocalCacheTTL: time.Second, LocalCacheCapacity: 16, ServiceDeploymentStore: server.services})
	server.openDNSProvider = func(string, map[string]string) (dnsClient, error) { return out.provider, nil }
	out.token = loginAsAdmin(t, server, "certificates@example.com", "StrongPass123!")
	t.Cleanup(func() {
		manager.Stop()
		cleanup()
	})
	return out
}

func (s *certificateServer) request(t *testing.T, method, path string, body any) *http.Request {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(method, "/api/v1"+path, bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer "+s.token)
	csrf := mustIssueCSRFToken(t, s.Server)
	request.Header.Set("X-CSRF-Token", csrf)
	request.AddCookie(&http.Cookie{Name: auth.CSRFCookieName, Value: csrf})
	return request
}

func (s *certificateServer) call(t *testing.T, method, path string, body any, want int) map[string]any {
	t.Helper()
	recorder := httptest.NewRecorder()
	s.Router().ServeHTTP(recorder, s.request(t, method, path, body))
	if recorder.Code != want {
		t.Fatalf("%s %s: got %d, want %d: %s", method, path, recorder.Code, want, recorder.Body.String())
	}
	var out map[string]any
	if strings.HasPrefix(strings.TrimSpace(recorder.Body.String()), "[") {
		var list []any
		if err := json.Unmarshal(recorder.Body.Bytes(), &list); err != nil {
			t.Fatal(err)
		}
		return map[string]any{"list": list}
	}
	if recorder.Body.Len() > 0 {
		if err := json.Unmarshal(recorder.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func errorCode(answer map[string]any) string {
	entry, _ := answer["error"].(map[string]any)
	code, _ := entry["code"].(string)
	return code
}

func serviceBody(domainID any, name, subdomain, path string) map[string]any {
	return map[string]any{
		"name": name, "domain_id": domainID, "subdomain": subdomain, "path": path, "target_url": "http://127.0.0.1:1",
		"tls_mode": "offload", "auth_policy": "authenticated", "access_policy": map[string]any{"access_mode": "authenticated"},
	}
}

func (s *certificateServer) stored(t *testing.T) []domain.Certificate {
	t.Helper()
	items, err := s.certificates.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestNewServiceRequestsItsCertificateAtOnce(t *testing.T) {
	server := newCertificateServer(t)
	server.names.here["photos.example.com"] = true
	server.names.here["pictures.example.org"] = true
	base := server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root"}, 201)
	service := server.call(t, "POST", "/services", serviceBody(base["id"], "photos", "photos", "/"), 201)
	if items := server.stored(t); len(items) != 1 || items[0].PrimaryDomain != "photos.example.com" || items[0].Status != domain.CertificateStatusPending {
		t.Fatalf("got %+v", items)
	}

	server.call(t, "PATCH", "/services/"+jsonID(service), map[string]any{"subdomain": "pictures"}, 200)
	server.call(t, "PATCH", "/domains/"+jsonID(base), map[string]any{"name": "example.org"}, 200)
	names := []string{}
	for _, item := range server.stored(t) {
		names = append(names, item.PrimaryDomain)
	}
	if !slices.Contains(names, "pictures.example.com") || !slices.Contains(names, "pictures.example.org") {
		t.Fatalf("a new name got no certificate: %v", names)
	}
}

func jsonID(item map[string]any) string {
	raw, _ := json.Marshal(item["id"])
	return string(raw)
}

func TestRetryAndRenewDoNotWait(t *testing.T) {
	server := newCertificateServer(t)
	server.names.here["example.com"] = true
	server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root", "auto_certificate": false}, 201)
	created := server.call(t, "POST", "/certificates", map[string]any{"names": []string{"example.com"}}, 201)
	if created["status"] != "pending" || created["is_auto_renew"] != true || created["challenge_type"] != "http-01" || created["type"] != "single" {
		t.Fatalf("got %v", created)
	}
	for action, status := range map[string]string{"retry": "pending", "renew": "renewing"} {
		started := time.Now()
		answer := server.call(t, "POST", "/certificates/"+jsonID(created)+"/"+action, nil, 202)
		if answer["status"] != status || time.Since(started) > 2*time.Second {
			t.Errorf("%s: %v after %s", action, answer["status"], time.Since(started))
		}
	}
}

func TestNewCertificateNeedsOnlyNames(t *testing.T) {
	server := newCertificateServer(t)
	server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root", "auto_certificate": false}, 201)
	refused := server.call(t, "POST", "/certificates", map[string]any{"names": []string{"example.net"}}, 400)
	if message := refused["error"].(map[string]any)["message"].(string); !strings.Contains(message, "Add the domain first") {
		t.Errorf("got %q", message)
	}
	server.call(t, "POST", "/certificates", map[string]any{"names": []string{"*.example.com"}}, 400)
	server.call(t, "POST", "/domains", map[string]any{"name": "nas.lan", "type": "root"}, 201)
	server.call(t, "POST", "/certificates", map[string]any{"names": []string{"nas.lan"}}, 400)

	server.call(t, "POST", "/dns-providers", map[string]any{"name": "dns", "type": "cloudflare", "config": map[string]string{"api_token": "x"}}, 201)
	several := server.call(t, "POST", "/certificates", map[string]any{"names": []string{"a.example.com", "b.example.com"}}, 201)
	if several["type"] != "multi_san" || several["challenge_type"] != "dns-01" || several["dns_provider_id"] == nil {
		t.Errorf("got %v", several)
	}
	refused = server.call(t, "POST", "/certificates", map[string]any{"names": []string{}}, 400)
	if message := refused["error"].(map[string]any)["message"].(string); message != "Enter at least one name" {
		t.Errorf("got %q", message)
	}
}

func TestDNSProviderIsCheckedWhenSaved(t *testing.T) {
	server := newCertificateServer(t)
	server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root"}, 201)
	if items := server.stored(t); len(items) != 0 {
		t.Fatalf("a domain without a record got %v", items)
	}
	body := map[string]any{"name": "dns", "type": "cloudflare", "config": map[string]string{"api_token": "s3cret"}}
	created := server.call(t, "POST", "/dns-providers", body, 201)
	if created["last_test_status"] != "ok" || created["last_tested_at"] == nil || !slices.Equal(created["zones"].([]any), []any{"example.com"}) {
		t.Fatalf("got %v", created)
	}
	if items := server.stored(t); len(items) != 1 || items[0].PrimaryDomain != "*.example.com" {
		t.Fatalf("the domain got no certificate of the new provider: %+v", items)
	}
	if code := errorCode(server.call(t, "POST", "/dns-providers", body, 409)); code != "already_exists" {
		t.Errorf("got %s", code)
	}

	server.provider.result = dnsprovider.Result{Status: domain.DNSTestFailed, Error: "It needs the permission Zone, DNS, Edit", Zones: []string{"example.com"}}
	tested := server.call(t, "POST", "/dns-providers/"+jsonID(created)+"/test", nil, 200)
	if tested["status"] != "failed" || !strings.Contains(tested["error"].(string), "Zone, DNS, Edit") {
		t.Errorf("got %v", tested)
	}
	server.call(t, "POST", "/dns-providers", map[string]any{"name": "x", "type": "nobody"}, 400)
	missing := server.call(t, "POST", "/dns-providers", map[string]any{"name": "half", "type": "netcup", "config": map[string]string{"api_key": "x"}}, 400)
	if message := missing["error"].(map[string]any)["message"].(string); !strings.Contains(message, "Customer number") {
		t.Errorf("got %q", message)
	}
}

func TestProviderTypesDescribeTheForm(t *testing.T) {
	server := newCertificateServer(t)
	kinds := server.call(t, "GET", "/dns-providers/types", nil, 200)["list"].([]any)
	if len(kinds) < 12 {
		t.Fatalf("got %d", len(kinds))
	}
	first := kinds[0].(map[string]any)
	if first["type"] != "cloudflare" || first["fields"].([]any)[0].(map[string]any)["key"] != "api_token" {
		t.Errorf("got %v", first)
	}
}

func TestDomainRecords(t *testing.T) {
	server := newCertificateServer(t)
	base := server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root"}, 201)
	server.call(t, "POST", "/domains", map[string]any{"name": "nas.lan", "type": "root"}, 201)
	path := "/domains/" + jsonID(base) + "/dns"

	list := server.call(t, "GET", "/domains/dns", nil, 200)["list"].([]any)
	if len(list) != 1 {
		t.Fatalf("a local name was looked up: %v", list)
	}
	status := list[0].(map[string]any)
	records := status["records"].([]any)
	if status["state"] != "missing" || status["suggested_provider_type"] != "cloudflare" || status["creates_records"] != false || len(records) != 2 {
		t.Fatalf("got %v", status)
	}
	if want := map[string]any{"type": "A", "name": "*.example.com", "value": "203.0.113.5"}; records[1].(map[string]any)["name"] != want["name"] || records[1].(map[string]any)["value"] != want["value"] {
		t.Fatalf("got %v", records)
	}
	if code := errorCode(server.call(t, "POST", path, map[string]any{"names": []string{"example.com"}}, 409)); code != "dns_provider_missing" {
		t.Errorf("got %s", code)
	}

	server.call(t, "POST", "/dns-providers", map[string]any{"name": "dns", "type": "cloudflare", "config": map[string]string{"api_token": "x"}}, 201)
	server.call(t, "POST", path, map[string]any{"names": []string{"example.com", "*.example.com"}}, 204)
	if want := []string{"example.com example.com 203.0.113.5", "example.com *.example.com 203.0.113.5"}; !slices.Equal(server.provider.pointed, want) || server.provider.replace {
		t.Errorf("got %v", server.provider.pointed)
	}
	server.call(t, "POST", path, map[string]any{"names": []string{"example.org"}}, 400)
	server.call(t, "POST", path, map[string]any{"names": []string{"evil-example.com"}}, 400)

	server.provider.err = &dnsprovider.ConflictError{Name: "example.com", Existing: []string{"A 198.51.100.1"}}
	if code := errorCode(server.call(t, "POST", path, map[string]any{"names": []string{"example.com"}}, 409)); code != "record_exists" {
		t.Errorf("got %s", code)
	}
	server.call(t, "POST", path, map[string]any{"names": []string{"example.com"}, "replace": true}, 204)
	server.names.public = nil
	if code := errorCode(server.call(t, "POST", path, map[string]any{"names": []string{"example.com"}}, 409)); code != "public_address_unknown" {
		t.Errorf("got %s", code)
	}
}

func TestLookupBeforeADomainIsAdded(t *testing.T) {
	server := newCertificateServer(t)
	server.names.here["portlyn.example.com"] = true
	found := server.call(t, "GET", "/domains/lookup?name=Portlyn.example.com", nil, 200)
	if found["state"] != "here" || found["public"] != true || found["suggested_provider_type"] != "cloudflare" {
		t.Errorf("got %v", found)
	}
	if local := server.call(t, "GET", "/domains/lookup?name=nas.lan", nil, 200); local["public"] != false {
		t.Errorf("got %v", local)
	}
	server.call(t, "GET", "/domains/lookup?name=nonsense", nil, 400)
	server.call(t, "GET", "/domains/lookup?name=*.example.com", nil, 400)
}

func TestTakenNamesAndRoutesAreRefused(t *testing.T) {
	server := newCertificateServer(t)
	base := server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root"}, 201)
	deeper := server.call(t, "POST", "/domains", map[string]any{"name": "home.example.com", "type": "subdomain"}, 201)
	if code := errorCode(server.call(t, "POST", "/domains", map[string]any{"name": "Example.com", "type": "root"}, 409)); code != "already_exists" {
		t.Errorf("got %s", code)
	}
	server.call(t, "PATCH", "/domains/"+jsonID(deeper), map[string]any{"name": "example.com"}, 409)
	server.call(t, "POST", "/groups", map[string]any{"name": "family"}, 201)
	server.call(t, "POST", "/groups", map[string]any{"name": "family"}, 409)

	first := server.call(t, "POST", "/services", serviceBody(base["id"], "nas", "nas.home", "/"), 201)
	server.call(t, "POST", "/services", serviceBody(base["id"], "other path", "nas.home", "/files/"), 201)
	taken := server.call(t, "POST", "/services", serviceBody(deeper["id"], "nas again", "nas", "/"), 409)
	if message := taken["error"].(map[string]any)["message"].(string); errorCode(taken) != "route_taken" || !strings.Contains(message, "nas already uses nas.home.example.com") {
		t.Errorf("got %v", taken)
	}
	server.call(t, "PATCH", "/services/"+jsonID(first), map[string]any{"path": "/files"}, 409)
	server.call(t, "PATCH", "/services/"+jsonID(first), map[string]any{"name": "renamed"}, 200)
	server.call(t, "PUT", "/services", serviceBody(base["id"], "nas", "nas.home", "/"), 200)
	server.call(t, "PUT", "/services", serviceBody(deeper["id"], "nas", "nas", "/"), 409)
}

func ownPEM(t *testing.T, names ...string) (string, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: names[0]}, DNSNames: names, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})), string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: raw}))
}

func TestPairsFromEarlierVersionsStayEditable(t *testing.T) {
	server := newCertificateServer(t)
	base := server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root"}, 201)
	server.call(t, "POST", "/services", serviceBody(base["id"], "one", "nas", "/"), 201)
	twin := server.call(t, "POST", "/services", serviceBody(base["id"], "two", "other", "/"), 201)
	if err := server.db.Model(&domain.Service{}).Where("name = ?", "two").Update("subdomain", "nas").Error; err != nil {
		t.Fatal(err)
	}
	server.call(t, "PATCH", "/services/"+jsonID(twin), map[string]any{"name": "second", "domain_id": base["id"], "subdomain": "nas", "path": "/"}, 200)
	server.call(t, "PUT", "/services", serviceBody(base["id"], "second", "nas", "/"), 200)
}

func TestOneRouteForManyRequestsAtOnce(t *testing.T) {
	server := newCertificateServer(t)
	base := server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root"}, 201)
	var group sync.WaitGroup
	router := server.Router()
	for i := range 10 {
		request := server.request(t, "POST", "/services", serviceBody(base["id"], fmt.Sprintf("nas %d", i), "nas", "/"))
		group.Go(func() { router.ServeHTTP(httptest.NewRecorder(), request) })
	}
	group.Wait()
	var count int64
	if err := server.db.Model(&domain.Service{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatalf("%d services share a route: %v", count, err)
	}
}

func TestImportReadsTheFile(t *testing.T) {
	server := newCertificateServer(t)
	certPEM, keyPEM := ownPEM(t, "*.home.lan", "home.lan")
	body := map[string]any{"certificate_pem": certPEM, "private_key_pem": keyPEM}
	if code := errorCode(server.call(t, "POST", "/certificates/import", body, 400)); code != "domain_missing" {
		t.Errorf("got %s", code)
	}
	server.call(t, "POST", "/domains", map[string]any{"name": "home.lan", "type": "root"}, 201)
	created := server.call(t, "POST", "/certificates/import", body, 201)
	if created["imported"] != true || created["primary_domain"] != "*.home.lan" || created["is_auto_renew"] != false {
		t.Fatalf("got %v", created)
	}
	if again := server.call(t, "POST", "/certificates/import", body, 200); again["id"] != created["id"] {
		t.Errorf("a second file for the same name added a second entry: %v", again)
	}
	for _, action := range []string{"renew", "retry", "sync-status"} {
		server.call(t, "POST", "/certificates/"+jsonID(created)+"/"+action, nil, 409)
	}
	server.call(t, "PATCH", "/certificates/"+jsonID(created), map[string]any{"is_auto_renew": true}, 409)
	_, otherKey := ownPEM(t, "home.lan")
	refused := server.call(t, "POST", "/certificates/import", map[string]any{"certificate_pem": certPEM, "private_key_pem": otherKey}, 400)
	if message := refused["error"].(map[string]any)["message"].(string); !strings.Contains(message, "does not belong") {
		t.Errorf("got %q", message)
	}
	server.call(t, "DELETE", "/certificates/"+jsonID(created), nil, 204)
}

func TestHTTPSSettings(t *testing.T) {
	on := true
	server := newCertificateServer(t)
	saved := server.call(t, "PATCH", "/settings/https", map[string]any{"redirect_http_to_https": true, "acme_email": "ops@example.com", "public_addresses": []string{"198.51.100.7"}}, 200)
	if saved["redirect_http_to_https"] != true || saved["redirect_http_to_https_fixed"] != false || saved["acme_email"] != "ops@example.com" {
		t.Fatalf("got %v", saved)
	}
	server.call(t, "PATCH", "/settings/https", map[string]any{"acme_email": "nobody"}, 400)
	server.call(t, "PATCH", "/settings/https", map[string]any{"public_addresses": []string{"192.168.1.4"}}, 400)
	server.call(t, "PATCH", "/settings/https", map[string]any{"public_addresses": []string{"example.com"}}, 400)

	fixed := newCertificateServer(t, func(cfg *config.Config) { cfg.RedirectHTTPToHTTPS, cfg.ACMEEmail = &on, "fixed@example.com" })
	if code := errorCode(fixed.call(t, "PATCH", "/settings/https", map[string]any{"redirect_http_to_https": false}, 409)); code != "fixed_by_environment" {
		t.Errorf("got %s", code)
	}
	fixed.call(t, "PATCH", "/settings/https", map[string]any{"acme_email": "other@example.com"}, 409)
	if got := fixed.call(t, "GET", "/settings/https", nil, 200); got["redirect_http_to_https_fixed"] != true || got["acme_email"] != "fixed@example.com" {
		t.Errorf("got %v", got)
	}
	server.call(t, "PATCH", "/settings/https", map[string]any{"public_addresses": []string{"104.16.1.1"}}, 400)
}

func TestCertificatesOfTheHubGoWithTheirDomain(t *testing.T) {
	server := newCertificateServer(t)
	server.names.here["example.com"] = true
	path := "/domains/" + jsonID(server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root", "auto_certificate": false}, 201))
	own := server.call(t, "POST", "/certificates", map[string]any{"names": []string{"example.com"}}, 201)
	imported := func(value bool) {
		if err := server.db.Model(&domain.Certificate{}).Where("id = ?", own["id"]).UpdateColumn("imported", value).Error; err != nil {
			t.Fatal(err)
		}
	}
	imported(true)
	if refused := server.call(t, "DELETE", path, nil, 409); errorCode(refused) != "in_use" || len(server.stored(t)) != 1 {
		t.Fatalf("an uploaded certificate: %v", refused)
	}
	imported(false)
	server.call(t, "DELETE", path, nil, 204)
	if left := server.stored(t); len(left) != 0 {
		t.Fatalf("left: %+v", left)
	}
}

func TestTheDomainOfTheDashboardStays(t *testing.T) {
	server := newCertificateServer(t, func(cfg *config.Config) { cfg.FrontendBaseURL = "https://portlyn.example.com" })
	path := "/domains/" + jsonID(server.call(t, "POST", "/domains", map[string]any{"name": "example.com", "type": "root", "auto_certificate": false}, 201))
	server.call(t, "POST", "/certificates", map[string]any{"names": []string{"portlyn.example.com"}}, 201)
	refused := server.call(t, "DELETE", path, nil, 409)
	if message := refused["error"].(map[string]any)["message"].(string); !strings.Contains(message, "the dashboard") {
		t.Fatalf("got %q", message)
	}
}
