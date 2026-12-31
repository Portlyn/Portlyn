package proxy

import (
	"html/template"
	"net/http"
	"strings"
	"time"
)

// visitorPage is what people see in the browser when the proxy answers itself.
type visitorPage struct {
	Title string
	Text  string
	Note  string
	// Reload loads the page again after so many seconds.
	Reload int
	// Retry offers to load the same address again.
	Retry bool
	// Submit is the label of a button that posts to the same address.
	Submit string
	// Waiting shows that something is going on.
	Waiting bool
}

const visitorPageStyle = `:root{color-scheme:dark}
body{box-sizing:border-box;display:flex;flex-direction:column;align-items:center;min-height:100vh;margin:0;padding:24px 20px;background:#18181b;color:#f4f4f5;font:14px/20px system-ui,sans-serif}
main{width:100%;max-width:320px;margin:auto}
h1{margin:0;font-size:20px;font-weight:600;line-height:26px;overflow-wrap:anywhere}
p{margin:4px 0 0;color:#a9a9b2;overflow-wrap:anywhere;white-space:pre-line}
.brand{display:block;margin:0 0 20px;color:inherit;font-weight:600}
img.brand{max-width:180px;max-height:48px}
a,button{display:block;box-sizing:border-box;width:100%;margin-top:20px;padding:10px;border:0;border-radius:6px;background:#2b2b2f;box-shadow:inset 0 0 0 1px rgb(255 255 255/8%);color:inherit;font:500 14px/20px system-ui,sans-serif;text-align:center;text-decoration:none;cursor:pointer}
button{background:#7a55b3;color:#fff}
.wait{height:4px;margin-top:20px;border-radius:2px;background:linear-gradient(90deg,#2b2b2f 40%,#a88bdc 50%,#2b2b2f 60%) 0 0/300% 100%;animation:wait 1.6s linear infinite}
@keyframes wait{from{background-position:100% 0}to{background-position:0 0}}
@media(prefers-reduced-motion:reduce){.wait{animation:none}}
a:focus-visible,button:focus-visible{outline:2px solid #a88bdc;outline-offset:2px}`

var visitorPageTemplate = template.Must(template.New("visitor").Parse(`<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex">
{{if .Reload}}<meta http-equiv="refresh" content="{{.Reload}}">
{{end}}<title>{{.Title}}</title>
<style>` + visitorPageStyle + `{{.Look.Styles}}</style>
<main>
{{if .Look.Logo}}<img class="brand" src="{{.Look.Logo}}" alt="{{.Look.Name}}">{{else}}{{with .Look.Name}}<p class="brand">{{.}}</p>{{end}}{{end}}
<h1>{{.Title}}</h1>
{{with .Text}}<p>{{.}}</p>{{end}}
{{with .Note}}<p>{{.}}</p>{{end}}
{{if .Waiting}}<div class="wait"></div>{{end}}
{{if .Retry}}<a href="">Try again</a>{{end}}
{{with .Submit}}<form method="post"><button>{{.}}</button></form>{{end}}
</main>
</html>
`))

func writeVisitorPage(w http.ResponseWriter, r *http.Request, status int, page visitorPage) {
	look := lookFor(r)
	if r.Method != http.MethodGet {
		page.Reload = 0
	}
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Content-Security-Policy", strings.TrimSuffix("default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'; img-src "+look.images, "; img-src "))
	w.WriteHeader(status)
	_ = visitorPageTemplate.Execute(w, struct {
		visitorPage
		Look pageLook
	}{page, look})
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
	return visitorPage{Title: route.ServiceName + " is not available from here", Text: "Your address is " + clientIP, Retry: true}
}

func notAnswering(route Route) visitorPage {
	return visitorPage{Title: route.ServiceName + " is not answering", Text: "Try again in a few minutes.", Retry: true}
}

func notAvailable(route Route) visitorPage {
	return visitorPage{Title: route.ServiceName + " is not available right now", Text: "Try again in a few minutes.", Retry: true}
}

func closedPage(route Route, now time.Time) visitorPage {
	page := visitorPage{Title: route.ServiceName + " is closed right now", Retry: true}
	if opening, ok := nextOpening(route.CompiledWindows, now); ok {
		if local := now.In(opening.Location()); local.YearDay() != opening.YearDay() || local.Year() != opening.Year() {
			page.Text = opening.Format("Opens Monday at 15:04 MST")
		} else {
			page.Text = opening.Format("Opens at 15:04 MST")
		}
	}
	return page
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
