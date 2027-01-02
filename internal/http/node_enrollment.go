package http

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	stdhttp "net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
	"portlyn/internal/tunnel"
)

func (s *Server) handleListNodeEnrollmentTokens(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	items, err := s.enrollmentTokens.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, stdhttp.StatusOK, items)
}

func (s *Server) handleCreateNodeEnrollmentToken(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	var req createNodeEnrollmentTokenRequest
	if !s.decodeAndValidate(w, r, &req) {
		return
	}
	item := &domain.NodeEnrollmentToken{
		Name:        strings.TrimSpace(req.Name),
		Description: strings.TrimSpace(req.Description),
		SingleUse:   req.SingleUse == nil || *req.SingleUse,
		Active:      true,
	}
	if req.NodeID != nil {
		node, err := s.nodes.GetByID(r.Context(), *req.NodeID)
		if err != nil {
			s.handleStoreError(w, err)
			return
		}
		item.NodeID, item.Name, item.SingleUse = &node.ID, node.Name, true
	}
	if req.TTLSeconds != nil && *req.TTLSeconds > 0 {
		expiresAt := time.Now().UTC().Add(time.Duration(*req.TTLSeconds) * time.Second)
		item.ExpiresAt = &expiresAt
	}
	if !s.ensureTunnel(w, r) {
		return
	}
	plainToken, err := randomEnrollmentToken()
	if err != nil {
		s.internalError(w, err)
		return
	}
	item.TokenHash = hashOpaqueToken(plainToken)
	if item.NodeID != nil {
		if err := s.enrollmentTokens.DeleteUnusedForNode(r.Context(), *item.NodeID); err != nil {
			s.internalError(w, err)
			return
		}
	}
	if err := s.enrollmentTokens.Create(r.Context(), item); err != nil {
		s.internalError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "create", "node_enrollment_token", &item.ID, map[string]any{"name": item.Name, "node_id": item.NodeID})
	writeJSON(w, stdhttp.StatusCreated, map[string]any{
		"id":            item.ID,
		"name":          item.Name,
		"description":   item.Description,
		"single_use":    item.SingleUse,
		"active":        item.Active,
		"node_id":       item.NodeID,
		"expires_at":    item.ExpiresAt,
		"created_at":    item.CreatedAt,
		"token":         plainToken,
		"setup_command": "curl -fsSL " + s.nodeAgentAPIBaseHint() + "/install.sh | sudo sh -s -- --token " + plainToken,
	})
}

func (s *Server) handleDeleteNodeEnrollmentToken(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	id, ok := s.parseIDParam(w, r, "id")
	if !ok {
		return
	}
	if err := s.enrollmentTokens.Delete(r.Context(), id); err != nil {
		s.handleStoreError(w, err)
		return
	}
	_ = s.audit.LogRequest(r.Context(), r, s.currentUserID(r), "delete", "node_enrollment_token", &id, map[string]any{"id": id})
	w.WriteHeader(stdhttp.StatusNoContent)
}

const (
	attemptUsed      = "used"
	attemptExpired   = "expired"
	attemptInsecure  = "insecure"
	attemptTunnelOff = "tunnel_off"
)

