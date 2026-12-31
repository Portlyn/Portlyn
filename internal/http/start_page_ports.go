package http

import (
	"errors"
	stdhttp "net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"portlyn/internal/auth"
	"portlyn/internal/domain"
	"portlyn/internal/portforward"
	"portlyn/internal/store"
)

type startPageFields struct {
	StartPage       *string `json:"start_page" validate:"omitempty,max=16"`
	StartPageGroups *[]uint `json:"start_page_groups" validate:"omitempty,max=500"`
	StartPageUsers  *[]uint `json:"start_page_users" validate:"omitempty,max=500"`
}

func (s *Server) showOnStartPage(r *stdhttp.Request, item *domain.PortForward, req startPageFields) {
	if req.StartPage != nil {
		item.StartPage.StartPage = *req.StartPage
	}
	if req.StartPageGroups != nil {
		item.StartPageGroups = uniqueIDs(*req.StartPageGroups)
	}
	if req.StartPageUsers != nil {
		item.StartPageUsers = s.knownUsers(r, *req.StartPageUsers)
	}
}

func validateStartPage(item domain.PortForward) error {
	switch item.StartPage.StartPage {
	case "", domain.StartPageEveryone, domain.StartPageSome:
		return nil
	}
	return errors.New("start_page has to be everyone, some or empty")
}

// myPort is a game server on somebody's start page.
type myPort struct {
	ID      uint                    `json:"id"`
	Name    string                  `json:"name"`
	Game    string                  `json:"game"`
	Address string                  `json:"address"`
	Status  *portforward.GameStatus `json:"status,omitempty"`
	// Join is true while the address of the visitor has to join first.
	Join bool `json:"join"`
	// Refused is true when joining does not help.
	Refused bool `json:"refused"`
}

func (s *Server) handleMyPorts(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	all, err := s.portForwards.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	groupIDs, _ := auth.GroupIDsFromContext(r.Context())
	links, err := s.joins.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	addr := s.guestAddress(r)
	out := make([]myPort, 0)
	ids := make([]uint, 0)
	host := ""
	for _, item := range all {
		if !s.openPortOf(user, groupIDs, item) {
			continue
		}
		if host == "" {
			host = s.playHost(r)
		}
		address := playAddress(item, host)
		if address == "" {
			continue
		}
		allowed := s.portForwarder == nil || s.portForwarder.Allows(item.ID, addr)
		canJoin := item.JoinRequired && !keptOut(links, item.ID, user.ID)
		out = append(out, myPort{
			ID: item.ID, Name: item.Name, Game: item.Game, Address: address,
			Join: canJoin && !allowed, Refused: !canJoin && !allowed && (item.JoinRequired || addr.IsValid()),
		})
		for _, port := range portsOfServer(item, all) {
			ids = append(ids, port.ID)
		}
	}
	status := s.gameStatus(r.Context(), ids)
	for i := range out {
		at := slices.IndexFunc(all, func(item domain.PortForward) bool { return item.ID == out[i].ID })
		out[i].Status = statusOfGame(all[at], portsOfServer(all[at], all), status)
	}
	slices.SortStableFunc(out, func(a, b myPort) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	writeJSON(w, stdhttp.StatusOK, map[string]any{"ports": out})
}

// keptOut is true when the owner has set an end that is over, or removed this
// person.
func keptOut(links []domain.JoinLink, port, user uint) bool {
	for _, link := range links {
		if link.StartPagePortID != nil && *link.StartPagePortID == port {
			return !link.Active(time.Now()) || slices.ContainsFunc(link.Guests, func(guest domain.JoinGuest) bool {
				return guest.Removed && guest.UserID != nil && *guest.UserID == user
			})
		}
	}
	return false
}

func (s *Server) openPortOf(user *domain.User, groupIDs []uint, item domain.PortForward) bool {
	return item.Enabled && !s.lockdown.Closes(item.StaysOpen) && item.ShownTo(user, groupIDs)
}

// portsOfServer is the port and the others that belong to the same game server.
func portsOfServer(item domain.PortForward, all []domain.PortForward) []domain.PortForward {
	sameNode := func(other domain.PortForward) bool {
		return item.NodeID == nil && other.NodeID == nil || item.NodeID != nil && other.NodeID != nil && *item.NodeID == *other.NodeID
	}
	var out []domain.PortForward
	for _, other := range all {
		if other.ID == item.ID || item.Game != "" && other.Game == item.Game && other.TargetHost == item.TargetHost && sameNode(other) && item.Hostname == "" && other.Hostname == "" {
			out = append(out, other)
		}
	}
	return out
}

// guestAddress is not valid when it is not known who else has that address.
func (s *Server) guestAddress(r *stdhttp.Request) netip.Addr {
	addr, known := s.knownClient(r)
	addr = addr.Unmap().WithZone("")
	if !known || s.hidesVisitors(addr) {
		return netip.Addr{}
	}
	return addr
}

// handleJoinMyPort lets in the address somebody signed in is at.
func (s *Server) handleJoinMyPort(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	user, _ := auth.UserFromContext(r.Context())
	if !s.withinRate(w, r, "join", "join-"+domain.AccountGuestKey(user.ID), joinRequestsPerMinute, time.Minute) {
		return
	}
	all, err := s.portForwards.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	groupIDs, _ := auth.GroupIDsFromContext(r.Context())
	at := slices.IndexFunc(all, func(item domain.PortForward) bool { return item.ID == id })
	if at < 0 || !all[at].JoinRequired || !s.openPortOf(user, groupIDs, all[at]) {
		writeError(w, stdhttp.StatusNotFound, "not_found", "not found")
		return
	}
	var ports []uint
	for _, item := range portsOfServer(all[at], all) {
		if item.JoinRequired {
			ports = append(ports, item.ID)
		}
	}
	token, err := randomJoinToken()
	if err != nil {
		s.internalError(w, err)
		return
	}
	link, err := s.joins.StartPageLink(r.Context(), all[at], ports, hashOpaqueToken(token))
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	addr := s.guestAddress(r)
	key := domain.AccountGuestKey(user.ID)
	known := slices.IndexFunc(link.Guests, func(item domain.JoinGuest) bool { return item.KeyHash == key })
	moved := known < 0 || addr.IsValid() && !link.Guests[known].Has(addr)
	guest, err := s.joins.JoinAccount(r.Context(), link.ID, user.ID, guestName(firstNonEmpty(user.DisplayName, user.Username, user.Email)), addr)
	if err != nil {
		s.joinError(w, r, err)
		return
	}
	if moved {
		s.guestMoved(r.Context(), r, *link, *guest)
	} else {
		s.syncPorts(r.Context())
	}
	out := joinResponse{Name: link.Name, ExpiresAt: link.ExpiresAt}
	s.describeJoin(r, *link, *guest, addr, &out)
	writeJSON(w, stdhttp.StatusOK, out)
}

func (s *Server) joinError(w stdhttp.ResponseWriter, r *stdhttp.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		linkEnded(w, r)
	case errors.Is(err, store.ErrGuestRemoved):
		writeErrorRequest(w, r, stdhttp.StatusForbidden, "guest_removed", "you were removed from this link")
	case errors.Is(err, store.ErrJoinLinkBusy):
		writeErrorRequest(w, r, stdhttp.StatusTooManyRequests, "rate_limited", "too many requests")
	case errors.Is(err, store.ErrJoinLinkFull):
		writeErrorRequest(w, r, stdhttp.StatusConflict, "link_full", "too many people joined by this link")
	default:
		s.internalError(w, err)
	}
}
