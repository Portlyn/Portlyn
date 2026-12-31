package proxy

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestInstallScriptsComeFromTheAPI(t *testing.T) {
	answer := func(status int) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
	}
	manager := &Manager{adminAPI: answer(http.StatusAccepted), adminUI: answer(http.StatusTeapot)}
	for path, want := range map[string]int{"/install.sh": http.StatusAccepted, "/install.ps1": http.StatusAccepted, "/nodes": http.StatusTeapot} {
		rec := httptest.NewRecorder()
		if !manager.handleAdminHost(rec, httptest.NewRequest(http.MethodGet, path, nil), path) || rec.Code != want {
			t.Errorf("%s: %d", path, rec.Code)
		}
	}
}
