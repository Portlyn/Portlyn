package store

import (
	"context"
	"testing"

	"portlyn/internal/domain"
)

func TestDevicesOfPeopleMigrationKeepsExistingDevices(t *testing.T) {
	db := newMigrationTestDB(t)
	ctx := context.Background()
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	settings := &domain.AppSettings{TunnelEnabled: true, TunnelServerPublicKey: "hub", TunnelServerEndpoint: "vpn.example.com", TunnelListenPort: 51820}
	if err := NewAppSettingsStore(db).Upsert(ctx, settings); err != nil {
		t.Fatal(err)
	}
	if err := Rollback(ctx, db, devicesOfPeople.ID); err != nil {
		t.Fatal(err)
	}
	for _, column := range deviceColumns {
		if db.Migrator().HasColumn(column.model, column.field) {
			t.Fatalf("%s survived the rollback", column.field)
		}
	}
	if err := db.Exec("INSERT INTO clients (id, name, enabled, wg_public_key, wg_tunnel_ip, allowed_node_ids, created_at, updated_at) VALUES (1, 'Phone', 1, 'phone', '10.42.0.3', '1', '2026-01-01', '2026-01-01')").Error; err != nil {
		t.Fatal(err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatal(err)
	}
	client, err := NewClientStore(db).GetByTunnelIP(ctx, "10.42.0.3")
	if err != nil || client.UserID != nil || client.Ports != "" || client.AllowedNodeIDs != "1" {
		t.Fatalf("%+v, %v", client, err)
	}
	after, err := NewAppSettingsStore(db).Get(ctx)
	if err != nil || after.TunnelDNSEnabled || after.DevicesPerPerson != 0 || !after.TunnelEnabled {
		t.Fatalf("%+v, %v", after, err)
	}
}
