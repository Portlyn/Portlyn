package proxy

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"portlyn/internal/auth"
)

const (
	lookFreshFor = 10 * time.Second
	// The pages also have to appear while the database does not answer.
	lookPatience = 2 * time.Second
)

// pageLook dresses the pages of the proxy like the sign-in page.
type pageLook struct {
	Name   string
	Logo   template.URL
	Styles template.CSS
	images string
}

type lookSource struct {
	auth  *auth.Service
	mu    sync.Mutex
	look  pageLook
	until time.Time
}

type lookKey struct{}

func (s *lookSource) attach(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), lookKey{}, s))
}

func lookFor(r *http.Request) pageLook {
	source, _ := r.Context().Value(lookKey{}).(*lookSource)
	if source == nil || source.auth == nil {
		return pageLook{}
	}
	source.mu.Lock()
	defer source.mu.Unlock()
	if time.Now().After(source.until) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), lookPatience)
		defer cancel()
		source.look = lookOf(source.auth.Branding(ctx))
		source.until = time.Now().Add(lookFreshFor)
	}
	return source.look
}

var hexColor = regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

func brightness(color string) int {
	digits := strings.TrimPrefix(color, "#")
	if len(digits) == 3 {
		digits = string([]byte{digits[0], digits[0], digits[1], digits[1], digits[2], digits[2]})
	}
	value, _ := strconv.ParseUint(digits, 16, 32)
	return int((value>>16&255)*299+(value>>8&255)*587+(value&255)*114) / 1000
}

func lookOf(brand auth.Branding) pageLook {
	look := pageLook{Name: brand.Name}
	if logo, err := url.Parse(brand.LogoURL); err == nil {
		switch {
		case (logo.Scheme == "https" || logo.Scheme == "http") && logo.Host != "" && !strings.ContainsAny(logo.Host, "; ,'"):
			look.Logo, look.images = template.URL(logo.String()), logo.Scheme+"://"+logo.Host
		case strings.HasPrefix(brand.LogoURL, "data:image/"):
			look.Logo, look.images = template.URL(brand.LogoURL), "data:"
		}
	}
	var styles strings.Builder
	add := func(rule, color string) {
		if hexColor.MatchString(color) {
			styles.WriteString(strings.ReplaceAll(rule, "$", color))
		}
	}
	if hexColor.MatchString(brand.Background) && brightness(brand.Background) > 140 {
		styles.WriteString(":root{color-scheme:light}body{color:#18181b}p{color:#52525b}a{background:#fff;box-shadow:inset 0 0 0 1px rgb(0 0 0/12%)}")
	}
	add("body{background:$}", brand.Background)
	if hexColor.MatchString(brand.Accent) {
		base := "#18181b"
		if hexColor.MatchString(brand.Background) {
			base = brand.Background
		}
		styles.WriteString("body{background:linear-gradient(" + brand.Accent + "," + base + ") " + base + "}")
	}
	add("body{color:$}", brand.Text)
	add("p{color:$}", brand.MutedText)
	add("button{background:$}a:focus-visible,button:focus-visible{outline-color:$}", brand.Button)
	if hexColor.MatchString(brand.Button) && brightness(brand.Button) > 165 {
		styles.WriteString("button{color:#18181b}")
	}
	look.Styles = template.CSS(styles.String())
	return look
}
