package auth

import (
	"context"
	"net/url"
	"slices"
	"strings"
)

// Branding is the look of the sign-in page for pages that the proxy draws
// itself. Whatever nobody has changed stays empty.
type Branding struct {
	Name       string
	LogoURL    string
	Background string
	Accent     string
	Button     string
	Text       string
	MutedText  string
}

// Colors that were stored as defaults at some point, the dashboard ignores the
// same ones.
var defaultColors = []string{
	"#0a0d14", "#162033", "#111826", "#2f6fed", "#f8fafc", "#94a3b8", "#121316",
	"#0d0e11", "#1f232b", "#181b20", "#654c96", "#f4f7fb", "#9aa3b2",
}

func (s *Service) Branding(ctx context.Context) Branding {
	settings := s.runtimeSettings(ctx)
	color := func(value string) string {
		value = strings.TrimSpace(value)
		if slices.Contains(defaultColors, strings.ToLower(value)) {
			return ""
		}
		return value
	}
	look := Branding{
		Name:       strings.TrimSpace(settings.AuthBrandName),
		LogoURL:    strings.TrimSpace(settings.AuthLogoURL),
		Background: color(settings.AuthBackgroundColor),
		Accent:     color(settings.AuthBackgroundAccent),
		Button:     color(settings.AuthButtonColor),
		Text:       color(settings.AuthTextColor),
		MutedText:  color(settings.AuthMutedTextColor),
	}
	if look.Name == "Portlyn" {
		look.Name = ""
	}
	switch look.LogoURL {
	case "/logo.png", "/logo.svg":
		look.LogoURL = ""
	}
	// Services are on other hosts than the dashboard, which serves the logo.
	if strings.HasPrefix(look.LogoURL, "/") {
		if base, err := url.Parse(s.currentFrontendBaseURL(ctx)); err == nil && base.Host != "" {
			look.LogoURL = base.Scheme + "://" + base.Host + look.LogoURL
		}
	}
	return look
}
