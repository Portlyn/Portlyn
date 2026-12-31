package http

import (
	"bytes"
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"net/url"
	"strings"

	"portlyn/internal/domain"
	"portlyn/internal/proxy"
)

// applyTarget takes over a new target and the sent delivery settings, and leaves
// the settings that were not sent as they are.
func applyTarget(item *domain.Service, target *string, sent json.RawMessage) error {
	if target == nil && len(sent) == 0 && item.ID != 0 {
		return nil
	}
	if target != nil {
		item.TargetURL = *target
	}
	if len(sent) > 0 {
		before := item.Delivery
		next := before
		next.RequestHeaders, next.ResponseHeaders, next.Maintenance.Networks = nil, nil, nil
		if before.Redirect != nil {
			copied := *before.Redirect
			next.Redirect = &copied
		}
		decoder := json.NewDecoder(bytes.NewReader(sent))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode((*domain.StoredDelivery)(&next)); err != nil {
			return fmt.Errorf("delivery: %w", err)
		}
		if next.RequestHeaders == nil {
			next.RequestHeaders = before.RequestHeaders
		}
		if next.ResponseHeaders == nil {
			next.ResponseHeaders = before.ResponseHeaders
		}
		if next.Maintenance.Networks == nil {
			next.Maintenance.Networks = before.Maintenance.Networks
		}
		next.Maintenance.Text = strings.TrimSpace(next.Maintenance.Text)
		next.Maintenance.Networks = normalizeStringList(next.Maintenance.Networks)
		next.KeepSecrets(before)
		item.Delivery = next
	}
	if item.Delivery.Redirect == nil {
		return validateServiceTargetURL(item.TargetURL)
	}
	// Nobody but the browser connects to this address.
	to, err := url.Parse(strings.TrimSpace(item.TargetURL))
	if err != nil || to.Hostname() == "" || to.User != nil || (to.Scheme != "http" && to.Scheme != "https") {
		return fmt.Errorf("a redirect needs an address such as https://example.com")
	}
	return nil
}

// restingStatus is set for services that have no target to check right now.
func restingStatus(item domain.Service) string {
	switch {
	case !item.Enabled:
		return "paused"
	case item.Delivery.Maintenance.On:
		return "maintenance"
	case item.Delivery.Redirect != nil:
		return "redirect"
	}
	return ""
}

func probeTransport(transport *stdhttp.Transport, item domain.Service) *stdhttp.Transport {
	if item.Delivery.HTTP2 {
		proxy.UseHTTP2(transport, upstreamScheme(item.TargetURL))
	}
	return transport
}
