package acme

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"portlyn/internal/config"
)

func redirectOf(hub *testHub, target, remote string, headers map[string]string) string {
	handler := hub.RedirectHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	request := httptest.NewRequest(http.MethodGet, target, nil)
	request.RemoteAddr = remote
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	return recorder.Header().Get("Location")
}

func (h *testHub) setRedirect(t *testing.T, on bool) {
	t.Helper()
	settings, err := h.settings.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	settings.RedirectHTTPToHTTPS = on
	if err := h.settings.Upsert(context.Background(), settings); err != nil {
		t.Fatal(err)
	}
	h.ReloadSettings()
}

func (h *testHub) storeCertificate(t *testing.T, name string) {
	t.Helper()
	certPEM, keyPEM := mustSelfSignedCertPEM(t, []string{name})
	if err := h.tlsStore.StorePEM(context.Background(), name, "fake", certPEM, keyPEM, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRedirectFollowsTheSetting(t *testing.T) {
	hub := newTestHub(t, func(cfg *config.Config) { cfg.TrustedProxyCIDRs = []string{"127.0.0.1/32"} })
	const page, visitor = "http://photos.example.com:80/a?b=c", "198.51.100.20:4711"

	hub.setRedirect(t, true)
	if got := redirectOf(hub, page, visitor, nil); got != "" {
		t.Errorf("redirected before HTTPS is served: %s", got)
	}
	hub.SetServing()
	hub.ReloadSettings()
	if got := redirectOf(hub, page, visitor, nil); got != "" {
		t.Errorf("redirected without any certificate: %s", got)
	}
	hub.storeCertificate(t, "photos.example.com")
	hub.ReloadSettings()
	if got := redirectOf(hub, page, visitor, nil); got != "https://photos.example.com/a?b=c" {
		t.Errorf("got %q", got)
	}
	secure := map[string]string{"X-Forwarded-Proto": "https"}
	if got := redirectOf(hub, page, "127.0.0.1:4711", secure); got != "" {
		t.Errorf("a proxy that ended the encryption is sent round in circles: %s", got)
	}
	if got := redirectOf(hub, page, visitor, secure); got == "" {
		t.Error("a visitor talked the hub out of the redirect")
	}
	hub.setRedirect(t, false)
	if got := redirectOf(hub, page, visitor, nil); got != "" {
		t.Errorf("still redirected after turning it off: %s", got)
	}
}

func TestTheRedirectLeavesOutHostsWithoutACertificate(t *testing.T) {
	hub := newTestHub(t)
	hub.SetServing()
	hub.storeCertificate(t, "portlyn.example.com")
	if err := hub.settings.SetDashboardTemporaryHost(t.Context(), "203.0.113.9"); err != nil {
		t.Fatal(err)
	}
	hub.setRedirect(t, true)
	for target, redirected := range map[string]bool{
		"http://203.0.113.9:8000/login": false,
		"http://localhost:8000/login":   false,
		"http://203.0.113.10/":          true,
		"http://portlyn.example.com/":   true,
	} {
		hub.ReloadSettings()
		for _, step := range []string{"fresh", "remembered"} {
			if got := redirectOf(hub, target, "198.51.100.20:4711", nil); (got != "") != redirected {
				t.Errorf("%s, %s: %q", target, step, got)
			}
		}
	}
	if err := hub.settings.SetDashboardTemporaryHost(t.Context(), ""); err != nil {
		t.Fatal(err)
	}
	hub.ReloadSettings()
	if got := redirectOf(hub, "http://203.0.113.9/", "198.51.100.20:4711", nil); got == "" {
		t.Error("still open after the address works")
	}
}

func TestEnvironmentFixesTheRedirect(t *testing.T) {
	off := false
	hub := newTestHub(t, func(cfg *config.Config) {
		cfg.RedirectHTTPToHTTPS, cfg.ACMEEmail, cfg.ProxyHTTPSAddr = &off, "ops@example.com", ":8443"
	})
	hub.SetServing()
	hub.storeCertificate(t, "photos.example.com")
	hub.setRedirect(t, true)
	if got := redirectOf(hub, "http://photos.example.com/", "198.51.100.20:4711", nil); got != "" {
		t.Errorf("got %q", got)
	}
	settings, err := hub.HTTPSSettings(context.Background())
	if err != nil || settings.Redirect || !settings.RedirectFixed || settings.Email != "ops@example.com" || !settings.EmailFixed {
		t.Errorf("got %+v %v", settings, err)
	}

	on := true
	hub.cfg.RedirectHTTPToHTTPS = &on
	hub.ReloadSettings()
	if got := redirectOf(hub, "http://[2001:db8::1]/", "198.51.100.20:4711", nil); got != "https://[2001:db8::1]:8443/" {
		t.Errorf("got %q", got)
	}
}
