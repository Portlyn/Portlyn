package proxy

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
	"portlyn/internal/webterm"
)

// greeter is a machine that speaks first, or hangs up right away like a node
// whose target is gone.
func greeter(t *testing.T, greeting string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(conn, greeting)
			_ = conn.Close()
		}
	}()
	return listener.Addr().String()
}

func TestTerminalsUseTheFirstTargetThatAnswers(t *testing.T) {
	node := domain.Node{ID: 7, WGTunnelIP: "10.42.0.3"}
	first := domain.ServiceTarget{ID: 1, ServiceID: 3, URL: "ssh://127.0.0.1:22", NodeID: &node.ID, Node: &node}
	second := domain.ServiceTarget{ID: 2, ServiceID: 3, URL: "ssh://" + greeter(t, "SSH-2.0-box\r\n")}
	nodeAddress, _ := domain.ResolveNodeTarget(domain.Service{}.At(first), first.URL)
	m := NewManager(newFakeRoutingStore(), nil, nil, nil, nil, nil, nil, ManagerOptions{TunnelDialer: fakeNodeTunnel{strings.TrimPrefix(nodeAddress.URL, "ssh://"): greeter(t, "")}})
	service := domain.Service{ID: 3, TargetURL: first.URL, NodeID: &node.ID, Node: &node, Targets: []domain.ServiceTarget{first, second}}
	conn, machine, err := m.TerminalDialer(false)(t.Context(), service)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if machine.TargetURL != second.URL || machine.NodeID != nil || len(machine.Targets) != 0 {
		t.Fatalf("connected to %+v", machine)
	}
	if greeting, err := io.ReadAll(conn); err != nil || string(greeting) != "SSH-2.0-box\r\n" {
		t.Fatalf("the greeting is lost: %q %v", greeting, err)
	}
	if m.targets.rank(1, nil, time.Now()) == 0 {
		t.Error("the silent target is still the first choice")
	}
}

func TestATerminalWakesItsMachine(t *testing.T) {
	m := NewManager(newFakeRoutingStore(), nil, nil, nil, nil, nil, nil, ManagerOptions{})
	packets := make(chan uint, 5)
	m.SetWaker(func(_ context.Context, _ domain.Service, target domain.ServiceTarget) error {
		packets <- target.ID
		return nil
	})
	address := strings.Replace(closedAddress(t), "http://", "ssh://", 1)
	service := domain.Service{ID: 3, TargetURL: address, Targets: []domain.ServiceTarget{{ID: 1, URL: address, MAC: "00:11:22:33:44:55"}}}
	if _, _, err := m.TerminalDialer(false)(t.Context(), service); !errors.Is(err, webterm.Waking) {
		t.Fatalf("got %v", err)
	}
	select {
	case <-packets:
	case <-time.After(5 * time.Second):
		t.Fatal("nobody woke the machine")
	}
}

func TestPauseAndMaintenanceComeBeforeATerminal(t *testing.T) {
	for want, change := range map[string]func(*routing.RouteConfig){
		"paused":      func(r *routing.RouteConfig) { r.Paused = true },
		"maintenance": func(r *routing.RouteConfig) { r.Delivery.Maintenance.On = true },
	} {
		gate := terminalGate(t, change)
		_, handover := gate.signIn(t, "lena@example.com", boxHost, "/")
		for _, path := range []string{terminalPage, terminalInfoPath, terminalConnPath} {
			if rec := gate.serve(http.MethodGet, "https://"+boxHost+path, nil, hostCookie(t, handover)); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), want) {
				t.Errorf("%s: %s answered %d %s", want, path, rec.Code, rec.Body)
			}
		}
	}
}

func TestTheTargetsOfATerminalAreAlike(t *testing.T) {
	box := func(targets ...string) domain.Service {
		service := domain.Service{Path: "/", TargetURL: targets[0], AccessMode: domain.AccessModeAuthenticated, AuthPolicy: domain.AccessModeAuthenticated}
		for i, address := range targets {
			service.Targets = append(service.Targets, domain.ServiceTarget{ID: uint(i + 1), URL: address})
		}
		return service
	}
	if err := ValidateTerminal(box("ssh://10.0.0.1", "ssh://10.0.0.2:2222")); err != nil {
		t.Fatal(err)
	}
	spread := box("ssh://10.0.0.1", "ssh://10.0.0.2")
	spread.SpreadTargets = true
	for name, service := range map[string]domain.Service{
		"website behind a shell":   box("ssh://10.0.0.1", "http://10.0.0.2"),
		"shell behind a website":   box("http://10.0.0.1", "ssh://10.0.0.2"),
		"password of the second":   box("ssh://10.0.0.1", "ssh://root:secret@10.0.0.2"),
		"all targets at once":      spread,
		"desktop behind the shell": box("ssh://10.0.0.1", "vnc://10.0.0.2"),
	} {
		if ValidateTerminal(service) == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
