package store

import (
	"context"
	"testing"

	"portlyn/internal/domain"
)

func TestNodeTunnelMigrationUpgradesExistingData(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	settings := &domain.AppSettings{TunnelEnabled: true, TunnelServerPublicKey: "hub", TunnelServerEndpoint: "vpn.example.com", TunnelListenPort: 51820}
	if err := NewAppSettingsStore(db).Upsert(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, nodeTunnelMigration.ID); err != nil {
		t.Fatalf("roll back to 1.7.1: %v", err)
	}
	for _, column := range nodeTunnelColumns {
		if db.Migrator().HasColumn(column.model, column.field) {
			t.Fatalf("%s survived the rollback", column.field)
		}
	}
	for _, statement := range []string{
		"INSERT INTO nodes (id, name, wg_public_key, wg_tunnel_ip, created_at, updated_at) VALUES (1, 'home', 'node', '10.42.0.2', '2026-01-01', '2026-01-01')",
		"INSERT INTO clients (id, name, enabled, wg_public_key, wg_tunnel_ip, created_at, updated_at) VALUES (1, 'Phone', 1, 'phone', '10.42.0.3', '2026-01-01', '2026-01-01')",
		"INSERT INTO node_enrollment_tokens (id, name, token_hash, single_use, active, created_at, updated_at) VALUES (1, 'home', 'hash', 1, 0, '2026-01-01', '2026-01-01')",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	client, err := NewClientStore(db).GetByID(ctx, 1)
	if err != nil || client.IssuedConfig != "vpn.example.com:51820 hub 10.42.0.3" || client.Networks != "" {
		t.Fatalf("device %+v, %v", client, err)
	}
	node, err := NewNodeStore(db).GetByID(ctx, 1)
	if err != nil || node.LocalNetworks != "" || node.TunnelRevokedAt != nil {
		t.Fatalf("node %+v, %v", node, err)
	}
	token, err := NewNodeEnrollmentTokenStore(db).GetByHash(ctx, "hash")
	if err != nil || token.NodeID != nil || token.LastAttemptError != "" {
		t.Fatalf("token %+v, %v", token, err)
	}
	if !db.Migrator().HasIndex(&domain.NodeEnrollmentToken{}, "NodeID") {
		t.Fatal("index is missing")
	}
}
