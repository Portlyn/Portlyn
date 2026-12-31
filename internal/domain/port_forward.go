package domain

import "time"

const (
	PortProtocolTCP    = "tcp"
	PortProtocolUDP    = "udp"
	PortProtocolTCPUDP = "tcp+udp"

	MaxPortForwardPorts = 100
)

type PortForward struct {
	ID               uint            `gorm:"primaryKey" json:"id"`
	Name             string          `gorm:"size:255;not null" json:"name"`
	Protocol         string          `gorm:"size:16;not null" json:"protocol"`
	ListenPort       int             `gorm:"not null;index" json:"listen_port"`
	PortCount        int             `gorm:"not null" json:"port_count"`
	TargetHost       string          `gorm:"size:255;not null" json:"target_host"`
	TargetPort       int             `gorm:"not null" json:"target_port"`
	NodeID           *uint           `gorm:"index" json:"node_id"`
	Node             *Node           `gorm:"foreignKey:NodeID;references:ID;constraint:-" json:"-"`
	TunnelPort       int             `gorm:"not null" json:"-"`
	ProxyProtocol    bool            `gorm:"not null" json:"proxy_protocol"`
	IPAllowlist      JSONStringSlice `gorm:"type:text;not null" json:"ip_allowlist"`
	IPBlocklist      JSONStringSlice `gorm:"type:text;not null" json:"ip_blocklist"`
	AllowedCountries JSONStringSlice `gorm:"type:text;not null" json:"allowed_countries"`
	BlockedCountries JSONStringSlice `gorm:"type:text;not null" json:"blocked_countries"`
	BlockedASNs      JSONUintSlice   `gorm:"column:blocked_asns;type:text;not null;default:'[]'" json:"blocked_asns"`
	StaysOpen        bool            `gorm:"not null;default:false" json:"stays_open"`
	Enabled          bool            `gorm:"not null" json:"enabled"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	GameServer
	StartPage
}

func (f PortForward) Protocols() []string {
	switch f.Protocol {
	case PortProtocolTCP, PortProtocolUDP:
		return []string{f.Protocol}
	case PortProtocolTCPUDP:
		return []string{PortProtocolTCP, PortProtocolUDP}
	default:
		return nil
	}
}

func (f PortForward) Uses(protocol string, port int) bool {
	if port < f.ListenPort || port >= f.ListenPort+f.PortCount {
		return false
	}
	return f.Protocol == PortProtocolTCPUDP || f.Protocol == protocol
}

func (f PortForward) Overlaps(other PortForward) bool {
	if f.ListenPort >= other.ListenPort+other.PortCount || other.ListenPort >= f.ListenPort+f.PortCount {
		return false
	}
	if f.SharesPortWith(other) {
		return false
	}
	return f.Protocol == other.Protocol || f.Protocol == PortProtocolTCPUDP || other.Protocol == PortProtocolTCPUDP
}
