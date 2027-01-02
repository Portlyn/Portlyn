package http

import (
	stdhttp "net/http"
	"slices"
	"strings"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

// myApp is a service on somebody's start page.
type myApp struct {
	ID      uint   `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Host    string `json:"host"`
	Path    string `json:"path"`
	Section string `json:"section,omitempty"`
	Down    bool   `json:"down"`
	// Asleep is a machine that wakes up when somebody opens the app.
	Asleep bool `json:"asleep"`
	// Needs is what the visitor lacks before the app opens.
	Needs    string     `json:"needs,omitempty"`
	Pinned   bool       `json:"pinned"`
	OpenedAt *time.Time `json:"opened_at,omitempty"`
}

func (s *Server) handleMyApps(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	user, _ := auth.UserFromContext(r.Context())
	groupIDs, _ := auth.GroupIDsFromContext(r.Context())
	services, err := s.services.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	providers := s.auth.ConnectedProviders(r.Context(), user.ID)
	services = slices.DeleteFunc(services, func(item domain.Service) bool { return !s.openableApp(user, groupIDs, providers, item) })
	shortcuts, err := s.appShortcuts.ByService(r.Context(), user.ID)
	if err != nil {
		s.internalError(w, err)
		return
	}
	atDevice := s.atDevice(r)
	health := s.lastServicesHealth(r.Context(), services)
	apps := make([]myApp, 0, len(services))
	for _, item := range services {
		shortcut := shortcuts[item.ID]
		apps = append(apps, myApp{
			ID: item.ID, Name: item.Name, Kind: item.Kind(), Host: domain.ServiceHost(item), Path: item.Path, Section: sectionName(item),
			Down: health[item.ID].Status == "unhealthy", Pinned: shortcut.Pinned, OpenedAt: shortcut.OpenedAt,
			Asleep: health[item.ID].Status == healthAsleep, Needs: s.appNeeds(item, atDevice),
		})
	}
	slices.SortStableFunc(apps, func(a, b myApp) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	writeJSON(w, stdhttp.StatusOK, map[string]any{"apps": apps})
}

func (s *Server) openableApp(user *domain.User, groupIDs, providers []uint, item domain.Service) bool {
	return item.Enabled && !strings.HasPrefix(domain.ServiceHost(item), "*") && s.canOpenNow(user, groupIDs, providers, item)
}

func (s *Server) atDevice(r *stdhttp.Request) bool {
	addr, known := s.knownClient(r)
	return known && s.deviceAt(r.Context(), addr.Unmap()) != nil
}

// appNeeds cannot see whether the browser has a certificate, it is only asked
// for on the address of the app.
func (s *Server) appNeeds(item domain.Service, atDevice bool) string {
	if item.DevicesOnly && !atDevice {
		return "device"
	}
	terms, _ := s.termsNow(item)
	switch terms.CertificateDemand() {
	case domain.ClientCertRequired, domain.ClientCertOnly:
		return "certificate"
	}
	return ""
}

func sectionName(item domain.Service) string {
	names := make([]string, 0, len(item.ServiceGroups))
	for _, group := range item.ServiceGroups {
		names = append(names, group.Name)
	}
	if len(names) == 0 {
		return ""
	}
	return slices.Min(names)
}

// myAppFromRequest answers 404 for everything the user cannot open.
func (s *Server) myAppFromRequest(w stdhttp.ResponseWriter, r *stdhttp.Request) (userID, serviceID uint, ok bool) {
	item, ok := s.loadService(w, r)
	if !ok {
		return 0, 0, false
	}
	user, _ := auth.UserFromContext(r.Context())
	groupIDs, _ := auth.GroupIDsFromContext(r.Context())
	if !s.openableApp(user, groupIDs, s.auth.ConnectedProviders(r.Context(), user.ID), *item) {
		writeError(w, stdhttp.StatusNotFound, "not_found", "not found")
		return 0, 0, false
	}
	return user.ID, item.ID, true
}

func (s *Server) handlePinMyApp(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var request struct {
		Pinned *bool `json:"pinned" validate:"required"`
	}
	if !s.decodeAndValidate(w, r, &request) {
		return
	}
	userID, serviceID, ok := s.myAppFromRequest(w, r)
	if !ok {
		return
	}
	if err := s.appShortcuts.Pin(r.Context(), userID, serviceID, *request.Pinned); err != nil {
		s.internalError(w, err)
		return
	}
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) handleOpenedMyApp(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	userID, serviceID, ok := s.myAppFromRequest(w, r)
	if !ok {
		return
	}
	if err := s.appShortcuts.Opened(r.Context(), userID, serviceID, time.Now().UTC()); err != nil {
		s.internalError(w, err)
		return
	}
	w.WriteHeader(stdhttp.StatusNoContent)
}
