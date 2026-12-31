package proxy

import (
	"html/template"
	"net/http"
	"time"

	"portlyn/internal/locale"
)

// visitorPage is what people see in the browser when the proxy answers itself.
type visitorPage struct {
	Title message
	Text  message
	// Retry offers to load the same address again.
	Retry bool
	// Submit is the label of a button that posts to the same address.
	Submit message
}

// message is a text in the language of whoever reads it.
type message func(language string) string

// say names a text in frontend/locales. Values are pairs of a placeholder and its content.
func say(key string, values ...string) message {
	return func(language string) string { return locale.Text(language, key, values...) }
}

// verbatim is the same in every language, like an address.
func verbatim(text string) message {
	return func(string) string { return text }
}

func (m message) in(language string) string {
	if m == nil {
		return ""
	}
	return m(language)
}

const visitorPageStyle = `:root{color-scheme:dark}
body{box-sizing:border-box;display:flex;flex-direction:column;align-items:center;min-height:100vh;margin:0;padding:24px 20px;background:#18181b;color:#f4f4f5;font:14px/20px system-ui,sans-serif}
main{width:100%;max-width:320px;margin:auto}
h1{margin:0;font-size:20px;font-weight:600;line-height:26px;overflow-wrap:anywhere}
p{margin:4px 0 0;color:#a9a9b2;overflow-wrap:anywhere}
a,button{display:block;box-sizing:border-box;width:100%;margin-top:20px;padding:10px;border:0;border-radius:6px;background:#2b2b2f;box-shadow:inset 0 0 0 1px rgb(255 255 255/8%);color:inherit;font:500 14px/20px system-ui,sans-serif;text-align:center;text-decoration:none;cursor:pointer}
button{background:#7a55b3;color:#fff}
a:focus-visible,button:focus-visible{outline:2px solid #a88bdc;outline-offset:2px}`

var visitorPageTemplate = template.Must(template.New("visitor").Parse(`<!doctype html>
<html lang="{{.Language}}">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex">
<title>{{.Title}}</title>
<style>` + visitorPageStyle + `</style>
<main>
<h1>{{.Title}}</h1>
{{with .Text}}<p>{{.}}</p>{{end}}
{{with .Retry}}<a href="">{{.}}</a>{{end}}
{{with .Submit}}<form method="post"><button>{{.}}</button></form>{{end}}
</main>
</html>
`))

func writeVisitorPage(w http.ResponseWriter, r *http.Request, status int, page visitorPage) {
	language := locale.Of(r)
	retry := ""
	if page.Retry {
		retry = locale.Text(language, "action.retry")
	}
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
	w.WriteHeader(status)
	_ = visitorPageTemplate.Execute(w, map[string]string{
		"Language": language,
		"Title":    page.Title.in(language),
		"Text":     page.Text.in(language),
		"Retry":    retry,
		"Submit":   page.Submit.in(language),
	})
}

// refuse answers browsers with a page and everything else with JSON.
func refuse(w http.ResponseWriter, r *http.Request, status int, code, message string, page visitorPage) {
	if !wantsHTML(r) {
		writeProxyError(w, status, code, message)
		return
	}
	writeVisitorPage(w, r, status, page)
}

func notFromHere(route Route, clientIP string) visitorPage {
	return visitorPage{Title: say("page.notFromHere", "service", route.ServiceName), Text: say("page.yourAddress", "ip", clientIP), Retry: true}
}

func notAnswering(route Route) visitorPage {
	return visitorPage{Title: say("page.notAnswering", "service", route.ServiceName), Text: say("page.retryLater"), Retry: true}
}

func notAvailable(route Route) visitorPage {
	return visitorPage{Title: say("page.notAvailable", "service", route.ServiceName), Text: say("page.retryLater"), Retry: true}
}

func closedPage(route Route, now time.Time) visitorPage {
	page := visitorPage{Title: say("page.closed", "service", route.ServiceName), Retry: true}
	if opening, ok := nextOpening(route.CompiledWindows, now); ok {
		if local := now.In(opening.Location()); local.YearDay() != opening.YearDay() || local.Year() != opening.Year() {
			page.Text = opensOn(opening)
		} else {
			page.Text = say("page.opensAt", "time", opening.Format("15:04 MST"))
		}
	}
	return page
}

func opensOn(opening time.Time) message {
	return func(language string) string {
		day := "page.on" + opening.Weekday().String()
		return locale.Text(language, "page.opensOn", "day", locale.Text(language, day), "time", opening.Format("15:04 MST"))
	}
}

// expiredBridge is for people who come back to a sign-in that is over.
func expiredBridge(r *http.Request) visitorPage {
	host := normalizeHost(r.Host)
	return visitorPage{Title: say("page.linkExpired"), Text: say("page.openAgain", "address", host)}
}

// nextOpening returns the earliest start of a window after now.
func nextOpening(windows []compiledAccessWindow, now time.Time) (time.Time, bool) {
	var next time.Time
	for _, window := range windows {
		local := now.In(window.Location)
		for day := range 8 {
			start := time.Date(local.Year(), local.Month(), local.Day()+day, 0, window.StartMinutes, 0, 0, window.Location)
			if _, open := window.Weekdays[start.Weekday()]; len(window.Weekdays) > 0 && !open || !start.After(now) {
				continue
			}
			if next.IsZero() || start.Before(next) {
				next = start
			}
			break
		}
	}
	return next, !next.IsZero()
}
