package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"portlyn/internal/tunnel"
)

const (
	enrollRetryStart = 5 * time.Second
	enrollRetryMax   = 5 * time.Minute
)

var (
	errNoToken  = errors.New("no enrollment token; create an install command in the dashboard under Nodes")
	errBadToken = errors.New("the install command was already used or has expired; create a new one in the dashboard under Nodes")
	errRevoked  = errors.New("the tunnel of this node was revoked; create a new install command for it in the dashboard under Nodes and run it here")
	errUnknown  = errors.New("the hub does not know this node any more; create a new install command in the dashboard under Nodes and run it here")
)

// join gets this machine a place on the hub and a tunnel. It keeps trying
// until only a person can help.
func (a *agent) join(ctx context.Context) error {
	delay := a.retryStart
	for {
		err := a.tryJoin(ctx)
		if err == nil {
			a.hubLog.answered()
			return nil
		}
		if ctx.Err() != nil || needsPerson(err) {
			return err
		}
		a.hubLog.failed(err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay = min(delay*2, enrollRetryMax)
	}
}

func needsPerson(err error) bool {
	return errors.Is(err, errBadToken) || errors.Is(err, errRevoked) || errors.Is(err, errUnknown) || cannotStart(err)
}

// cannotStart means that the setup of this machine is wrong.
func cannotStart(err error) bool {
	_, unsaved := errors.AsType[*saveError](err)
	return unsaved || errors.Is(err, errNoToken)
}

func (a *agent) tryJoin(ctx context.Context) error {
	if !a.state.enrolled() {
		token, err := a.token()
		if err != nil {
			return fmt.Errorf("%w (%v)", errNoToken, err)
		}
		if token == "" {
			return errNoToken
		}
		if err := a.enroll(ctx, token); err != nil {
			return err
		}
	}
	err := a.bootstrap(ctx)
	if !refused(err) {
		return err
	}
	if token, ok := a.newToken(); ok {
		if err := a.enroll(ctx, token); err != nil {
			return err
		}
		return a.bootstrap(ctx)
	}
	if status, ok := errors.AsType[*statusError](err); ok && status.reason == "tunnel_revoked" {
		return errRevoked
	}
	return errUnknown
}

// refused means that the hub itself does not accept this node. The same status
// from something else in between does not count.
func refused(err error) bool {
	status, ok := errors.AsType[*statusError](err)
	return ok && slices.Contains([]string{"unauthorized", "not_found", "invalid_enrollment_token", "tunnel_revoked"}, status.reason)
}

// newToken returns the token of this machine if it was not tried before.
func (a *agent) newToken() (string, bool) {
	token, err := a.token()
	if err != nil || token == "" || hashToken(token) == a.state.TokenHash {
		return "", false
	}
	return token, true
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// enroll trades the token for credentials. The current ones go along, so that
// the hub recognizes the machine. They stay in use if the token is no good.
func (a *agent) enroll(ctx context.Context, token string) error {
	// A token works once, so make sure that its result can be kept.
	if err := a.save(a.state); err != nil {
		return err
	}
	result, err := a.hub.enroll(ctx, enrollRequest{Token: token, Name: a.name, Description: a.description, Version: a.version}, a.state.HeartbeatToken)
	if refused(err) {
		a.state.TokenHash = hashToken(token)
		if err := a.save(a.state); err != nil {
			return err
		}
		return errBadToken
	}
	if err != nil {
		return err
	}
	log.Printf("enrolled as node %d", result.Node.ID)
	return a.save(&agentState{NodeID: result.Node.ID, HeartbeatToken: result.HeartbeatToken, TokenHash: hashToken(token)})
}

func (a *agent) bootstrap(ctx context.Context) error {
	if a.state.WGPrivateKey == "" || a.state.WGPublicKey == "" {
		keys, err := tunnel.GenerateKeyPair()
		if err != nil {
			return fmt.Errorf("generate keypair: %w", err)
		}
		a.state.WGPrivateKey, a.state.WGPublicKey = keys.PrivateKey, keys.PublicKey
		if err := a.save(a.state); err != nil {
			return err
		}
	}
	boot, err := a.hub.bootstrap(ctx, a.state)
	if err != nil {
		return err
	}
	next := *a.state
	next.TunnelIP = boot.TunnelIP
	next.ServerPublicKey = boot.ServerPublicKey
	next.ServerEndpoint = boot.ServerEndpoint
	next.ServerTunnelIP = strings.TrimSpace(boot.ServerTunnelIP)
	next.PresharedKey = boot.PresharedKey
	next.AllowedIPs = boot.AllowedIPs
	next.Subnets = boot.AdvertisedSubnets
	next.Keepalive = boot.Keepalive
	return a.save(&next)
}

type saveError struct{ err error }

func (e *saveError) Error() string {
	return fmt.Sprintf("cannot save the state of this node: %v", e.err)
}
func (e *saveError) Unwrap() error { return e.err }

func (a *agent) save(next *agentState) error {
	if err := a.store(next); err != nil {
		return &saveError{err}
	}
	a.state = next
	return nil
}
