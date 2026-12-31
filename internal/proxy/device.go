package proxy

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"portlyn/internal/domain"
)

// DeviceFinder names the device behind an address inside the tunnel.
type DeviceFinder func(ctx context.Context, addr netip.Addr) (*domain.Client, bool)

type tunnelRequestKey struct{}

// FromTunnel marks the requests of a listener inside the tunnel. The address
// alone would not do, a network next to the hub can use the same range.
func FromTunnel(next http.Handler, find DeviceFinder) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var device *domain.Client
		if addr, err := parseClientIP(r.RemoteAddr); err == nil {
			if found, ok := find(r.Context(), addr); ok {
				device = found
			}
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tunnelRequestKey{}, device)))
	})
}

// deviceOf returns nil for a node, which is in the tunnel but no device.
func deviceOf(r *http.Request) (device *domain.Client, inTunnel bool) {
	device, inTunnel = r.Context().Value(tunnelRequestKey{}).(*domain.Client)
	return device, inTunnel
}

// signedInByDevice returns the person a device belongs to. Whoever has to
// use a second factor still signs in, a device does not replace it.
func (m *Manager) signedInByDevice(r *http.Request, route Route) (*domain.User, []uint, bool) {
	device, _ := deviceOf(r)
	if device == nil || device.UserID == nil || route.Service.DeviceSignInDisabled || fromAnotherSite(r) {
		return nil, nil, false
	}
	user, err := m.auth.GetUser(r.Context(), *device.UserID)
	if err != nil || !user.Active || !m.auth.BootstrapAccessAllowed(r.Context(), user, nil) || m.auth.MFARequiredForUser(r.Context(), user) {
		return nil, nil, false
	}
	groupIDs, err := m.auth.GetUserGroupIDs(r.Context(), user.ID)
	if err != nil {
		return nil, nil, false
	}
	return user, groupIDs, true
}

// fromAnotherSite stands in for the SameSite rule of a session cookie. Without
// it, any page open on the device could act on the services.
func fromAnotherSite(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "same-site", "none":
		return false
	case "":
		origin := r.Header.Get("Origin")
		if origin == "" {
			return false
		}
		parsed, err := url.Parse(origin)
		return err != nil || !strings.EqualFold(parsed.Host, r.Host)
	default:
		// A link opens the page, a frame inside the other page does not.
		return r.Method != http.MethodGet || r.Header.Get("Sec-Fetch-Mode") != "navigate" || r.Header.Get("Sec-Fetch-Dest") != "document"
	}
}

func onlyFromDevices(route Route) visitorPage {
	return visitorPage{Title: route.ServiceName + " only opens on connected devices", Text: "Turn on WireGuard and try again.", Retry: true}
}
