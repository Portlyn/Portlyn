package http

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"portlyn/internal/domain"
)

type deliveredService struct {
	ID        uint                  `json:"id"`
	TargetURL string                `json:"target_url"`
	Status    string                `json:"service_status"`
	Delivery  domain.StoredDelivery `json:"delivery"`
}

const redirectService = `"name":"old","domain_id":1,"subdomain":"old","path":"/","tls_mode":"offload","access_policy":{"access_mode":"public"}`

func newDeliveryServer(t *testing.T) *geoServer {
	server := newGeoServer(t)
	if status := server.send("POST", "/domains", `{"name":"example.com","type":"root"}`, nil); status != http.StatusCreated {
		t.Fatalf("domain: %d", status)
	}
	return server
}

func (g *geoServer) visit(target string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.RemoteAddr = "203.0.113.7:4711"
	rec := httptest.NewRecorder()
	g.ProxyHandler().ServeHTTP(rec, req)
	return rec
}

func TestDeliverySettingsOfAService(t *testing.T) {
	server := newDeliveryServer(t)
	var item deliveredService
	body := strings.Replace(redirectService, "old", "app", 2)
	if status := server.send("POST", "/services", `{`+body+`,"target_url":"http://192.168.1.5","delivery":{"request_headers":[{"name":"X-Api-Key","value":"s3cret"}],"upload_mb":5}}`, &item); status != http.StatusCreated {
		t.Fatalf("create: %d", status)
	}
	if rule := item.Delivery.RequestHeaders[0]; rule.Value != "" || !rule.Hidden || item.Delivery.UploadMB != 5 {
		t.Fatalf("answered %+v", item.Delivery)
	}
	if status := server.send("PATCH", "/services/1", `{"delivery":{"maintenance":{"on":true,"text":" Back soon "}}}`, &item); status != http.StatusOK || item.Status != "maintenance" || item.Delivery.Maintenance.Text != "Back soon" || item.Delivery.UploadMB != 5 {
		t.Fatalf("maintenance: %d %+v", status, item)
	}
	if problems := server.evaluateServiceStatus(t.Context()); len(problems) != 0 {
		t.Errorf("maintenance counts as a problem: %+v", problems)
	}
	if rec := server.visit("http://app.example.com/"); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "Back soon") {
		t.Fatalf("visitor: %d %s", rec.Code, rec.Body)
	}
	if status := server.send("PATCH", "/services/1", `{"enabled":false,"delivery":{"request_headers":[{"name":"X-Api-Key","hidden":true},{"name":"X-Theme","value":"dark"}]}}`, nil); status != http.StatusOK {
		t.Fatalf("headers: %d", status)
	}
	if rec := server.visit("http://app.example.com/"); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"paused"`) {
		t.Fatalf("paused: %d %s", rec.Code, rec.Body)
	}
	if status := server.send("PUT", "/services", `{`+body+`,"target_url":"http://192.168.1.6"}`, nil); status != http.StatusOK {
		t.Fatalf("upsert: %d", status)
	}
	stored, err := server.services.GetByID(t.Context(), 1)
	if err != nil || len(stored.Delivery.RequestHeaders) != 2 || stored.Delivery.RequestHeaders[0].Value != "s3cret" || !stored.Delivery.Maintenance.On {
		t.Fatalf("stored %+v %v", stored, err)
	}
	for _, sent := range []string{
		`{"delivery":{"request_headers":[{"name":"X-Portlyn-User-Role","value":"admin"}]}}`,
		`{"delivery":{"request_headers":[{"name":"X-Other-Key","hidden":true}]}}`,
		`{"delivery":{"unknown":1}}`,
		`{"delivery":"on"}`,
	} {
		server.refuses("PATCH", "/services/1", sent, http.StatusBadRequest, "validation_error")
	}
	if status := server.send("PATCH", "/services/1", `{"upstream_server_name":"nas.lan"}`, nil); status != http.StatusOK {
		t.Errorf("name in the handshake: %d", status)
	}
	if status := server.send("PATCH", "/services/1", `{"upstream_server_name":""}`, nil); status != http.StatusOK {
		t.Errorf("the name cannot be cleared: %d", status)
	}
}

func TestRedirectService(t *testing.T) {
	server := newDeliveryServer(t)
	var item deliveredService
	if status := server.send("POST", "/services", `{`+redirectService+`,"target_url":"https://new.example.net/docs","delivery":{"redirect":{"keep_path":true}}}`, &item); status != http.StatusCreated || item.Status != "redirect" {
		t.Fatalf("create: %d %+v", status, item)
	}
	if rec := server.visit("http://old.example.com/a?b=1"); rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "https://new.example.net/docs/a?b=1" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Location"))
	}
	server.refuses("PATCH", "/services/1", `{"target_url":"ftp://new.example.net"}`, http.StatusBadRequest, "validation_error")
	server.refuses("PATCH", "/services/1", `{"target_url":"http://169.254.169.254","delivery":{"redirect":null}}`, http.StatusBadRequest, "validation_error")
	if status := server.send("PATCH", "/services/1", `{"target_url":"http://192.168.1.5","delivery":{"redirect":null}}`, &item); status != http.StatusOK || item.Delivery.Redirect != nil {
		t.Fatalf("back to an app: %d %+v", status, item.Delivery)
	}
}

func TestWWWSwitchOfADomain(t *testing.T) {
	server := newDeliveryServer(t)
	if rec := server.visit("http://www.example.com/a"); rec.Code != http.StatusNotFound {
		t.Fatalf("before: %d", rec.Code)
	}
	if status := server.send("PATCH", "/domains/1", `{"www_redirect":"to_bare"}`, nil); status != http.StatusOK {
		t.Fatalf("switch: %d", status)
	}
	if rec := server.visit("http://www.example.com/a?b=1"); rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != "http://example.com/a?b=1" {
		t.Fatalf("%d %q", rec.Code, rec.Header().Get("Location"))
	}
	if status := server.send("PATCH", "/domains/1", `{"www_redirect":""}`, nil); status != http.StatusOK {
		t.Fatalf("switch off: %d", status)
	}
	if rec := server.visit("http://www.example.com/a"); rec.Code != http.StatusNotFound {
		t.Fatalf("after: %d", rec.Code)
	}
	server.refuses("PATCH", "/domains/1", `{"www_redirect":"both"}`, http.StatusBadRequest, "validation_error")
	body := strings.NewReplacer(`"subdomain":"old"`, `"subdomain":"www"`).Replace(redirectService)
	if status := server.send("POST", "/services", `{`+body+`,"target_url":"http://192.168.1.5"}`, nil); status != http.StatusCreated {
		t.Fatalf("service: %d", status)
	}
	server.refuses("PATCH", "/domains/1", `{"www_redirect":"to_bare"}`, http.StatusBadRequest, "validation_error")
}
