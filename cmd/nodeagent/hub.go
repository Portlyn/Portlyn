package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"portlyn/internal/domain"
)

// hubClient talks to the API of the hub.
type hubClient struct {
	http *http.Client
	api  string
}

// hubTransport stays with HTTP/1.1. A request that times out closes its
// connection there, HTTP/2 would keep a dead one for up to 15 minutes after the
// hub or this machine got another address.
func hubTransport(config *tls.Config) *http.Transport {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = config
	transport.Protocols = new(http.Protocols)
	transport.Protocols.SetHTTP1(true)
	return transport
}

type statusError struct {
	step    string
	code    int
	reason  string
	message string
}

func (e *statusError) Error() string {
	return fmt.Sprintf("%s: %d %s: %s", e.step, e.code, http.StatusText(e.code), e.message)
}

const (
	stepEnroll     = "enroll"
	stepBootstrap  = "bootstrap"
	stepTargets    = "targets"
	stepHeartbeat  = "heartbeat"
	stepContainers = "containers"
)

type enrollRequest struct {
	Token       string `json:"token"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
}

type enrollResponse struct {
	Node struct {
		ID uint `json:"id"`
	} `json:"node"`
	HeartbeatToken string `json:"heartbeat_token"`
}

type bootstrapResponse struct {
	TunnelIP          string   `json:"tunnel_ip"`
	ServerPublicKey   string   `json:"server_public_key"`
	ServerEndpoint    string   `json:"server_endpoint"`
	ServerTunnelIP    string   `json:"server_tunnel_ip"`
	PresharedKey      string   `json:"preshared_key"`
	AllowedIPs        []string `json:"allowed_ips"`
	Keepalive         int      `json:"keepalive"`
	AdvertisedSubnets []string `json:"advertised_subnets"`
}

// tunnelInfo is missing in the answer of hubs before 1.8.
type tunnelInfo struct {
	PublicKey       string   `json:"public_key"`
	Revoked         bool     `json:"revoked"`
	TunnelIP        string   `json:"tunnel_ip"`
	ServerPublicKey string   `json:"server_public_key"`
	ServerEndpoint  string   `json:"server_endpoint"`
	AllowedIPs      []string `json:"allowed_ips"`
}

type targetsResponse struct {
	Targets           []targetSpec      `json:"targets"`
	PortForwards      []portForwardSpec `json:"port_forwards"`
	AdvertisedSubnets []string          `json:"advertised_subnets"`
	ServerTunnelIP    string            `json:"server_tunnel_ip"`
	AllowedSources    []string          `json:"allowed_sources"`
	Tunnel            *tunnelInfo       `json:"tunnel"`
}

type heartbeatPayload struct {
	Version         string     `json:"version,omitempty"`
	Status          string     `json:"status,omitempty"`
	WGLastHandshake *time.Time `json:"wg_last_handshake,omitempty"`
	WGRxBytes       *int64     `json:"wg_rx_bytes,omitempty"`
	WGTxBytes       *int64     `json:"wg_tx_bytes,omitempty"`
	TunnelStatus    string     `json:"tunnel_status,omitempty"`

	// Hubs before 1.8 refuse a heartbeat with fields they do not know.
	WGHandshakeAge *int64   `json:"wg_handshake_age_seconds,omitempty"`
	LocalNetworks  []string `json:"local_networks,omitempty"`
	Platform       string   `json:"platform,omitempty"`
}

func (c *hubClient) enroll(ctx context.Context, request enrollRequest, credential string) (enrollResponse, error) {
	var result enrollResponse
	err := c.call(ctx, stepEnroll, http.MethodPost, "/nodes/enroll", credential, request, &result)
	if err == nil && (result.Node.ID == 0 || result.HeartbeatToken == "") {
		err = errors.New("the answer to the enrollment is incomplete")
	}
	return result, err
}

func (c *hubClient) bootstrap(ctx context.Context, state *agentState) (bootstrapResponse, error) {
	var result bootstrapResponse
	path := fmt.Sprintf("/nodes/%d/wg-bootstrap", state.NodeID)
	err := c.call(ctx, stepBootstrap, http.MethodPost, path, state.HeartbeatToken, map[string]string{"public_key": state.WGPublicKey}, &result)
	return result, err
}

func (c *hubClient) targets(ctx context.Context, state *agentState) (targetsResponse, error) {
	var result targetsResponse
	path := fmt.Sprintf("/nodes/%d/tunnel-targets?port_forwards=1", state.NodeID)
	err := c.call(ctx, stepTargets, http.MethodGet, path, state.HeartbeatToken, nil, &result)
	return result, err
}

func (c *hubClient) heartbeat(ctx context.Context, state *agentState, payload heartbeatPayload, sharedAddress bool) error {
	path := fmt.Sprintf("/nodes/%d/heartbeat", state.NodeID)
	if sharedAddress {
		// Older hubs ignore the query, but refuse unknown fields in the body.
		path += "?shared_address=1"
	}
	return c.call(ctx, stepHeartbeat, http.MethodPost, path, state.HeartbeatToken, payload, nil)
}

func (c *hubClient) containers(ctx context.Context, state *agentState, report domain.ContainerReport) error {
	return c.call(ctx, stepContainers, http.MethodPost, fmt.Sprintf("/nodes/%d/containers", state.NodeID), state.HeartbeatToken, report, nil)
}

func (c *hubClient) call(ctx context.Context, step, method, path, credential string, payload, result any) error {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.api+"/api/v1"+path, body)
	if err != nil {
		return err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if credential != "" {
		req.Header.Set("Authorization", "Bearer "+credential)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		failure := &statusError{step: step, code: resp.StatusCode}
		var envelope struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&envelope) == nil {
			failure.reason, failure.message = envelope.Error.Code, strings.TrimSpace(envelope.Error.Message)
		}
		return failure
	}
	if result == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(result)
}
