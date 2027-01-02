package main

import (
	"context"
	"errors"
	"log"
	"net/netip"
	"slices"
	"strings"
	"time"

	"portlyn/internal/tunnel"
)

const (
	// The hub counts a node as connected for this long after a handshake.
	handshakeValid = 3 * time.Minute

	tunnelCheckEvery = 2 * time.Second
	tunnelRetryAfter = 10 * time.Second
	tunnelPatience   = 20 * time.Second
	refusedPause     = 5 * time.Minute
)

type agent struct {
	hub         *hubClient
	hubLog      hubLog
	name        string
	description string
	version     string
	token       func() (string, error)
	store       func(*agentState) error
	retryStart  time.Duration

	state *agentState
	peers *peerPolicy

	client      *tunnel.Client
	forwards    *forwarder
	ports       *portForwards
	stopWake    func()
	startedAt   time.Time
	connected   bool
	complained  bool
	withdrawn   bool
	modernHub   bool
	tokenSeen   bool
	pausedUntil time.Time
	notice      string
	commands    chan string
	shared      sharedAddress
	containers  containerReports
}

func (a *agent) run(ctx context.Context, heartbeatEvery, targetsEvery time.Duration) error {
	defer a.stopTunnel()
	if a.state.Removed {
		if _, ok := a.newToken(); !ok {
			return a.park(ctx, a.removedNotice())
		}
		a.state = &agentState{}
	}
	if !a.state.provisioned() {
		if err := a.join(ctx); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if cannotStart(err) {
				return err
			}
			// Exiting would only make the service manager try the same token again.
			return a.park(ctx, err.Error())
		}
	}
	a.startTunnel(ctx)
	go a.shared.watch(ctx, a.state.ServerEndpoint)
	a.refresh(ctx)
	a.heartbeat(ctx)
	found := make(chan containerReport)
	go watchContainers(ctx, found)

	heartbeats, targets, checks := time.NewTicker(heartbeatEvery), time.NewTicker(targetsEvery), time.NewTicker(tunnelCheckEvery)
	defer heartbeats.Stop()
	defer targets.Stop()
	defer checks.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Print("shutting down")
			return nil
		case <-heartbeats.C:
			a.heartbeat(ctx)
		case <-targets.C:
			a.refresh(ctx)
		case <-checks.C:
			a.checkTunnel(ctx)
		case item := <-found:
			item.taken <- a.reportContainers(ctx, item.ContainerReport)
		case command := <-a.commands:
			if command == tunnel.CommandRemoved {
				return a.remove(ctx)
			}
			a.refresh(ctx)
		}
	}
}

// park waits without bothering the hub until somebody restarts the agent.
func (a *agent) park(ctx context.Context, reason string) error {
	log.Print(reason)
	<-ctx.Done()
	return nil
}

func (a *agent) removedNotice() string {
	return "this node was deleted in the dashboard, so the agent does nothing; remove it with: " + uninstallHint(platform(), a.hub.api)
}

func uninstallHint(platform, api string) string {
	switch platform {
	case "docker":
		return "docker rm -f portlyn-nodeagent"
	case "windows":
		return "portlyn-nodeagent.exe service uninstall"
	default:
		return "curl -fsSL " + api + "/install.sh | sudo sh -s -- --uninstall"
	}
}

func (a *agent) remove(ctx context.Context) error {
	// The hub is still waiting for the answer to its command.
	time.Sleep(300 * time.Millisecond)
	a.stopTunnel()
	next := &agentState{Removed: true, TokenHash: a.state.TokenHash}
	if token, err := a.token(); err == nil && token != "" {
		next.TokenHash = hashToken(token)
	}
	if err := a.save(next); err != nil {
		log.Print(err)
	}
	return a.park(ctx, a.removedNotice())
}

// say logs a lasting problem once.
func (a *agent) say(notice string) {
	if notice != "" && notice != a.notice {
		log.Print(notice)
	}
	a.notice = notice
}

