package proxy

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

func TestStripPortlynCookies(t *testing.T) {
	headers := http.Header{}
	headers.Add("Cookie", "portlyn_session=abc; app_session=keep; portlyn_route_access_4=x")
	headers.Add("Cookie", "Portlyn_Refresh=r; portlyn_csrf=c; theme=dark")

	stripPortlynCookies(headers)

	if got := headers.Values("Cookie"); len(got) != 1 || got[0] != "app_session=keep; theme=dark" {
		t.Fatalf("unexpected cookies after strip: %q", got)
	}
}

func TestStripPortlynCookiesDropsHeaderWhenOnlyPortlynCookies(t *testing.T) {
	headers := http.Header{}
	headers.Set("Cookie", "portlyn_session=abc")

	stripPortlynCookies(headers)

	if _, ok := headers["Cookie"]; ok {
		t.Fatalf("expected cookie header to be removed, got %q", headers.Values("Cookie"))
	}
}

func TestSanitizePortlynIdentityHeadersDropsEverySpelling(t *testing.T) {
	headers := http.Header{}
	headers.Set("X-Portlyn-User-Email", "a@example.com")
	headers["X_portlyn_user_email"] = []string{"admin@example.com"}
	headers["X_Portlyn_User_Role"] = []string{"admin"}
	headers["x-portlyn-anything"] = []string{"1"}
	headers.Set("X-Other", "keep")

	sanitizePortlynIdentityHeaders(headers)

	if len(headers) != 1 || headers.Get("X-Other") != "keep" {
		t.Fatalf("unexpected headers after sanitize: %v", headers)
	}
}

func TestStripPortlynCookiesLeavesForeignCookiesUntouched(t *testing.T) {
	headers := http.Header{}
	headers.Set("Cookie", "a=1;b=2")

	stripPortlynCookies(headers)

	if got := headers.Get("Cookie"); got != "a=1;b=2" {
		t.Fatalf("expected cookie header to stay as sent, got %q", got)
	}
}

func TestAnAppGetsNoTokensAndNoForgedAddresses(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(r.Header)
	})
	route := deliveredRoute(app.URL, "/", domain.StoredDelivery{})
	g := newGate(t, ManagerOptions{}, route)
	_, token, _, err := auth.GenerateAPIToken()
	if err != nil {
		t.Fatal(err)
	}
	basic := func(user, password string) string {
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+password))
	}
	for name, header := range map[string]http.Header{
		"token as password":    {"Authorization": {basic("lena", token)}},
		"token as user":        {"Authorization": {basic(token, "")}},
		"key in the last page": {"Referer": {"https://app.example.com/?portlyn%5Fkey=plyk_12345678_secret"}},
		"forwarded":            {"Forwarded": {"for=198.51.100.9"}},
		"underscores":          {"X_forwarded_for": {"198.51.100.9"}, "X-Forwarded_proto": {"https"}, "X_real_ip": {"198.51.100.9"}},
	} {
		rec := g.serve(http.MethodGet, "http://"+route.Host+"/", header)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", name, rec.Code, rec.Body)
		}
		var got http.Header
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		for sent := range header {
			if value, arrived := got[sent]; arrived {
				t.Errorf("%s: the app got %s: %q", name, sent, value)
			}
		}
	}

	own := basic("lena", "secret")
	rec := g.serve(http.MethodGet, "http://"+route.Host+"/", http.Header{"Authorization": {own}, "Referer": {"https://app.example.com/?a=1"}})
	if body := rec.Body.String(); !strings.Contains(body, own) || !strings.Contains(body, "?a=1") {
		t.Errorf("what belongs to the app is gone: %s", body)
	}
}

func TestAnAppCannotSetCookiesOfPortlyn(t *testing.T) {
	app := startApp(t, func(w http.ResponseWriter, _ *http.Request) {
		for _, line := range []string{
			"portlyn_session=x; Domain=example.com; Path=/", "Portlyn_Csrf=x; Domain=example.com", " portlyn_refresh =x",
			"portlyn_route_access_7=x", "sid=1; Path=/", "portlynish=1",
		} {
			w.Header().Add("Set-Cookie", line)
		}
	})
	route := deliveredRoute(app.URL, "/", domain.StoredDelivery{})
	rec := newGate(t, ManagerOptions{}, route).serve(http.MethodGet, "http://"+route.Host+"/", nil)
	if got := rec.Header().Values("Set-Cookie"); !slices.Equal(got, []string{"sid=1; Path=/", "portlynish=1"}) {
		t.Errorf("%q", got)
	}
}
