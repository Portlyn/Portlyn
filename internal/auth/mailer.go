package auth

import (
	"context"
	"fmt"
	"html/template"
	"strings"
	"time"

	"portlyn/internal/locale"
	"portlyn/internal/mail"
)

func (s *Service) canSendCodes(ctx context.Context) bool {
	return s.currentSMTPConfig(ctx).Enabled || s.currentOTPConfig(ctx).ResponseIncludesCode
}

func (s *Service) sendOTPEmail(ctx context.Context, language, email, code string, expiresAt time.Time, routeAccess bool) error {
	cfg := s.currentSMTPConfig(ctx)
	includeCode := s.currentOTPConfig(ctx).ResponseIncludesCode
	if !cfg.Enabled {
		if includeCode {
			return nil
		}
		return ErrSMTPNotConfigured
	}

	if !locale.Known(language) {
		language = locale.Fallback
	}
	subject := locale.Text(language, "mail.signInCode")
	if routeAccess {
		subject = locale.Text(language, "mail.accessCode")
	}
	message := locale.Text(language, "mail.validUntil", "time", expiresAt.UTC().Format("15:04"))
	textBody := emailText(subject, message, code)
	htmlBody := emailHTMLIn(language, subject, message, code)

	if err := mail.Send(cfg, []string{strings.ToLower(strings.TrimSpace(email))}, subject, textBody, htmlBody); err != nil {
		return fmt.Errorf("%w: %v", ErrSMTPDeliveryFailed, err)
	}
	return nil
}

func (s *Service) SendTestEmail(ctx context.Context, email string) error {
	cfg := s.currentSMTPConfig(ctx)
	if !cfg.Enabled {
		return ErrSMTPNotConfigured
	}
	if err := mail.Send(cfg, []string{strings.ToLower(strings.TrimSpace(email))}, "Portlyn can send emails", emailText("Portlyn can send emails", "This is a test message.", ""), emailHTML("Portlyn can send emails", "This is a test message.", "")); err != nil {
		return fmt.Errorf("%w: %v", ErrSMTPDeliveryFailed, err)
	}
	return nil
}

// SendMessage delivers a plain message, such as an outage, to several people.
func (s *Service) SendMessage(ctx context.Context, to []string, subject, message string) error {
	cfg := s.currentSMTPConfig(ctx)
	if !cfg.Enabled {
		return ErrSMTPNotConfigured
	}
	if err := mail.Send(cfg, to, subject, emailText(subject, message, ""), emailHTML(subject, message, "")); err != nil {
		return fmt.Errorf("%w: %v", ErrSMTPDeliveryFailed, err)
	}
	return nil
}

// CanSendMail tells whether an email server is set up.
func (s *Service) CanSendMail(ctx context.Context) bool {
	cfg := s.currentSMTPConfig(ctx)
	return cfg.Enabled && strings.TrimSpace(cfg.Host) != "" && strings.TrimSpace(cfg.FromEmail) != ""
}

func emailText(title, message, code string) string {
	parts := []string{title, message}
	if code != "" {
		parts = []string{title, code, message}
	}
	return strings.Join(parts, "\r\n\r\n") + "\r\n"
}

var emailTemplate = template.Must(template.New("email").Parse(`<!doctype html>
<html lang="{{.Language}}">
<body style="margin:0;padding:32px 20px;background:#ffffff;color:#18181b;font:15px/22px system-ui,-apple-system,'Segoe UI',Arial,sans-serif">
<div style="max-width:480px;margin:0 auto">
<h1 style="margin:0 0 12px;font-size:19px;line-height:26px;font-weight:600">{{.Title}}</h1>
{{with .Code}}<p style="margin:0 0 16px;font:600 28px/36px ui-monospace,Consolas,monospace;letter-spacing:4px">{{.}}</p>{{end}}
{{with .Link}}<p style="margin:0 0 16px"><a href="{{.}}" style="color:#1d4ed8;font-weight:600">{{$.LinkLabel}}</a></p>{{end}}
{{range .Lines}}<p style="margin:0 0 8px;color:#52525b">{{.}}</p>
{{end}}</div>
</body>
</html>
`))

func emailHTML(title, message, code string) string {
	return emailHTMLIn(locale.Fallback, title, message, code)
}

func emailHTMLIn(language, title, message, code string) string {
	var out strings.Builder
	_ = emailTemplate.Execute(&out, map[string]any{"Language": language, "Title": title, "Code": code, "Lines": strings.Split(message, "\n")})
	return out.String()
}
