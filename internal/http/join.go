package http

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net"
	stdhttp "net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"portlyn/internal/domain"
	"portlyn/internal/games"
	"portlyn/internal/portforward"
	"portlyn/internal/store"
)

const (
	joinRequestsPerMinute = 60
	joinTicketAge         = time.Minute
	guestSeenStep         = 10 * time.Minute
	maxGuestName          = 40
)

type joinRequest struct {
	Token string `json:"token" validate:"required,max=128"`
	Name  string `json:"name" validate:"max=200"`
	Key   string `json:"key" validate:"max=128"`
}

type joinResponse struct {
	Name      string     `json:"name"`
	ExpiresAt *time.Time `json:"expires_at"`
	Joined    bool       `json:"joined"`
	// Key makes this browser the same guest next time. It is sent once.
	Key       string     `json:"key,omitempty"`
	GuestName string     `json:"guest_name,omitempty"`
	Ports     []joinPort `json:"ports,omitempty"`
	// IPv4 and IPv6 tell which addresses of the guest are allowed.
	IPv4 bool `json:"ipv4"`
	IPv6 bool `json:"ipv6"`
	// MissingIPv4 is true when the game can be reached by IPv4 and the hub does
	// not know the IPv4 address of the guest.
	MissingIPv4 bool       `json:"missing_ipv4"`
	Probe       *joinProbe `json:"probe,omitempty"`
}

type joinPort struct {
	Name    string                  `json:"name"`
	Game    string                  `json:"game"`
	Address string                  `json:"address"`
	Paused  bool                    `json:"paused"`
	Refused bool                    `json:"refused"`
	Status  *portforward.GameStatus `json:"status,omitempty"`
}

// joinProbe is a TURN server for WebRTC under an address of the other protocol
// version. Asking it shows the ticket from there.
type joinProbe struct {
	URL    string `json:"url"`
	Ticket string `json:"ticket"`
}

func (s *Server) handleJoin(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	addr, err := netip.ParseAddr(s.clientIPForRequest(r))
	if err != nil {
		writeErrorRequest(w, r, stdhttp.StatusBadRequest, "invalid_address", "the address of this request is not known")
		return
	}
	addr = addr.Unmap().WithZone("")
	if !s.withinRate(w, r, "join", "join:"+domain.GuestNetwork(addr).String(), joinRequestsPerMinute, time.Minute) {
		return
	}
	var req joinRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	link, err := s.joins.GetByTokenHash(r.Context(), hashOpaqueToken(req.Token))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internalError(w, err)
		return
	}
	if err != nil || !link.Active(time.Now()) {
		linkEnded(w, r)
		return
	}
	if closed, err := s.closedByLockdown(r.Context(), portIDs(*link)); err != nil {
		s.internalError(w, err)
		return
	} else if closed {
		writeErrorRequest(w, r, stdhttp.StatusForbidden, "lockdown", "this link does not work during a lockdown")
		return
	}
	if _, known := s.knownClient(r); !known || s.hidesVisitors(addr) {
		addr = netip.Addr{}
	}

	guest, key, ok := s.joinAs(w, r, *link, req, addr)
	if !ok {
		return
	}
	out := joinResponse{Name: link.Name, ExpiresAt: link.ExpiresAt, Key: key}
	if guest != nil {
		s.describeJoin(r, *link, *guest, addr, &out)
	}
	writeJSON(w, stdhttp.StatusOK, out)
}

func linkEnded(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	writeErrorRequest(w, r, stdhttp.StatusNotFound, "link_ended", "this link does not work any more")
}

// closedByLockdown is true while no port of a link stays open.
func (s *Server) closedByLockdown(ctx context.Context, ports []uint) (bool, error) {
	if !s.lockdown.Closes(false) {
		return false, nil
	}
	items, err := s.portForwards.List(ctx)
	return !slices.ContainsFunc(items, func(item domain.PortForward) bool { return item.StaysOpen && slices.Contains(ports, item.ID) }), err
}

