package http

import (
	"context"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestSwitchesStayOffWhenCreatedThatWay(t *testing.T) {
	server, cleanup := newIntegrationServer(t)
	defer cleanup()
	ctx := context.Background()

	user := &domain.User{Email: "off@example.com", PasswordHash: "x", Role: domain.RoleViewer}
	if err := server.users.Create(ctx, user); err != nil {
		t.Fatal(err)
	}
	if stored, err := server.users.GetByID(ctx, user.ID); err != nil || stored.Active {
		t.Fatalf("a deactivated user was created as active: %v", err)
	}

	site := &domain.Domain{Name: "example.com", Type: "root"}
	if err := server.domains.Create(ctx, site); err != nil {
		t.Fatal(err)
	}
	certificate := &domain.Certificate{DomainID: site.ID, PrimaryDomain: "example.com", Type: "single", Status: "pending", ExpiresAt: time.Now()}
	if err := server.certificates.Create(ctx, certificate); err != nil {
		t.Fatal(err)
	}
	if stored, err := server.certificates.GetByID(ctx, certificate.ID); err != nil || stored.IsAutoRenew {
		t.Fatalf("automatic renewal was turned on: %v", err)
	}
}
