package proxy

import "net/http"

// withOfflinePage serves the page that browsers keep for the time without a
// connection. frontend/public/sw.js shows it.
func withOfflinePage(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/offline" {
			next.ServeHTTP(w, r)
			return
		}
		writeVisitorPage(w, r, http.StatusOK, visitorPage{Title: say("page.noConnection"), Text: say("page.checkConnection"), Retry: true})
	})
}
