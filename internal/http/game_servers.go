package http

import (
	"context"
	"errors"
	"fmt"
	stdhttp "net/http"
	"regexp"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/games"
	"portlyn/internal/portforward"
)

// How long a page waits for game servers. Later answers show up on the next
// request.
const gameStatusPatience = 1200 * time.Millisecond

type gameServerFields struct {
	Game                 *string `json:"game" validate:"omitempty,max=64"`
	Hostname             *string `json:"hostname" validate:"omitempty,max=253"`
	JoinRequired         *bool   `json:"join_required"`
	ProxyProtocolVersion *int    `json:"proxy_protocol_version" validate:"omitempty,oneof=1 2"`
}

func (f gameServerFields) applyTo(item *domain.PortForward) {
	if f.Game != nil {
		item.Game = *f.Game
	}
	if f.Hostname != nil {
		item.Hostname = strings.TrimSuffix(normalizeHostname(*f.Hostname), ".")
	}
	if f.JoinRequired != nil {
		item.JoinRequired = *f.JoinRequired
	}
	if f.ProxyProtocolVersion != nil {
		item.ProxyProtocolVersion = *f.ProxyProtocolVersion
	} else if item.ProxyProtocolVersion == 0 {
		item.ProxyProtocolVersion = 2
	}
}

var gameHostPattern = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validateGameServer(item domain.PortForward) error {
	if item.Game != "" {
		if _, ok := games.Find(item.Game); !ok {
			return fmt.Errorf("game %q is not known", item.Game)
		}
	}
	switch {
	case item.Hostname == "":
		return nil
	case item.Game != games.MinecraftJava:
		return errors.New("hostname needs the game minecraft-java")
	case item.Protocol != domain.PortProtocolTCP || item.PortCount != 1:
		return errors.New("hostname needs a single tcp port")
	case !gameHostPattern.MatchString(item.Hostname):
		return errors.New("hostname must be a full name such as mc.example.com")
	}
	return nil
}

type gameView struct {
	// Address is what players type into the game. Empty for ports that they
	// never see.
	Address    string                  `json:"address,omitempty"`
	GameStatus *portforward.GameStatus `json:"game_status,omitempty"`
}

func (s *Server) handleListGames(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
	writeJSON(w, stdhttp.StatusOK, games.All())
}

func (s *Server) addGameViews(r *stdhttp.Request, items []portForwardResponse) {
	if len(items) == 0 {
		return
	}
	host := s.playHost(r)
	ids := make([]uint, 0, len(items))
	for i := range items {
		items[i].Address = playAddress(items[i].PortForward, host)
		ids = append(ids, items[i].ID)
	}
	status := s.gameStatus(r.Context(), ids)
	for i := range items {
		items[i].GameStatus = status[items[i].ID]
	}
}

func (s *Server) gameStatus(ctx context.Context, ids []uint) map[uint]*portforward.GameStatus {
	if s.portForwarder == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, gameStatusPatience)
	defer cancel()
	return s.portForwarder.Games(ctx, ids)
}
