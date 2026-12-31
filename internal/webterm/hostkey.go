package webterm

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"time"

	"golang.org/x/crypto/ssh"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

type HostKeyStore interface {
	HostKey(ctx context.Context, serviceID uint, target string) (*domain.ServiceHostKey, error)
	SaveHostKey(ctx context.Context, item domain.ServiceHostKey, targets []string) (*domain.ServiceHostKey, error)
}

type hostKeyQuestion struct {
	Type        string `json:"type"`
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
}

// hostKeyAlgorithms leaves host certificates out. They are renewed all the time,
// and their fingerprint is not the one an admin finds on the machine.
var hostKeyAlgorithms = []string{
	ssh.KeyAlgoED25519,
	ssh.KeyAlgoECDSA256, ssh.KeyAlgoECDSA384, ssh.KeyAlgoECDSA521,
	ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA,
}

// hostKeyCheck compares the key of the target with the confirmed one. Only an
// admin can confirm the first key, and nobody can wave a changed one through.
type hostKeyCheck struct {
	session  *session
	known    *domain.ServiceHostKey
	accepted bool
}

func (s *session) hostKeyCheck(ctx context.Context) (*hostKeyCheck, error) {
	known, err := s.gateway.Store.HostKey(ctx, s.item.ServiceID, HostKeyTarget(*s.machine.Load()))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return nil, err
	}
	return &hostKeyCheck{session: s, known: known}, nil
}

// algorithms asks for the kind of key that was confirmed. A target with several
// keys would otherwise seem to have changed.
func (c *hostKeyCheck) algorithms() []string {
	if c.known == nil {
		return hostKeyAlgorithms
	}
	if c.known.Algorithm == ssh.KeyAlgoRSA {
		return []string{ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSA}
	}
	return []string{c.known.Algorithm}
}

func (c *hostKeyCheck) callback(ctx context.Context) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		publicKey := base64.StdEncoding.EncodeToString(key.Marshal())
		if c.known == nil {
			if err := c.confirm(ctx, key, publicKey); err != nil {
				return err
			}
		}
		if c.known.PublicKey != publicKey {
			return HostKeyChanged
		}
		c.accepted = true
		return nil
	}
}

func (c *hostKeyCheck) confirm(ctx context.Context, key ssh.PublicKey, publicKey string) error {
	s := c.session
	if s.visit.User.Role != domain.RoleAdmin {
		return HostKeyUnknown
	}
	fingerprint := ssh.FingerprintSHA256(key)
	if err := s.tell(ctx, hostKeyQuestion{Type: "host_key", Algorithm: key.Type(), Fingerprint: fingerprint}); err != nil {
		return ClosedByUser
	}
	answer, err := s.await(ctx, "host_key")
	if err != nil {
		return err
	}
	if !answer.Trust {
		return HostKeyNotTrusted
	}
	saved, err := s.gateway.Store.SaveHostKey(ctx, domain.ServiceHostKey{
		ServiceID:   s.item.ServiceID,
		Target:      HostKeyTarget(*s.machine.Load()),
		Algorithm:   key.Type(),
		Fingerprint: fingerprint,
		PublicKey:   publicKey,
		ConfirmedBy: s.visit.User.Email,
		ConfirmedAt: time.Now().UTC(),
	}, hostKeyTargets(s.visit.Service))
	if err != nil {
		return err
	}
	c.known = saved
	if s.gateway.Audit != nil {
		_ = s.gateway.Audit.Log(ctx, &s.item.UserID, "host_key_confirmed", "service", &s.item.ServiceID, map[string]any{
			"service_name": s.item.ServiceName, "target": s.item.Target, "fingerprint": fingerprint, "remote_addr": s.item.RemoteAddr,
		})
	}
	return nil
}

// explain turns a failed handshake into a reason for the page.
func (c *hostKeyCheck) explain(err error) error {
	var reason Reason
	var mismatch *ssh.AlgorithmNegotiationError
	var network net.Error
	switch {
	case errors.As(err, &reason):
		return reason
	case errors.As(err, &mismatch) && c.known != nil && mismatch.What == "host key":
		return HostKeyChanged
	case !c.accepted:
		return WrongProtocol
	case errors.As(err, &network):
		return ConnectionLost
	}
	return LoginFailed
}