func (a *agent) startTunnel(ctx context.Context) {
	a.stopTunnel()
	a.startedAt, a.complained = time.Now(), false
	address, err := netip.ParseAddr(a.state.TunnelIP)
	if err != nil {
		log.Printf("the hub gave this node an invalid address %q", a.state.TunnelIP)
		return
	}
	if !a.peers.setHub(a.state.ServerTunnelIP) {
		if guess, ok := guessHubIP(address, a.state.AllowedIPs); ok {
			a.peers.setHub(guess.String())
		}
	}
	client := tunnel.NewClient(tunnel.ClientOptions{
		PrivateKey:      a.state.WGPrivateKey,
		ServerPublicKey: a.state.ServerPublicKey,
		ServerEndpoint:  a.state.ServerEndpoint,
		PresharedKey:    a.state.PresharedKey,
		TunnelIP:        address,
		AllowedIPs:      a.state.AllowedIPs,
		Subnets:         parseCIDRs(a.state.Subnets),
		AllowSource:     a.peers.allowSubnetSource,
		Keepalive:       a.state.Keepalive,
	})
	if err := client.Start(ctx); err != nil {
		a.say("cannot open the tunnel to " + a.state.ServerEndpoint + ": " + describe(err))
		return
	}
	a.client = client
	a.forwards = newForwarder(client, a.peers)
	a.ports = newPortForwards(client, a.peers)
	if a.stopWake, err = serveWake(client, a.peers); err != nil {
		log.Printf("machines in this network cannot be woken: %v", err)
	}
	listener, err := client.ListenTCP(tunnel.ControlPort)
	if err != nil {
		log.Printf("changes reach this node only once a minute: %v", err)
		return
	}
	go tunnel.ServeControl(listener, a.peers.isHub, func(command string) {
		select {
		case a.commands <- command:
		case <-ctx.Done():
		}
	})
}

func (a *agent) stopTunnel() {
	if a.client == nil {
		return
	}
	a.forwards.stop()
	a.ports.stop()
	if a.stopWake != nil {
		a.stopWake()
	}
	a.client.Stop()
	a.client, a.forwards, a.ports, a.stopWake = nil, nil, nil, nil
	a.connected = false
}

// checkTunnel tells the hub right away when the tunnel comes up or goes down.
func (a *agent) checkTunnel(ctx context.Context) {
	if a.withdrawn {
		return
	}
	if a.client == nil {
		if time.Since(a.startedAt) > tunnelRetryAfter {
			a.startTunnel(ctx)
			a.refresh(ctx)
		}
		return
	}
	at, ok := a.client.HandshakeAge()
	connected := ok && time.Since(at) < handshakeValid
	switch {
	case connected && !a.connected:
		log.Printf("tunnel connected to %s", a.state.ServerEndpoint)
		a.connected, a.complained, a.notice = true, false, ""
		a.heartbeat(ctx)
	case !connected && a.connected:
		log.Printf("tunnel lost, no answer from %s over UDP", a.state.ServerEndpoint)
		a.connected, a.complained = false, true
		a.heartbeat(ctx)
	case !connected && !a.complained && time.Since(a.startedAt) > tunnelPatience:
		log.Printf("no answer from %s over UDP; open this port in the firewall of the hub and check that this network lets UDP out", a.state.ServerEndpoint)
		a.complained = true
	}
}

// refresh fetches what the hub wants this node to do.
func (a *agent) refresh(ctx context.Context) {
	if time.Now().Before(a.pausedUntil) {
		return
	}
	answer, err := a.hub.targets(ctx, a.state)
	if err != nil {
		a.failed(ctx, err)
		return
	}
	a.hubLog.answered()
	a.modernHub = answer.Tunnel != nil
	if !a.tokenSeen {
		a.tokenSeen = true
		// Older hubs would make a second node out of a machine they know.
		if (a.state.TokenHash != "" || a.modernHub) && a.useNewToken(ctx) {
			return
		}
	}
	if a.modernHub && (answer.Tunnel.Revoked || answer.Tunnel.PublicKey != a.state.WGPublicKey) {
		if !a.useNewToken(ctx) {
			a.withdrawn = true
			a.stopTunnel()
			a.say(errRevoked.Error())
		}
		return
	}
	if a.withdrawn {
		a.withdrawn = false
		a.startTunnel(ctx)
	}
	a.apply(ctx, answer)
}

