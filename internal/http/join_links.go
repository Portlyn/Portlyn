package http

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net"
	stdhttp "net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/forwarded"
	"portlyn/internal/store"
)

type createJoinLinkRequest struct {
	Name           string     `json:"name" validate:"required,min=2,max=255"`
	PortForwardIDs []uint     `json:"port_forward_ids" validate:"required,min=1,max=20,dive,gt=0"`
	ExpiresAt      *time.Time `json:"expires_at"`
}

type updateJoinLinkRequest struct {
	Name           *string    `json:"name" validate:"omitempty,min=2,max=255"`
	PortForwardIDs []uint     `json:"port_forward_ids" validate:"omitempty,min=1,max=20,dive,gt=0"`
	ExpiresAt      *time.Time `json:"expires_at"`
	ClearExpiresAt bool       `json:"clear_expires_at"`
}

type updateJoinGuestRequest struct {
	Allowed *bool `json:"allowed" validate:"required"`
}

type joinLinkResponse struct {
	ID   uint   `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
	// StartPage is true for people who joined from their start page.
	StartPage      bool                `json:"start_page"`
	Active         bool                `json:"active"`
	ExpiresAt      *time.Time          `json:"expires_at"`
	PortForwardIDs []uint              `json:"port_forward_ids"`
	Guests         []joinGuestResponse `json:"guests"`
	CreatedAt      time.Time           `json:"created_at"`
}

type joinGuestResponse struct {
	ID        uint      `json:"id"`
	Name      string    `json:"name"`
	Addresses []string  `json:"addresses"`
	Allowed   bool      `json:"allowed"`
	JoinedAt  time.Time `json:"joined_at"`
	SeenAt    time.Time `json:"seen_at"`
}

func randomJoinToken() (string, error) {
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// joinBaseURL is where friends reach the hub. An installation that only knows
// itself as localhost uses the address the owner has open right now. The own
// proxy passes that name on without the port.
func (s *Server) joinBaseURL(r *stdhttp.Request) string {
	base, err := url.Parse(strings.TrimRight(s.cfg.FrontendBaseURL, "/"))
	if err == nil && !isLocalName(base.Hostname()) {
		return base.String()
	}
	host, behindProxy := s.visitedAddress(r)
	if behindProxy && err == nil {
		if port := base.Port(); port != "" {
			host = net.JoinHostPort(strings.Trim(host, "[]"), port)
		}
		return base.Scheme + "://" + host
	}
	scheme := "http"
	if s.requestSecure(r) {
		scheme = "https"
	}
	return scheme + "://" + host
}

// visitedAddress is what the address bar of the browser shows, with the port.
func (s *Server) visitedAddress(r *stdhttp.Request) (host string, behindProxy bool) {
	if s.requestFromTrustedProxy(r) {
		if host := forwarded.First(r.Header.Get("X-Forwarded-Host")); host != "" {
			return host, true
		}
	}
	return r.Host, false
}

func (s *Server) joinLinkResponse(r *stdhttp.Request, item domain.JoinLink) joinLinkResponse {
	out := joinLinkResponse{
		ID:             item.ID,
		Name:           item.Name,
		StartPage:      item.StartPagePortID != nil,
		Active:         item.Active(time.Now()),
		ExpiresAt:      item.ExpiresAt,
		PortForwardIDs: portIDs(item),
		Guests:         make([]joinGuestResponse, 0, len(item.Guests)),
		CreatedAt:      item.CreatedAt,
	}
	// The token sits behind the #, so it never reaches a log. It cannot be
	// shown any more after the key it is stored with is gone.
	if secret, err := s.dataDecryptJSON(item.TokenEncrypted); err == nil && secret["token"] != "" {
		out.URL = s.joinBaseURL(r) + "/join#" + secret["token"]
	}
	for _, guest := range item.Guests {
		addresses := make([]string, 0, 2)
		for _, network := range guest.Networks() {
			addresses = append(addresses, strings.TrimSuffix(network.String(), "/32"))
		}
		out.Guests = append(out.Guests, joinGuestResponse{
			ID: guest.ID, Name: guest.Name, Addresses: addresses, Allowed: !guest.Removed, JoinedAt: guest.CreatedAt, SeenAt: guest.SeenAt,
		})
	}
	return out
}

func portIDs(item domain.JoinLink) []uint {
	out := make([]uint, 0, len(item.Ports))
	for _, port := range item.Ports {
		out = append(out, port.PortForwardID)
	}
	return out
}

func (s *Server) handleListJoinLinks(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.joins.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	out := make([]joinLinkResponse, 0, len(items))
	for _, item := range items {
		out = append(out, s.joinLinkResponse(r, item))
	}
	writeJSON(w, stdhttp.StatusOK, out)
}

func (s *Server) handleCreateJoinLink(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createJoinLinkRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	expires, ok := joinEnd(w, req.ExpiresAt)
	if !ok {
		return
	}
	if closed, err := s.closedByLockdown(r.Context(), req.PortForwardIDs); err != nil {
		s.internalError(w, err)
		return
	} else if closed {
		writeError(w, stdhttp.StatusConflict, "lockdown", "join links do not work during a lockdown")
		return
	}
	token, err := randomJoinToken()
	if err != nil {
		s.internalError(w, err)
		return
	}
	encrypted, err := s.dataEncryptJSON(map[string]string{"token": token})
	if err != nil {
		s.internalError(w, err)
		return
	}
	item := domain.JoinLink{Name: strings.TrimSpace(req.Name), TokenHash: hashOpaqueToken(token), TokenEncrypted: encrypted, ExpiresAt: expires}
	if err := s.joins.Create(r.Context(), &item, distinct(req.PortForwardIDs)); err != nil {
		s.joinPortsError(w, err)
		return
	}
	s.joinLinkChanged(w, r, "create", item.ID, stdhttp.StatusCreated)
}

func (s *Server) handleUpdateJoinLink(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	item, err := s.joins.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	var req updateJoinLinkRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if req.Name != nil {
		item.Name = strings.TrimSpace(*req.Name)
	}
	if req.ClearExpiresAt {
		item.ExpiresAt = nil
	} else if req.ExpiresAt != nil {
		if item.ExpiresAt, ok = joinEnd(w, req.ExpiresAt); !ok {
			return
		}
	}
	if err := s.joins.Update(r.Context(), item, distinct(req.PortForwardIDs)); err != nil {
		s.joinPortsError(w, err)
		return
	}
	s.joinLinkChanged(w, r, "update", id, stdhttp.StatusOK)
}

func (s *Server) handleDeleteJoinLink(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	item, err := s.joins.GetByID(r.Context(), id)
	if err == nil {
		err = s.joins.Delete(r.Context(), id)
	}
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "join_link", &id, map[string]any{"name": item.Name, "guests": len(item.Guests)})
	s.syncPorts(r.Context())
	w.WriteHeader(stdhttp.StatusNoContent)
}

func (s *Server) handleUpdateJoinGuest(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	guest, ok := s.parseIDParam(w, r, "guestId")
	if !ok {
		return
	}
	var req updateJoinGuestRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	if err := s.joins.SetGuestRemoved(r.Context(), id, guest, !*req.Allowed); err != nil {
		s.handleStoreError(w, err)
		return
	}
	action := "remove_guest"
	if *req.Allowed {
		action = "allow_guest"
	}
	s.joinLinkChanged(w, r, action, id, stdhttp.StatusOK)
}

func (s *Server) joinLinkChanged(w stdhttp.ResponseWriter, r *stdhttp.Request, action string, id uint, status int) {
	s.syncPorts(r.Context())
	item, err := s.joins.GetByID(r.Context(), id)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), action, "join_link", &id, map[string]any{
		"name": item.Name, "port_forward_ids": portIDs(*item), "expires_at": item.ExpiresAt,
	})
	writeJSON(w, status, s.joinLinkResponse(r, *item))
}

func joinEnd(w stdhttp.ResponseWriter, value *time.Time) (*time.Time, bool) {
	if value == nil {
		return nil, true
	}
	end := value.UTC()
	if !end.After(time.Now()) {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "expires_at has to be in the future")
		return nil, false
	}
	return &end, true
}

func (s *Server) joinPortsError(w stdhttp.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, stdhttp.StatusBadRequest, "validation_error", "port does not exist")
		return
	}
	s.handleStoreError(w, err)
}

func distinct(ids []uint) []uint {
	out := slices.Clone(ids)
	slices.Sort(out)
	return slices.Compact(out)
}
