package audit

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/netguard"
)

type WebhookStore interface {
	ActiveByEvent(ctx context.Context, action string) ([]domain.AuditWebhook, error)
	RecordDelivery(ctx context.Context, id uint, at time.Time, status int, message string) error
}

type WebhookDispatcher struct {
	store   WebhookStore
	client  *http.Client
	timeout time.Duration
	pauses  []time.Duration
	// waiting holds the deliveries that will be tried again. During a flood of
	// events for an address that does not answer they would pile up.
	waiting chan struct{}
}

func NewWebhookDispatcher(store WebhookStore, allowPrivateTargets bool) *WebhookDispatcher {
	return &WebhookDispatcher{
		store:   store,
		client:  &http.Client{Timeout: 5 * time.Second, Transport: ssrfGuardedTransport(allowPrivateTargets)},
		timeout: 5 * time.Second,
		pauses:  []time.Duration{10 * time.Second, time.Minute},
		waiting: make(chan struct{}, 100),
	}
}

func ssrfGuardedTransport(allowPrivateTargets bool) *http.Transport {
	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: netguard.DialControl(allowPrivateTargets),
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = dialer.DialContext
	return transport
}

type webhookPayload struct {
	Event        string         `json:"event"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   *uint          `json:"resource_id,omitempty"`
	UserID       *uint          `json:"user_id,omitempty"`
	Timestamp    time.Time      `json:"timestamp"`
	Details      map[string]any `json:"details,omitempty"`
	RequestID    string         `json:"request_id,omitempty"`
	StatusCode   int            `json:"status_code,omitempty"`
	Host         string         `json:"host,omitempty"`
	Path         string         `json:"path,omitempty"`
	Method       string         `json:"method,omitempty"`
	RemoteAddr   string         `json:"remote_addr,omitempty"`
}

func (d *WebhookDispatcher) Dispatch(ctx context.Context, entry domain.AuditLog, details map[string]any) {
	if d == nil || d.store == nil {
		return
	}
	hooks, err := d.store.ActiveByEvent(ctx, entry.Action)
	if err != nil || len(hooks) == 0 {
		return
	}
	payload := webhookPayload{
		Event:        entry.Action,
		Action:       entry.Action,
		ResourceType: entry.ResourceType,
		ResourceID:   entry.ResourceID,
		UserID:       entry.UserID,
		Timestamp:    entry.Timestamp,
		Details:      details,
		RequestID:    entry.RequestID,
		StatusCode:   entry.StatusCode,
		Host:         entry.Host,
		Path:         entry.Path,
		Method:       entry.Method,
		RemoteAddr:   entry.RemoteAddr,
	}
	for _, hook := range hooks {
		go d.fire(hook, payload)
	}
}

func (d *WebhookDispatcher) fire(hook domain.AuditWebhook, payload webhookPayload) {
	body, err := renderWebhookBody(hook.Format, payload)
	if err != nil {
		d.recordResult(hook, 0, err.Error())
		return
	}
	waits := false
	defer func() {
		if waits {
			<-d.waiting
		}
	}()
	// A chat that is down for a minute must not swallow the message that
	// something else is down.
	for attempt := 0; ; attempt++ {
		status, err := d.send(hook, body)
		if err == nil {
			d.recordResult(hook, status, "")
			return
		}
		d.recordResult(hook, status, err.Error())
		final := status >= 400 && status < 500 && status != http.StatusTooManyRequests
		if final || attempt >= len(d.pauses) {
			return
		}
		if !waits {
			select {
			case d.waiting <- struct{}{}:
				waits = true
			default:
				return
			}
		}
		time.Sleep(d.pauses[attempt])
	}
}

func (d *WebhookDispatcher) send(hook domain.AuditWebhook, body []byte) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hook.URL, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", contentTypeFor(hook.Format))
	req.Header.Set("User-Agent", "portlyn-webhook/1")
	if strings.TrimSpace(hook.SecretEncrypted) != "" {
		req.Header.Set("X-Portlyn-Signature", signBody(hook.SecretEncrypted, body))
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return resp.StatusCode, fmt.Errorf("upstream returned %d", resp.StatusCode)
	}
	return resp.StatusCode, nil
}

func (d *WebhookDispatcher) DeliverTest(hook domain.AuditWebhook) (int, error) {
	payload := webhookPayload{
		Event:        "webhook_test",
		Action:       "webhook_test",
		ResourceType: "audit_webhook",
		Timestamp:    time.Now().UTC(),
		Details:      map[string]any{"message": "This is a Portlyn webhook test delivery."},
	}
	body, err := renderWebhookBody(hook.Format, payload)
	if err != nil {
		return 0, err
	}
	return d.send(hook, body)
}

func (d *WebhookDispatcher) recordResult(hook domain.AuditWebhook, status int, errMessage string) {
	_ = d.store.RecordDelivery(context.Background(), hook.ID, time.Now().UTC(), status, errMessage)
}

// message is a sentence for people, if the event brings one.
func (p webhookPayload) message() string {
	text, _ := p.Details["message"].(string)
	return strings.TrimSpace(text)
}

func renderWebhookBody(format string, payload webhookPayload) ([]byte, error) {
	if text := payload.message(); text != "" {
		switch strings.ToLower(strings.TrimSpace(format)) {
		case "slack":
			return json.Marshal(map[string]any{"text": text})
		case "discord":
			return json.Marshal(map[string]any{"username": "portlyn", "content": text})
		case "ntfy":
			return []byte(text), nil
		}
	}
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "slack":
		text := fmt.Sprintf("*%s* (%s)", payload.Event, payload.ResourceType)
		if payload.UserID != nil {
			text += fmt.Sprintf(" (user #%d)", *payload.UserID)
		}
		return json.Marshal(map[string]any{"text": text, "attachments": []map[string]any{{
			"fallback":  text,
			"color":     "warning",
			"timestamp": payload.Timestamp.Unix(),
			"fields": []map[string]any{
				{"title": "Action", "value": payload.Action, "short": true},
				{"title": "Resource", "value": payload.ResourceType, "short": true},
				{"title": "Host", "value": payload.Host, "short": true},
				{"title": "Status", "value": fmt.Sprintf("%d", payload.StatusCode), "short": true},
			},
		}}})
	case "discord":
		title := payload.Event
		desc := fmt.Sprintf("**Resource:** %s\n**Host:** %s\n**Status:** %d", payload.ResourceType, payload.Host, payload.StatusCode)
		return json.Marshal(map[string]any{
			"username": "portlyn",
			"embeds": []map[string]any{{
				"title":       title,
				"description": desc,
				"timestamp":   payload.Timestamp.UTC().Format(time.RFC3339),
			}},
		})
	case "ntfy":
		text := fmt.Sprintf("%s on %s (%s)", payload.Event, payload.Host, payload.ResourceType)
		return []byte(text), nil
	default:
		return json.Marshal(payload)
	}
}

func contentTypeFor(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case "ntfy":
		return "text/plain"
	default:
		return "application/json"
	}
}

func signBody(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
