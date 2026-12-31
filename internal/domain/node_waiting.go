package domain

// WaitsForNode is true for a service on a node that was prepared but has never
// connected. Its target is an address in the network of the node, on the hub
// the same address can be something else.
func WaitsForNode(service Service) bool {
	node := service.Node
	return service.NodeID != nil && node != nil &&
		node.WGTunnelIP == "" && node.LastSeenAt == nil && node.LastHeartbeatAt == nil
}
