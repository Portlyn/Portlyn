package proxy

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"portlyn/internal/domain"
)

const (
	maxHeaderRules     = 50
	maxHeaderValue     = 4096
	maxAnswerSeconds   = 24 * 60 * 60
	maxUploadMB        = 1 << 20
	maxMaintenanceText = 2000
)

var (
	headerName        = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]{1,128}$")
	headerPlaceholder = regexp.MustCompile(`\{[a-z_]+\}`)
)

// Set by the proxy or the connection itself, a rule would break the request or
// pretend to be somebody else.
var fixedHeaders = []string{
	"connection", "proxy-connection", "keep-alive", "proxy-authenticate", "proxy-authorization",
	"te", "trailer", "transfer-encoding", "upgrade", "content-length",
}

// plainName is how apps see a header that cannot tell dashes from underscores.
func plainName(name string) string {
	return strings.ReplaceAll(strings.ToLower(name), "_", "-")
}

func validateHeaderRules(rules []domain.HeaderRule, request bool) error {
	if len(rules) > maxHeaderRules {
		return fmt.Errorf("at most %d headers are possible", maxHeaderRules)
	}
	seen := map[string]bool{}
	for _, rule := range rules {
		name := plainName(rule.Name)
		switch {
		case !headerName.MatchString(rule.Name):
			return fmt.Errorf("%q is not a header name", rule.Name)
		case strings.HasPrefix(name, "x-portlyn-") || slices.Contains(fixedHeaders, name):
			return fmt.Errorf("%s cannot be changed", rule.Name)
		case name == "host" && (!request || rule.Remove):
			return errors.New("Host can only be set for requests")
		case seen[name]:
			return fmt.Errorf("%s is there twice", rule.Name)
		case rule.Remove:
		case strings.TrimSpace(rule.Value) == "":
			return fmt.Errorf("%s needs a value", rule.Name)
		case len(rule.Value) > maxHeaderValue || !validHeaderValue(rule.Value):
			return fmt.Errorf("the value of %s is not valid", rule.Name)
		}
		for _, used := range headerPlaceholder.FindAllString(rule.Value, -1) {
			if !slices.Contains(domain.HeaderPlaceholders, used) {
				return fmt.Errorf("%s in %s is unknown", used, rule.Name)
			}
		}
		seen[name] = true
	}
	return nil
}

func validHeaderValue(value string) bool {
	return !strings.ContainsFunc(value, func(r rune) bool { return r < ' ' && r != '\t' || r == 0x7f })
}

func validateDelivery(service domain.Service) error {
	settings := service.Delivery
	if err := validateHeaderRules(settings.RequestHeaders, true); err != nil {
		return fmt.Errorf("request headers: %w", err)
	}
	if err := validateHeaderRules(settings.ResponseHeaders, false); err != nil {
		return fmt.Errorf("response headers: %w", err)
	}
	if settings.AnswerSeconds < 0 || settings.AnswerSeconds > maxAnswerSeconds {
		return fmt.Errorf("the time limit must be between 0 and %d seconds", maxAnswerSeconds)
	}
	if settings.UploadMB < 0 || settings.UploadMB > maxUploadMB {
		return fmt.Errorf("the upload limit must be between 0 and %d MB", maxUploadMB)
	}
	if len(settings.Maintenance.Text) > maxMaintenanceText {
		return fmt.Errorf("the maintenance text is longer than %d characters", maxMaintenanceText)
	}
	if _, err := time.LoadLocation(settings.Maintenance.Timezone); err != nil {
		return fmt.Errorf("%q is not a time zone like Europe/Berlin", settings.Maintenance.Timezone)
	}
	if err := checkAddressLists(settings.Maintenance.Networks); err != nil {
		return fmt.Errorf("maintenance networks: %w", err)
	}
	if settings.Redirect != nil && service.NodeID != nil {
		return errors.New("a redirect does not run on a node")
	}
	return nil
}

// expand is false when the value is not known for this visitor. The header is
// left out then, so that an app does not take an empty name for a person.
func (v visitor) expand(text string) (string, bool) {
	for name, value := range map[string]string{"{host}": v.host, "{client_ip}": v.address, "{user_email}": v.email} {
		if value == "" && strings.Contains(text, name) {
			return "", false
		}
	}
	filled := strings.NewReplacer("{host}", v.host, "{client_ip}", v.address, "{user_email}", v.email).Replace(text)
	return filled, filled != "" && validHeaderValue(filled)
}

// dropHeader also removes the spellings that apps cannot tell apart from it.
func dropHeader(headers http.Header, name string) {
	name = plainName(name)
	for present := range headers {
		if plainName(present) == name {
			delete(headers, present)
		}
	}
}

func (d *delivery) changeRequest(req *http.Request) {
	from := visitorOf(req.Context())
	for _, rule := range d.RequestHeaders {
		value, known := from.expand(rule.Value)
		known = known && !rule.Remove
		if plainName(rule.Name) == "host" {
			if known {
				req.Host = value
			}
			continue
		}
		dropHeader(req.Header, rule.Name)
		if known {
			req.Header.Set(rule.Name, value)
		} else if plainName(rule.Name) == "x-forwarded-for" {
			// httputil adds the address again unless it finds this empty entry.
			req.Header["X-Forwarded-For"] = nil
		}
	}
}

func addSecurityHeaders(headers http.Header, https bool) {
	wanted := map[string]string{
		"X-Content-Type-Options": "nosniff",
		"X-Frame-Options":        "SAMEORIGIN",
		"Referrer-Policy":        "strict-origin-when-cross-origin",
	}
	if https {
		wanted["Strict-Transport-Security"] = "max-age=31536000"
	}
	for name, value := range wanted {
		if headers.Get(name) == "" {
			headers.Set(name, value)
		}
	}
}
