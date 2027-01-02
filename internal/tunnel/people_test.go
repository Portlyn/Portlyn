package tunnel

import (
	"context"
	"errors"
	"net/netip"
	"testing"

	"gvisor.dev/gvisor/pkg/tcpip"
	"gvisor.dev/gvisor/pkg/tcpip/header"

	"portlyn/internal/domain"
)

type fakePeople []domain.User

func (f *fakePeople) List(context.Context) ([]domain.User, error) { return *f, nil }

func TestDevicesOfInactivePeopleAreLockedOut(t *testing.T) {
	manager, _, clients := newDeviceManager(t)
	lena, gone := uint(1), uint(2)
	clients.clients = []domain.Client{
		{ID: 1, WGPublicKey: "lena", WGTunnelIP: "10.42.1.1", AllowedNodeIDs: "1", Enabled: true, UserID: &lena},
		{ID: 2, WGPublicKey: "gone", WGTunnelIP: "10.42.1.2", AllowedNodeIDs: "1", Enabled: true, UserID: &gone},
		{ID: 3, WGPublicKey: "shared", WGTunnelIP: "10.42.1.3", AllowedNodeIDs: "1", Enabled: true},
	}
	people := &fakePeople{{ID: 1, Active: true}}
	connected := func() (count int) {
		specs, err := manager.BuildPeerSpecs(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return len(specs) - 2
	}
	if got := connected(); got != 1 {
		t.Fatalf("%d devices without knowing any person, want only the shared one", got)
	}
	manager.SetPeople(people)
	if got := connected(); got != 2 {
		t.Fatalf("%d devices, want 2", got)
	}
	(*people)[0].Active = false
	if got := connected(); got != 1 {
		t.Fatalf("%d devices after the deactivation, want 1", got)
	}
	sources, err := manager.ClientSourcesForNode(context.Background(), 1)
	if err != nil || len(sources) != 1 || sources[0] != "10.42.1.3" {
		t.Fatalf("the node still lets %v in, %v", sources, err)
	}
}

func TestDeviceNeedsItsOwnKey(t *testing.T) {
	manager, _, clients := newDeviceManager(t)
	server := &Server{started: true, peers: map[string]PeerSpec{
		"a": {PublicKey: "phone", AllowedIPs: []string{"10.42.1.1/32"}},
		"b": {PublicKey: "node", AllowedIPs: []string{"10.42.0.2/32", "10.0.0.0/8"}},
	}}
	manager.AttachServer(server)
	clients.clients = []domain.Client{
		{ID: 1, WGPublicKey: "phone", WGTunnelIP: "10.42.1.1", Enabled: true},
		{ID: 2, WGPublicKey: "other", WGTunnelIP: "10.42.1.2", Enabled: true},
	}
	at := func(addr string) bool {
		_, ok := manager.DeviceAt(context.Background(), netip.MustParseAddr(addr))
		return ok
	}
	if !at("10.42.1.1") || at("10.42.1.2") || at("10.42.0.2") {
		t.Fatal("only the phone is a connected device")
	}
	clients.clients[0].WGPublicKey = "new device with the same address"
	if at("10.42.1.1") {
		t.Fatal("an old key passes as the device that has the address now")
	}
}

func TestPortsLimitWhatADeviceReaches(t *testing.T) {
	device, lan := netip.MustParseAddr("10.42.1.1"), netip.MustParseAddr("192.168.1.10")
	ports, err := ParsePorts("443, 8000-8100")
	if err != nil {
		t.Fatal(err)
	}
	from, to := []netip.Prefix{netip.MustParsePrefix("10.42.1.1/32")}, []netip.Prefix{netip.MustParsePrefix("192.168.1.0/24")}
	server := &Server{}
	server.SetForwardRules([]ForwardRule{
		{Sources: from, Destinations: to, Ports: ports},
		{Sources: to, Destinations: from, Ports: ports, Reply: true},
	})
	for name, tc := range map[string]struct {
		flow Flow
		want bool
	}{
		"port":            {Flow{Src: device, Dst: lan, HasPorts: true, SrcPort: 50000, DstPort: 443}, true},
		"range":           {Flow{Src: device, Dst: lan, HasPorts: true, SrcPort: 50000, DstPort: 8100}, true},
		"other port":      {Flow{Src: device, Dst: lan, HasPorts: true, SrcPort: 443, DstPort: 22}, false},
		"later fragment":  {Flow{Src: device, Dst: lan}, false},
		"answer":          {Flow{Src: lan, Dst: device, HasPorts: true, SrcPort: 443, DstPort: 50000}, true},
		"from other port": {Flow{Src: lan, Dst: device, HasPorts: true, SrcPort: 22, DstPort: 443}, false},
	} {
		if got := server.forwardAllowed(tc.flow); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}

	packet := make([]byte, header.IPv4MinimumSize+header.TCPMinimumSize)
	header.IPv4(packet).Encode(&header.IPv4Fields{TotalLength: uint16(len(packet)), TTL: 64, Protocol: uint8(header.TCPProtocolNumber)})
	header.TCP(packet[header.IPv4MinimumSize:]).SetDestinationPort(443)
	if flow, ok := flowOf(packet); !ok || !flow.HasPorts || flow.DstPort != 443 {
		t.Errorf("first fragment: %+v", flow)
	}
	header.IPv4(packet).SetFlagsFragmentOffset(0, 1480)
	if flow, ok := flowOf(packet); !ok || flow.HasPorts {
		t.Errorf("data of a later fragment was taken for ports: %+v", flow)
	}
}

func TestOwnDevicesAreLimitedAndReachNoNetwork(t *testing.T) {
	manager, _, clients := newDeviceManager(t)
	ctx := context.Background()
	if _, _, err := manager.AddOwnDevice(ctx, 7, "Phone"); !errors.Is(err, ErrTooManyDevices) {
		t.Fatalf("added while turned off: %v", err)
	}
	if _, err := manager.UpdateSettings(ctx, SettingsChange{DevicesPerPerson: new(1)}); err != nil {
		t.Fatal(err)
	}
	bundle, device, err := manager.AddOwnDevice(ctx, 7, "Phone")
	if err != nil || device.AllowedNodeIDs != "" || len(bundle.AllowedIPs) != 1 || bundle.AllowedIPs[0] != "10.42.0.1/32" || bundle.DNS != "" {
		t.Fatalf("%+v, %v", bundle, err)
	}
	if _, _, err := manager.AddOwnDevice(ctx, 7, "Second"); !errors.Is(err, ErrTooManyDevices) {
		t.Fatalf("got %v", err)
	}
	if _, _, err := manager.AddOwnDevice(ctx, 8, "Of somebody else"); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.UpdateSettings(ctx, SettingsChange{DNSEnabled: new(true)}); err != nil {
		t.Fatal(err)
	}
	if err := manager.MarkOutdated(ctx, clients.clients); err != nil || !clients.clients[0].Outdated {
		t.Fatalf("the config lacks the DNS server but is not marked, %v", err)
	}
}

func TestADeviceTakenFromSomebodyNeedsANewConfig(t *testing.T) {
	manager, _, clients := newDeviceManager(t)
	ctx := t.Context()
	lena, tom, nobody := uint(5), uint(6), uint(0)
	_, device, err := manager.Provision(ctx, NewDevice{Name: "Laptop"})
	if err != nil {
		t.Fatal(err)
	}
	clients.clients[0].ID = 1
	key := device.WGPublicKey
	for _, step := range []struct {
		change DeviceChange
		keeps  bool
	}{
		{DeviceChange{UserID: &lena}, true},
		{DeviceChange{UserID: &lena, Name: new("Lena")}, true},
		{DeviceChange{Enabled: new(false)}, true},
		{DeviceChange{UserID: &tom}, false},
	} {
		updated, err := manager.UpdateClient(ctx, 1, step.change)
		if err != nil || (updated.WGPublicKey == key) != step.keeps {
			t.Fatalf("%+v: %+v %v", step.change, updated, err)
		}
	}
	items, _ := clients.List(ctx)
	if err := manager.MarkOutdated(ctx, items); err != nil || !items[0].Outdated || items[0].Enabled {
		t.Fatalf("%+v %v", items[0], err)
	}
	if _, renewed, err := manager.RotateClient(ctx, 1); err != nil || renewed.WGPublicKey == "" || renewed.Enabled {
		t.Fatalf("%+v %v", renewed, err)
	}
	if updated, err := manager.UpdateClient(ctx, 1, DeviceChange{UserID: &nobody}); err != nil || updated.WGPublicKey != "" {
		t.Fatalf("whoever gets it next would share it with the one before: %+v %v", updated, err)
	}
}

func TestANodeAnswersADeviceButDoesNotCallIt(t *testing.T) {
	device, lan := netip.MustParsePrefix("10.42.1.1/32"), netip.MustParsePrefix("192.168.1.0/24")
	server := &Server{}
	server.SetForwardRules([]ForwardRule{
		{Sources: []netip.Prefix{device}, Destinations: []netip.Prefix{lan}},
		{Sources: []netip.Prefix{lan}, Destinations: []netip.Prefix{device}, Reply: true},
	})
	packet := func(from, to string, flags header.TCPFlags) []byte {
		out := make([]byte, header.IPv4MinimumSize+header.TCPMinimumSize)
		ip := header.IPv4(out)
		ip.Encode(&header.IPv4Fields{TotalLength: uint16(len(out)), TTL: 64, Protocol: uint8(header.TCPProtocolNumber)})
		ip.SetSourceAddress(tcpip.AddrFromSlice(netip.MustParseAddr(from).AsSlice()))
		ip.SetDestinationAddress(tcpip.AddrFromSlice(netip.MustParseAddr(to).AsSlice()))
		header.TCP(out[header.IPv4MinimumSize:]).Encode(&header.TCPFields{SrcPort: 443, DstPort: 445, Flags: flags, DataOffset: header.TCPMinimumSize})
		return out
	}
	fragment := packet("192.168.1.10", "10.42.1.1", header.TCPFlagAck)
	header.IPv4(fragment).SetFlagsFragmentOffset(0, 8)
	for name, tc := range map[string]struct {
		packet []byte
		want   bool
	}{
		"device calls":     {packet("10.42.1.1", "192.168.1.10", header.TCPFlagSyn), true},
		"answer":           {packet("192.168.1.10", "10.42.1.1", header.TCPFlagSyn|header.TCPFlagAck), true},
		"data":             {packet("192.168.1.10", "10.42.1.1", header.TCPFlagAck), true},
		"node calls":       {packet("192.168.1.10", "10.42.1.1", header.TCPFlagSyn), false},
		"flags cut off":    {packet("192.168.1.10", "10.42.1.1", header.TCPFlagSyn)[:header.IPv4MinimumSize+8], false},
		"flags come later": {fragment, false},
	} {
		flow, ok := flowOf(tc.packet)
		if got := ok && server.forwardAllowed(flow); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
