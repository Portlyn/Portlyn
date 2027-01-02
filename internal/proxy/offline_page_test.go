package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTheOfflinePageSpeaksTheLanguageOfTheBrowser(t *testing.T) {
	g := newGate(t, ManagerOptions{AdminHost: "portlyn.example.com", EmbeddedAdminUI: http.NotFoundHandler()})
	req := httptest.NewRequest(http.MethodGet, "https://portlyn.example.com/offline", nil)
	req.Header.Set("Accept-Language", "de")
	rec := httptest.NewRecorder()
	g.manager.Handler().ServeHTTP(rec, req)
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, "Keine Verbindung") || !strings.Contains(body, `href=""`) {
		t.Errorf("%d %s", rec.Code, body)
	}
}
