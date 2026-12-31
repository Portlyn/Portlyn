package store

import (
	"context"
	"testing"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/domain"
)

func testContainerMoves(t *testing.T, db *gorm.DB) {
	t.Helper()
	services, item, node := targetFixture(t, db)
	ctx, containers := context.Background(), NewContainerStore(db)
	item.Targets = []domain.ServiceTarget{{URL: item.TargetURL, NodeID: item.NodeID, MAC: "00:11:22:33:44:55"}, {URL: "http://10.0.0.9", MAC: "00:11:22:33:44:66"}}
	if err := services.UpdateWithTargets(ctx, item); err != nil {
		t.Fatal(err)
	}
	link := &domain.ServiceContainer{ServiceID: item.ID, NodeID: node.ID, Name: "app", Port: 80, TargetURL: item.TargetURL, SeenAt: time.Now().UTC()}
	if err := containers.SetLink(ctx, link); err != nil {
		t.Fatal(err)
	}
	update := func(columns map[string]any) *domain.Service {
		t.Helper()
		if err := containers.UpdateService(ctx, link, columns); err != nil {
			t.Fatal(err)
		}
		found, err := services.GetByID(ctx, item.ID)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	moved := update(map[string]any{"target_url": "http://172.17.0.9:80"})
	if len(moved.Targets) != 2 || moved.Targets[0].URL != "http://172.17.0.9:80" || moved.Targets[0].MAC != "00:11:22:33:44:55" || moved.Targets[0].ID != item.Targets[0].ID || moved.Targets[1].URL != "http://10.0.0.9" {
		t.Fatalf("moved %+v", moved.Targets)
	}
	var none *uint
	if here := update(map[string]any{"node_id": none}); here.NodeID != nil || here.Targets[0].NodeID != nil || here.Targets[0].MAC != "" || here.Targets[1].MAC == "" {
		t.Fatalf("on another machine %+v", here.Targets)
	}

	link.Paused = true
	if closed := update(map[string]any{"enabled": false}); closed.Enabled {
		t.Fatal("not paused")
	}
	if err := containers.ForgetPause(ctx, item.ID); err != nil {
		t.Fatal(err)
	}
	link.Problem = "The container is gone."
	update(nil)
	if kept, err := containers.LinkOf(ctx, item.ID); err != nil || kept.Paused || kept.Problem == "" {
		t.Fatalf("the pause belongs to the container again: %+v %v", kept, err)
	}
	link.Paused = false
	if still := update(map[string]any{"enabled": true}); still.Enabled {
		t.Fatal("a pause by hand was ended")
	}
}

func TestContainersMoveTheFirstTarget(t *testing.T) {
	db := newMigrationTestDB(t)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	testContainerMoves(t, db)
}

func TestPostgresContainersMoveTheFirstTarget(t *testing.T) {
	db := newPostgresTestDB(t)
	dropEverything(t, db)
	if err := Migrate(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	testContainerMoves(t, db)
}
