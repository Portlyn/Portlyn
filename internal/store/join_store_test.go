package store

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func grants(t *testing.T, s *JoinStore) []string {
	t.Helper()
	items, err := s.Grants(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, fmt.Sprintf("%d %s", item.PortForwardID, item.Network))
	}
	slices.Sort(out)
	return out
}

func TestJoinLinks(t *testing.T) {
	ctx := context.Background()
	ports := newPortForwardTestStore(t)
	joins := NewJoinStore(ports.db)
	game, query := newForward("game", "udp", 7777, 2), newForward("query", "udp", 27015, 1)
	for _, item := range []*domain.PortForward{game, query} {
		if err := ports.Create(ctx, item); err != nil {
			t.Fatal(err)
		}
	}

	link := &domain.JoinLink{Name: "friends", TokenHash: "a"}
	if err := joins.Create(ctx, link, []uint{game.ID, 99}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown port: %v", err)
	}
	if all, _ := joins.List(ctx); len(all) != 0 {
		t.Fatalf("a failed link stays: %+v", all)
	}
	link = &domain.JoinLink{Name: "friends", TokenHash: "a"}
	if err := joins.Create(ctx, link, []uint{game.ID, query.ID}); err != nil {
		t.Fatal(err)
	}
	if stored, _ := ports.GetByID(ctx, game.ID); !stored.JoinRequired {
		t.Fatal("the port stays open to everybody")
	}

	tom, err := joins.Join(ctx, link.ID, "tom", "Tom", netip.MustParseAddr("::ffff:192.0.2.7"))
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"2001:db8:1:2:aaaa::1", "192.0.2.8"} {
		if _, err := joins.Join(ctx, link.ID, "tom", "", netip.MustParseAddr(addr)); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"1 192.0.2.8/32", "1 2001:db8:1:2::/64", "2 192.0.2.8/32", "2 2001:db8:1:2::/64"}
	if got := grants(t, joins); !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	anna, err := joins.Join(ctx, link.ID, "anna", "Anna", netip.Addr{})
	if err != nil || len(anna.Networks()) != 0 {
		t.Fatalf("guest without an address: %+v, %v", anna, err)
	}
	if err := joins.AddAddress(ctx, link.ID+1, anna.ID, netip.MustParseAddr("203.0.113.1")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("address for a guest of another link: %v", err)
	}
	if err := joins.AddAddress(ctx, link.ID, anna.ID, netip.MustParseAddr("203.0.113.1")); err != nil || len(grants(t, joins)) != 6 {
		t.Fatalf("second address: %v, %v", err, grants(t, joins))
	}
	if err := joins.SetGuestRemoved(ctx, link.ID, anna.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := joins.SetGuestRemoved(ctx, link.ID+1, tom.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("guest of another link: %v", err)
	}
	if err := joins.SetGuestRemoved(ctx, link.ID, tom.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := grants(t, joins); len(got) != 0 {
		t.Fatalf("a removed guest keeps %v", got)
	}
	for key, addr := range map[string]string{"tom": "198.51.100.1", "other": "2001:db8:1:2:bbbb::9"} {
		if _, err := joins.Join(ctx, link.ID, key, "Tom", netip.MustParseAddr(addr)); !errors.Is(err, ErrGuestRemoved) {
			t.Errorf("removed guest comes back as %s from %s: %v", key, addr, err)
		}
	}
	if err := joins.SetGuestRemoved(ctx, link.ID, tom.ID, false); err != nil || len(grants(t, joins)) != 4 {
		t.Fatalf("allowed again: %v, %v", err, grants(t, joins))
	}

	past := time.Now().Add(-time.Minute)
	link.ExpiresAt = &past
	if err := joins.Update(ctx, link, []uint{game.ID}); err != nil {
		t.Fatal(err)
	}
	if got := grants(t, joins); len(got) != 0 {
		t.Fatalf("an expired link allows %v", got)
	}
	link.ExpiresAt = nil
	if err := joins.Update(ctx, link, []uint{game.ID}); err != nil || len(grants(t, joins)) != 2 {
		t.Fatalf("extended: %v, %v", err, grants(t, joins))
	}
	if err := ports.Delete(ctx, game.ID); err != nil || len(grants(t, joins)) != 0 {
		t.Fatalf("port deleted: %v, %v", err, grants(t, joins))
	}
	if err := joins.Delete(ctx, link.ID); err != nil {
		t.Fatal(err)
	}
	var left int64
	ports.db.Model(&domain.JoinGuest{}).Count(&left)
	if stored, _ := ports.GetByID(ctx, query.ID); left != 0 || !stored.JoinRequired {
		t.Fatalf("%d guests left, port still closed: %v", left, stored.JoinRequired)
	}
}

func TestJoinLinkIsLimited(t *testing.T) {
	ctx := context.Background()
	ports := newPortForwardTestStore(t)
	joins := NewJoinStore(ports.db)
	link := &domain.JoinLink{Name: "friends", TokenHash: "a"}
	if err := joins.Create(ctx, link, nil); err != nil {
		t.Fatal(err)
	}
	join := func(key int, addr netip.Addr) error {
		_, err := joins.Join(ctx, link.ID, fmt.Sprint(key), "x", addr)
		return err
	}
	home := netip.MustParseAddr("192.0.2.1")
	for i := range maxGuestsPerAddress {
		if err := join(i, home); err != nil {
			t.Fatal(err)
		}
	}
	if err := join(500, home); !errors.Is(err, ErrJoinLinkFull) {
		t.Fatalf("one address fills the link: %v", err)
	}
	addr := netip.MustParseAddr("198.51.100.1")
	for i := maxGuestsPerAddress; i < MaxGuestsPerLink; i++ {
		if err := join(i, addr); err != nil {
			t.Fatal(err)
		}
		if err := ports.db.Exec("UPDATE join_guests SET created_at = ?", time.Now().Add(-newGuestsWindow)).Error; err != nil {
			t.Fatal(err)
		}
		addr = addr.Next()
	}
	if err := join(501, addr); !errors.Is(err, ErrJoinLinkFull) {
		t.Fatalf("no limit: %v", err)
	}
	if err := join(3, addr); err != nil {
		t.Fatalf("a known guest cannot change the address of a full link: %v", err)
	}
}

func TestMinecraftServersShareAPort(t *testing.T) {
	ctx := context.Background()
	store := newPortForwardTestStore(t)
	add := func(name, game, host string) error {
		item := newForward(name, "tcp", 25565, 1)
		item.Game, item.Hostname = game, host
		return store.Create(ctx, item)
	}
	if err := add("survival", "minecraft-java", "a.example.com"); err != nil {
		t.Fatal(err)
	}
	if err := add("creative", "minecraft-java", "b.example.com"); err != nil {
		t.Fatalf("second host name: %v", err)
	}
	var conflict *PortConflictError
	if err := add("copy", "minecraft-java", "a.example.com"); !errors.As(err, &conflict) {
		t.Fatalf("same host name twice: %v", err)
	}
	if err := add("plain", "minecraft-java", ""); !errors.As(err, &conflict) || !conflict.ByHostname {
		t.Fatalf("no host name: %v", err)
	}
	if err := add("ssh", "", ""); !errors.As(err, &conflict) || conflict.ByHostname {
		t.Fatalf("another service: %v", err)
	}
}

func TestGameServerMigrationKeepsOldForwards(t *testing.T) {
	ctx := context.Background()
	db := newMigrationTestDB(t)
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, "0018_game_servers"); err != nil {
		t.Fatal(err)
	}
	if db.Migrator().HasTable("join_links") || db.Migrator().HasColumn(&domain.PortForward{}, "hostname") {
		t.Fatal("the rollback leaves something behind")
	}
	if err := db.Exec(`INSERT INTO port_forwards (name, protocol, listen_port, port_count, target_host, target_port, tunnel_port, proxy_protocol, ip_allowlist, ip_blocklist, allowed_countries, blocked_countries, enabled)
		VALUES ('ssh', 'tcp', 2222, 1, '10.0.0.5', 22, 60000, true, '[]', '[]', '[]', '[]', true)`).Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	items, err := NewPortForwardStore(db).List(ctx)
	if err != nil || len(items) != 1 {
		t.Fatalf("%+v, %v", items, err)
	}
	if got := items[0].GameServer; got != (domain.GameServer{ProxyProtocolVersion: 2}) {
		t.Fatalf("got %+v", got)
	}
}
