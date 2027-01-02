package proxy

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"

	"portlyn/internal/access"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

// DeviceFinder names the device behind an address inside the tunnel.
type DeviceFinder func(ctx context.Context, addr netip.Addr) (*domain.Client, bool)

type tunnelRequestKey struct{}

type tunnelRequest struct {
	device *domain.Client
	find   func(ctx context.Context) *domain.Client
}

// FromTunnel marks the requests of a listener inside the tunnel. The address
// alone would not do, a network next to the hub can use the same range.
func FromTunnel(next http.Handler, find DeviceFinder) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := func(ctx context.Context) *domain.Client {
			if addr, err := parseClientIP(r.RemoteAddr); err == nil {
				if device, ok := find(ctx, addr); ok {
					return device
				}
			}
			return nil
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), tunnelRequestKey{}, tunnelRequest{current(r.Context()), current})))
	})
}

// deviceOf returns nil for a node, which is in the tunnel but no device.
func deviceOf(r *http.Request) (device *domain.Client, inTunnel bool) {
	request, inTunnel := r.Context().Value(tunnelRequestKey{}).(tunnelRequest)
	return request.device, inTunnel
}

// withDeviceOfNow asks again for a connection that is open for longer. The
// device can be gone since.
func withDeviceOfNow(ctx context.Context, r *http.Request) *http.Request {
	if request, inTunnel := r.Context().Value(tunnelRequestKey{}).(tunnelRequest); inTunnel {
		request.device = request.find(ctx)
		ctx = context.WithValue(ctx, tunnelRequestKey{}, request)
	}
	return r.Clone(ctx)
}

func (m *Manager) personOfDevice(r *http.Request) (access.Person, bool) {
	device, _ := deviceOf(r)
	if fromAnotherSite(r) {
		return access.Person{}, false
	}
	return PersonOfDevice(r.Context(), m.auth, device)
}

// PersonOfDevice returns the person a device stands for. Whoever has to use a
// second factor still signs in, a device does not replace it.
func PersonOfDevice(ctx context.Context, accounts *auth.Service, device *domain.Client) (access.Person, bool) {
	if device == nil || device.UserID == nil {
		return access.Person{}, false
	}
	user, err := accounts.GetUser(ctx, *device.UserID)
	if err != nil || !user.Active || !accounts.BootstrapAccessAllowed(ctx, user, nil) || accounts.MFARequiredForUser(ctx, user) {
		return access.Person{}, false
	}
	groupIDs, err := accounts.GetUserGroupIDs(ctx, user.ID)
	return access.Person{User: user, GroupIDs: groupIDs}, err == nil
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
	return visitorPage{Title: say("page.onlyDevices", "service", route.ServiceName), Text: say("page.turnOnWireGuard"), Retry: true}
}
