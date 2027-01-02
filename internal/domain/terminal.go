package domain

import (
	"net/url"
	"strings"
	"time"
)

const (
	ServiceKindWeb = "web"
	ServiceKindSSH = "ssh"
	ServiceKindVNC = "vnc"
)

// Kind follows from the target, so a hub that does not know SSH and VNC yet
// refuses such a service instead of treating it as a website.
func (s Service) Kind() string {
	scheme, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(s.TargetURL)), "://")
	switch scheme {
	case ServiceKindSSH, ServiceKindVNC:
		return scheme
	}
	return ServiceKindWeb
}

// IsTerminal reports whether the hub itself shows the service in the browser.
func (s Service) IsTerminal() bool { return s.Kind() != ServiceKindWeb }

// TargetPort is the port of a target, or the usual one of its scheme.
func TargetPort(target *url.URL) string {
	if port := target.Port(); port != "" {
		return port
	}
	switch strings.ToLower(target.Scheme) {
	case "https":
		return "443"
	case ServiceKindSSH:
		return "22"
	case ServiceKindVNC:
		return "5900"
	}
	return "80"
}

// TerminalSession is an open SSH or VNC session. The row goes away with the
// session, what remains is in the audit log.
type TerminalSession struct {
	ID          uint   `gorm:"primaryKey" json:"id"`
	ServiceID   uint   `gorm:"index;not null" json:"service_id"`
	ServiceName string `gorm:"size:255;not null" json:"service_name"`
	Kind        string `gorm:"size:16;not null" json:"kind"`
	Target      string `gorm:"size:512;not null" json:"target"`
	UserID      uint   `gorm:"index;not null" json:"user_id"`
	UserEmail   string `gorm:"size:255;not null" json:"user_email"`
	// Login is the account on the target, known once it was accepted there.
	Login      string    `gorm:"size:255;not null" json:"login"`
	RemoteAddr string    `gorm:"size:255;not null" json:"remote_addr"`
	StartedAt  time.Time `gorm:"not null" json:"started_at"`
	// SeenAt is refreshed by the hub that holds the session.
	SeenAt       time.Time `gorm:"not null;index" json:"-"`
	EndRequested bool      `gorm:"not null" json:"-"`
}

// ServiceHostKey is the SSH host key an admin has confirmed for a target.
type ServiceHostKey struct {
	ServiceID   uint      `gorm:"primaryKey;autoIncrement:false" json:"service_id"`
	Target      string    `gorm:"primaryKey;size:512" json:"target"`
	Algorithm   string    `gorm:"size:64;not null" json:"algorithm"`
	Fingerprint string    `gorm:"size:128;not null" json:"fingerprint"`
	PublicKey   string    `gorm:"type:text;not null" json:"-"`
	ConfirmedBy string    `gorm:"size:255;not null" json:"confirmed_by"`
	ConfirmedAt time.Time `gorm:"not null" json:"confirmed_at"`
}
