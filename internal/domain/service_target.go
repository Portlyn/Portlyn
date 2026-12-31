package domain

import (
	"net/url"
	"strings"
	"time"
)

const (
	targetTunnelPortFirst = 10000
	targetTunnelPortCount = 10000

	// NodeWakePort is where a node takes orders to wake machines, on its tunnel
	// address and only from the hub.
	NodeWakePort = 9

	MaxServiceTargets = 10
)

// ServiceTarget is one of the places a service runs at. Services with a single
// target that needs no waking have none of these and use their own columns.
type ServiceTarget struct {
	ID        uint   `gorm:"primaryKey" json:"id"`
	ServiceID uint   `gorm:"not null;index" json:"service_id"`
	Position  int    `gorm:"not null" json:"position"`
	URL       string `gorm:"size:512;not null" json:"url"`
	NodeID    *uint  `gorm:"index" json:"node_id"`
	Node      *Node  `gorm:"foreignKey:NodeID;references:ID;constraint:-" json:"node,omitempty"`
	// MAC is set for machines that may be asleep.
	MAC string `gorm:"size:17;not null" json:"mac"`
	// TunnelPort is only set for a target that was the only one before. It keeps
	// its port, so that the node does not have to learn a new one first.
	TunnelPort int        `gorm:"not null" json:"tunnel_port"`
	WokenAt    *time.Time `json:"woken_at"`
	// WakeMissed says that the last packet went out, but not into its network.
	WakeMissed bool `gorm:"not null" json:"wake_missed"`
}

// Port is what the node of the target listens on for it. Unlike the position it
// never changes.
func (t ServiceTarget) Port() int {
	if t.TunnelPort != 0 {
		return t.TunnelPort
	}
	return targetTunnelPortFirst + int(t.ID%targetTunnelPortCount)
}

func (t ServiceTarget) Host() string {
	parsed, err := url.Parse(strings.TrimSpace(t.URL))
	if err != nil {
		return ""
	}
	return strings.ToLower(parsed.Hostname())
}

// Address is how people know the target.
func (t ServiceTarget) Address() string {
	parsed, err := url.Parse(strings.TrimSpace(t.URL))
	if err != nil {
		return ""
	}
	return parsed.Host
}

func (t ServiceTarget) SameNode(nodeID *uint) bool {
	if t.NodeID == nil || nodeID == nil {
		return t.NodeID == nodeID
	}
	return *t.NodeID == *nodeID
}

// AllTargets lists where the service runs, first choice first. The first one is
// always what the service itself says, because that is all older hubs change.
func (s Service) AllTargets() []ServiceTarget {
	if len(s.Targets) == 0 {
		return []ServiceTarget{{ServiceID: s.ID, URL: s.TargetURL, NodeID: s.NodeID, Node: s.Node, TunnelPort: ServiceTunnelPort(s.ID)}}
	}
	targets := append([]ServiceTarget(nil), s.Targets...)
	first := &targets[0]
	if first.URL == s.TargetURL && first.SameNode(s.NodeID) {
		return targets
	}
	host, sameNode := first.Host(), first.SameNode(s.NodeID)
	first.URL, first.NodeID, first.Node = s.TargetURL, s.NodeID, s.Node
	if !sameNode || first.Host() != host {
		first.MAC = ""
	}
	return targets
}

// At is the service as if the target was its only one.
func (s Service) At(target ServiceTarget) Service {
	s.TargetURL, s.NodeID, s.Node = target.URL, target.NodeID, target.Node
	s.Targets, s.tunnelPort = nil, target.Port()
	return s
}

// OnlyNode is the node that all targets need, if there is one.
func (s Service) OnlyNode() *uint {
	targets := s.AllTargets()
	for _, target := range targets {
		if !target.SameNode(targets[0].NodeID) {
			return nil
		}
	}
	return targets[0].NodeID
}