func (a *agent) apply(ctx context.Context, answer targetsResponse) {
	next := *a.state
	reconnect := false
	if hub := strings.TrimSpace(answer.ServerTunnelIP); hub != "" && a.peers.setHub(hub) {
		next.ServerTunnelIP = hub
	}
	if info := answer.Tunnel; info != nil && info.usable() {
		next.TunnelIP, next.ServerPublicKey, next.ServerEndpoint, next.AllowedIPs = info.TunnelIP, info.ServerPublicKey, info.ServerEndpoint, info.AllowedIPs
		reconnect = next.TunnelIP != a.state.TunnelIP || next.ServerPublicKey != a.state.ServerPublicKey ||
			next.ServerEndpoint != a.state.ServerEndpoint || !slices.Equal(next.AllowedIPs, a.state.AllowedIPs)
	}
	if answer.AdvertisedSubnets != nil {
		next.Subnets = answer.AdvertisedSubnets
	}
	subnetsChanged := !slices.Equal(next.Subnets, a.state.Subnets)
	if reconnect || subnetsChanged || next.ServerTunnelIP != a.state.ServerTunnelIP {
		if err := a.save(&next); err != nil {
			log.Print(err)
			a.state = &next
		}
	}
	if reconnect {
		log.Printf("the hub is now at %s, connecting again", a.state.ServerEndpoint)
		a.startTunnel(ctx)
	}
	if a.client == nil {
		return
	}
	if subnetsChanged && !reconnect {
		a.client.SetSubnets(parseCIDRs(a.state.Subnets))
	}
	a.peers.setSources(answer.AllowedSources)
	a.forwards.reconcile(answer.Targets)
	a.ports.reconcile(answer.PortForwards)
}

func (info *tunnelInfo) usable() bool {
	_, err := netip.ParseAddr(info.TunnelIP)
	return err == nil && tunnel.ValidatePublicKey(info.ServerPublicKey) == nil && info.ServerEndpoint != "" && len(info.AllowedIPs) > 0
}

// useNewToken enrolls again if somebody ran a new install command here.
func (a *agent) useNewToken(ctx context.Context) bool {
	token, ok := a.newToken()
	if !ok {
		return false
	}
	knownBefore := a.state.TokenHash != ""
	if err := a.enroll(ctx, token); err != nil {
		switch {
		case !needsPerson(err):
			a.tokenSeen = false
			a.hubLog.failed(err)
		case knownBefore || !errors.Is(err, errBadToken):
			a.say(err.Error())
		}
		return false
	}
	a.withdrawn, a.notice, a.pausedUntil = false, "", time.Time{}
	if err := a.join(ctx); err != nil {
		if ctx.Err() == nil {
			a.say(err.Error())
		}
		return true
	}
	a.startTunnel(ctx)
	a.refresh(ctx)
	return true
}

func (a *agent) heartbeat(ctx context.Context) {
	if time.Now().Before(a.pausedUntil) {
		return
	}
	if err := a.hub.heartbeat(ctx, a.state, a.report(), a.shared.found.Load()); err != nil {
		a.failed(ctx, err)
		return
	}
	a.hubLog.answered()
}

func (a *agent) report() heartbeatPayload {
	payload := heartbeatPayload{Version: a.version, Status: "online"}
	if a.client != nil {
		rx, tx := a.client.Stats()
		payload.WGRxBytes, payload.WGTxBytes = &rx, &tx
		payload.TunnelStatus = "provisioned"
		if at, ok := a.client.HandshakeAge(); ok {
			payload.WGLastHandshake = &at
			payload.TunnelStatus = "stale"
			age := max(time.Since(at), 0)
			if age < handshakeValid {
				payload.TunnelStatus = "connected"
			}
			if a.modernHub {
				payload.WGHandshakeAge = new(int64(age / time.Second))
			}
		}
	}
	if a.modernHub {
		payload.LocalNetworks = localNetworks()
		payload.Platform = platform()
	}
	return payload
}

// failed handles an error of the hub. A hub that does not know the node any
// more is asked less often, it may get its old data back.
func (a *agent) failed(ctx context.Context, err error) {
	if ctx.Err() != nil {
		return
	}
	if !refused(err) {
		a.hubLog.failed(err)
		return
	}
	a.hubLog.answered()
	if !a.useNewToken(ctx) {
		a.pausedUntil = time.Now().Add(refusedPause)
		a.say(errUnknown.Error())
	}
}