// hidesVisitors is true for the Docker host. Everybody it stands in for would
// be let in with that address.
func (s *Server) hidesVisitors(addr netip.Addr) bool {
	return s.portForwarder != nil && s.portForwarder.Gateway() == addr
}

// joinAs returns no guest when the visitor has not joined yet.
func (s *Server) joinAs(w stdhttp.ResponseWriter, r *stdhttp.Request, link domain.JoinLink, req joinRequest, addr netip.Addr) (*domain.JoinGuest, string, bool) {
	name := guestName(req.Name)
	keyHash := hashOpaqueToken(req.Key)
	known := slices.IndexFunc(link.Guests, func(item domain.JoinGuest) bool { return req.Key != "" && item.KeyHash == keyHash })
	newKey := ""
	if known < 0 {
		if name == "" {
			return nil, "", true
		}
		key, err := randomJoinToken()
		if err != nil {
			s.internalError(w, err)
			return nil, "", false
		}
		newKey, keyHash = key, hashOpaqueToken(key)
	} else if guest := link.Guests[known]; !guest.Removed && (!addr.IsValid() || guest.Has(addr)) && time.Since(guest.SeenAt) < guestSeenStep {
		return &guest, "", true
	}

	guest, err := s.joins.Join(r.Context(), link.ID, keyHash, name, addr)
	switch {
	case errors.Is(err, store.ErrNotFound):
		linkEnded(w, r)
	case errors.Is(err, store.ErrGuestRemoved):
		writeErrorRequest(w, r, stdhttp.StatusForbidden, "guest_removed", "you were removed from this link")
	case errors.Is(err, store.ErrJoinLinkBusy):
		writeErrorRequest(w, r, stdhttp.StatusTooManyRequests, "rate_limited", "too many requests")
	case errors.Is(err, store.ErrJoinLinkFull):
		writeErrorRequest(w, r, stdhttp.StatusConflict, "link_full", "too many people joined by this link")
	case err != nil:
		s.internalError(w, err)
	default:
		if known < 0 || (addr.IsValid() && !link.Guests[known].Has(addr)) {
			s.guestMoved(r.Context(), r, link, *guest)
		}
		return guest, newKey, true
	}
	return nil, "", false
}

func (s *Server) guestMoved(ctx context.Context, r *stdhttp.Request, link domain.JoinLink, guest domain.JoinGuest) {
	addresses := make([]string, 0, 2)
	for _, network := range guest.Networks() {
		addresses = append(addresses, network.String())
	}
	_ = s.audit.LogRequest(ctx, r, nil, "join", "join_link", &link.ID, map[string]any{"name": link.Name, "guest": guest.Name, "addresses": addresses})
	s.syncPorts(ctx)
}

func guestName(value string) string {
	value = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, value)), " ")
	runes := []rune(value)
	return strings.TrimSpace(string(runes[:min(len(runes), maxGuestName)]))
}

func (s *Server) describeJoin(r *stdhttp.Request, link domain.JoinLink, guest domain.JoinGuest, addr netip.Addr, out *joinResponse) {
	out.Joined, out.GuestName = true, guest.Name
	out.IPv4, out.IPv6 = guest.IPv4 != "", guest.IPv6 != ""

	var items []domain.PortForward
	ids := portIDs(link)
	all, err := s.portForwards.List(r.Context())
	if err != nil {
		s.logger.Warn("join: ports are not available", "error", err)
	}
	for _, item := range all {
		if slices.Contains(ids, item.ID) {
			items = append(items, item)
		}
	}
	status := s.gameStatus(r.Context(), ids)
	host := s.playHost(r)
	var first *domain.PortForward
	for i, item := range items {
		address := playAddress(item, host)
		if address == "" {
			continue
		}
		open := item.Enabled && !s.lockdown.Closes(item.StaysOpen)
		if first == nil && open {
			first = &items[i]
		}
		out.Ports = append(out.Ports, joinPort{
			Name:    item.Name,
			Game:    item.Game,
			Address: address,
			Paused:  !open,
			Refused: addr.IsValid() && open && s.portForwarder != nil && !s.portForwarder.Allows(item.ID, addr),
			Status:  statusOfGame(item, items, status),
		})
	}
	if first == nil {
		return
	}
	if first.Hostname != "" {
		host = first.Hostname
	}
	v4, v6 := firstOfEach(s.playNames.resolve(r.Context(), []string{host})[host])
	out.MissingIPv4 = v4.IsValid() && !out.IPv4
	other := v4
	if addr.Is4() {
		other = v6
	}
	if other.IsValid() {
		out.Probe = &joinProbe{URL: turnURL(*first, other), Ticket: s.signJoinTicket(link.ID, guest.ID, time.Now().Add(joinTicketAge))}
	}
}

