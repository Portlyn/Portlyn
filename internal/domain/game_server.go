package domain

// GameServer is the part of a port forward that is about games.
type GameServer struct {
	// Game is the id of a known game or empty.
	Game string `gorm:"size:64;not null;default:''" json:"game"`
	// Hostname lets several Minecraft servers share a port.
	Hostname string `gorm:"size:255;not null;default:''" json:"hostname"`
	// JoinRequired closes the port to everyone but guests and the allowlist.
	JoinRequired bool `gorm:"not null;default:false" json:"join_required"`
	// ProxyProtocolVersion is 1 or 2. Rows from before there was a choice use 2.
	ProxyProtocolVersion int `gorm:"not null;default:2" json:"proxy_protocol_version"`
}

// SharesPortWith is true when the names in the handshake tell both apart.
func (f PortForward) SharesPortWith(other PortForward) bool {
	return f.Hostname != "" && other.Hostname != "" && f.Hostname != other.Hostname && f.ListenPort == other.ListenPort
}
