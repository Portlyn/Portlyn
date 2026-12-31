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

// applyDelivery takes over the settings that were sent and leaves the others as
// they are.
func applyDelivery(item *domain.Service, sent json.RawMessage) error {
	if len(sent) == 0 {
		return nil
	}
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
	return nil
}

// validateTarget checks where the service leads to.
func validateTarget(item domain.Service) error {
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

func probeTransport(transport *stdhttp.Transport, item domain.Service) *stdhttp.Transport {
	if item.Delivery.HTTP2 {
		proxy.UseHTTP2(transport, upstreamScheme(item.TargetURL))
	}
	return transport
}