// statusOfGame takes the answer of a port beside the main one when only that
// one is asked, as for the server browser.
func statusOfGame(item domain.PortForward, all []domain.PortForward, status map[uint]*portforward.GameStatus) *portforward.GameStatus {
	if found := status[item.ID]; found != nil || item.Game == "" {
		return found
	}
	for _, other := range all {
		game, ok := games.Find(other.Game)
		if ok && other.Game == item.Game && game.Beside(other.Protocol, other.ListenPort, other.PortCount) && status[other.ID] != nil {
			return status[other.ID]
		}
	}
	return nil
}

func firstOfEach(addrs []netip.Addr) (v4, v6 netip.Addr) {
	for _, addr := range addrs {
		if addr.Is4() && !v4.IsValid() {
			v4 = addr
		}
		if addr.Is6() && !v6.IsValid() {
			v6 = addr
		}
	}
	return v4, v6
}

func turnURL(item domain.PortForward, addr netip.Addr) string {
	transport := domain.PortProtocolTCP
	if item.Protocol != domain.PortProtocolTCP {
		transport = domain.PortProtocolUDP
	}
	return "turn:" + net.JoinHostPort(addr.String(), strconv.Itoa(item.ListenPort)) + "?transport=" + transport
}

// A signed ticket works on every hub that shares the database.
func (s *Server) signJoinTicket(link, guest uint, until time.Time) string {
	raw := binary.BigEndian.AppendUint64(nil, uint64(link))
	raw = binary.BigEndian.AppendUint64(raw, uint64(guest))
	raw = binary.BigEndian.AppendUint64(raw, uint64(until.Unix()))
	return base64.RawURLEncoding.EncodeToString(append(raw, s.joinTicketMAC(raw)...))
}

func (s *Server) joinTicketMAC(raw []byte) []byte {
	mac := hmac.New(sha256.New, []byte(s.cfg.CSRFSecret))
	_, _ = mac.Write([]byte("join-ticket:"))
	_, _ = mac.Write(raw)
	return mac.Sum(nil)
}

func (s *Server) readJoinTicket(ticket string) (link, guest uint, ok bool) {
	raw, err := base64.RawURLEncoding.DecodeString(ticket)
	if err != nil || len(raw) != 24+sha256.Size || !hmac.Equal(raw[24:], s.joinTicketMAC(raw[:24])) {
		return 0, 0, false
	}
	if time.Now().Unix() > int64(binary.BigEndian.Uint64(raw[16:])) {
		return 0, 0, false
	}
	return uint(binary.BigEndian.Uint64(raw)), uint(binary.BigEndian.Uint64(raw[8:])), true
}

func (s *Server) takeJoinTicket(ticket string, addr netip.Addr) {
	link, guest, ok := s.readJoinTicket(ticket)
	if !ok || s.hidesVisitors(addr) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !s.ticketCounts(ctx, link) {
		return
	}
	if err := s.joins.AddAddress(ctx, link, guest, addr); err != nil {
		s.logger.Info("join: second address refused", "link_id", link, "guest_id", guest, "error", err)
		return
	}
	s.syncPorts(ctx)
}

// ticketCounts keeps a ticket from before a lockdown from being used at a port
// that stays open for others.
func (s *Server) ticketCounts(ctx context.Context, link uint) bool {
	item, err := s.joins.GetByID(ctx, link)
	if err != nil {
		return false
	}
	closed, err := s.closedByLockdown(ctx, portIDs(*item))
	return err == nil && !closed
}
