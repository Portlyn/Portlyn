package proxy

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"portlyn/internal/locale"
)

func TestRefuseAnswersBrowsersWithAPage(t *testing.T) {
	serve := func(accept string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Accept", accept)
		rec := httptest.NewRecorder()
		refuse(rec, req, http.StatusForbidden, "forbidden", "client ip is blocked", notFromHere(Route{ServiceName: "<b>Photos</b>"}, "203.0.113.5"))
		return rec
	}
	page := serve("text/html,*/*")
	if page.Code != http.StatusForbidden || !strings.Contains(page.Body.String(), "&lt;b&gt;Photos&lt;/b&gt; is not available from here") || !strings.Contains(page.Body.String(), "203.0.113.5") {
		t.Fatalf("unexpected page %d: %s", page.Code, page.Body.String())
	}
	if api := serve("*/*"); api.Code != http.StatusForbidden || !strings.Contains(api.Body.String(), `"code":"forbidden"`) {
		t.Fatalf("unexpected answer for clients %d: %s", api.Code, api.Body.String())
	}
}

func TestClosedPageNamesTheNextOpening(t *testing.T) {
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Skip(err)
	}
	route := Route{ServiceName: "Notes", CompiledWindows: []compiledAccessWindow{{
		Weekdays:     map[time.Weekday]struct{}{time.Monday: {}, time.Friday: {}},
		StartMinutes: 7*60 + 30,
		EndMinutes:   18 * 60,
		Location:     berlin,
	}}}
	cases := map[string]string{
		"2027-01-01T05:00:00Z": "Opens at 07:30 CET",
		"2027-01-01T20:00:00Z": "Opens on Monday at 07:30 CET",
		"2027-01-04T18:00:00Z": "Opens on Friday at 07:30 CET",
	}
	for raw, want := range cases {
		now, _ := time.Parse(time.RFC3339, raw)
		if got := closedPage(route, now).Text.in("en"); got != want {
			t.Errorf("%s: %q, want %q", raw, got, want)
		}
	}
}

func TestPagesSpeakTheLanguageOfTheVisitor(t *testing.T) {
	show := func(language string, page visitorPage) string {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("Accept-Language", language)
		rec := httptest.NewRecorder()
		writeVisitorPage(rec, req, http.StatusForbidden, page)
		return rec.Body.String()
	}
	body := show("de-DE,de;q=0.9", notAnswering(Route{ServiceName: "Fotos"}))
	for _, want := range []string{`<html lang="de">`, "Fotos antwortet nicht", "Erneut versuchen"} {
		if !strings.Contains(body, want) {
			t.Errorf("%q is missing in %s", want, body)
		}
	}
	monday := time.Date(2027, 1, 4, 7, 30, 0, 0, time.UTC)
	for day := range 7 {
		if got := onDay("page.opensOn", monday.AddDate(0, 0, day)).in("pl"); !strings.HasPrefix(got, "Otwarcie w") {
			t.Errorf("no text for this day: %s", got)
		}
	}
}

func TestChosenLanguageIsNoCredential(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Accept-Language", "de")
	req.AddCookie(&http.Cookie{Name: locale.CookieName, Value: "it"})
	stripPortlynCookies(req.Header)
	rec := httptest.NewRecorder()
	writeVisitorPage(rec, req, http.StatusBadGateway, notAnswering(Route{ServiceName: "Foto"}))
	if !strings.Contains(rec.Body.String(), "Foto non risponde") {
		t.Fatal(rec.Body.String())
	}
}