func (s *Server) handleEnrollNode(w stdhttp.ResponseWriter, r *stdhttp.Request) {
	if !s.enforceNodeRateLimit(w, r, "node_enroll", s.cfg.NodeEnrollRateLimit, s.cfg.NodeEnrollRateWindow) {
		return
	}
	secure := s.nodeTransportAllowed(r)
	var req enrollNodeRequest
	if !secure {
		// Read only to name the reason in the dashboard.
		_ = decodeStrictJSON(r, &req)
	} else if !s.decodeAndValidate(w, r, &req) {
		return
	}
	now := time.Now().UTC()
	token, err := s.enrollmentTokens.GetByHash(r.Context(), hashOpaqueToken(req.Token))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internalError(w, err)
		return
	}
	reject := func(status int, reason, code, message string) {
		if token != nil {
			if err := s.enrollmentTokens.RecordAttempt(r.Context(), token.ID, strings.TrimSpace(req.Name), reason, now); err != nil {
				s.logger.Warn("rejected enrollment could not be recorded", "error", err)
			}
		}
		writeError(w, status, code, message)
	}
	switch {
	case !secure:
		reject(stdhttp.StatusUpgradeRequired, attemptInsecure, "insecure_transport", "node endpoints require https transport")
		return
	case token == nil:
		reject(stdhttp.StatusUnauthorized, "", "invalid_enrollment_token", "invalid or expired enrollment token")
		return
	case !token.Active || (token.SingleUse && token.UsedAt != nil):
		reject(stdhttp.StatusUnauthorized, attemptUsed, "invalid_enrollment_token", "this enrollment token was already used")
		return
	case token.ExpiresAt != nil && !token.ExpiresAt.After(now):
		reject(stdhttp.StatusUnauthorized, attemptExpired, "invalid_enrollment_token", "this enrollment token has expired")
		return
	}
	if s.tunnel != nil {
		if err := s.tunnel.ServerReady(r.Context()); err != nil {
			if errors.Is(err, tunnel.ErrInvalidServerSettings) {
				reject(stdhttp.StatusPreconditionFailed, attemptTunnelOff, "tunnel_not_configured", "enable the tunnel in settings before enrolling nodes; the enrollment token was not used")
				return
			}
			s.internalError(w, err)
			return
		}
	}
	node, err := s.nodeToEnroll(r, token, req)
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	heartbeatToken, err := randomEnrollmentToken()
	if err != nil {
		s.internalError(w, err)
		return
	}
	replaced := node.ID != 0
	node.EnrollmentTokenID = &token.ID
	node.HeartbeatAuthMode = "token"
	node.MTLSCertSHA256 = ""
	node.Version = strings.TrimSpace(req.Version)
	node.Status = domain.NodeStatusOnline
	node.LastSeenAt = &now
	node.LastHeartbeatAt = &now
	node.LastHeartbeatIP = s.clientIPForRequest(r)
	node.LastHeartbeatCode = stdhttp.StatusCreated
	node.LastHeartbeatError = ""
	node.HeartbeatFailedAt = nil
	node.HeartbeatVersion = strings.TrimSpace(req.Version)
	node.HeartbeatTokenHash = hashOpaqueToken(heartbeatToken)
	// The key of the machine that had this place ends here, the address stays.
	node.WGPublicKey = ""
	node.WGPresharedKey = ""
	node.WGLastHandshake = nil
	node.TunnelRevokedAt = nil
	node.TunnelStatus = domain.TunnelStatusInactive
	enrolled, err := s.nodes.EnrollWithToken(r.Context(), node, token.ID, token.SingleUse, now, func(created *domain.Node) {
		created.HeartbeatEndpoint = "/api/v1/nodes/" + strconv.FormatUint(uint64(created.ID), 10) + "/heartbeat"
	})
	if err != nil {
		s.handleStoreError(w, err)
		return
	}
	if !enrolled {
		reject(stdhttp.StatusUnauthorized, attemptUsed, "invalid_enrollment_token", "this enrollment token was already used")
		return
	}
	if replaced && s.tunnel != nil {
		if err := s.tunnel.ApplyPeers(r.Context()); err != nil {
			s.logger.Warn("failed to apply tunnel peers after enrollment", "node_id", node.ID, "error", err)
		}
	}
	_ = s.audit.LogRequest(r.Context(), r, nil, "enroll", "node", &node.ID, map[string]any{"node_id": node.ID, "enrollment_token_id": token.ID, "replaced": replaced})
	writeJSON(w, stdhttp.StatusCreated, map[string]any{
		"node":            node,
		"heartbeat_token": heartbeatToken,
		"heartbeat_url":   node.HeartbeatEndpoint,
	})
}

// nodeToEnroll picks the node the machine becomes: the one the token is meant
// for, the one it already is, or a new one.
func (s *Server) nodeToEnroll(r *stdhttp.Request, token *domain.NodeEnrollmentToken, req enrollNodeRequest) (*domain.Node, error) {
	if token.NodeID != nil {
		return s.nodes.GetByID(r.Context(), *token.NodeID)
	}
	if credential, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer "); ok && credential != "" {
		node, err := s.nodes.GetByHeartbeatTokenHash(r.Context(), hashOpaqueToken(credential))
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		// A command from before a revocation must not undo it.
		revoked := err == nil && node.TunnelRevokedAt != nil && !token.CreatedAt.After(*node.TunnelRevokedAt)
		if err == nil && node.HeartbeatAuthMode != "mtls" && !revoked {
			return node, nil
		}
	}
	return &domain.Node{Name: strings.TrimSpace(req.Name), Description: strings.TrimSpace(req.Description)}, nil
}

func randomEnrollmentToken() (string, error) {
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return strings.ToUpper(hex.EncodeToString(buf)), nil
}

func (s *Server) nodeAgentAPIBaseHint() string {
	base := s.dashboardURL()
	if base == "" {
		if s.cfg.AllowInsecureDevMode {
			return "http://localhost:8080"
		}
		return "https://localhost"
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		if s.cfg.AllowInsecureDevMode {
			return "http://localhost:8080"
		}
		return "https://localhost"
	}
	if s.cfg.AllowInsecureDevMode || !s.cfg.NodeRequireHTTPS {
		if parsed.Scheme == "" {
			parsed.Scheme = "http"
		}
		return parsed.Scheme + "://" + parsed.Host
	}
	return "https://" + parsed.Host
}
