package http

import (
	"testing"

	"portlyn/internal/domain"
)

func TestViewerCanAccessServiceHonorsOIDCOnlyRequirement(t *testing.T) {
	service := domain.Service{
		AccessMode:   domain.AccessModeAuthenticated,
		AccessMethod: domain.AccessMethodOIDCOnly,
	}

	viewer := &domain.User{Role: domain.RoleViewer, Active: true}
	if viewerCanAccessService(viewer, nil, nil, service) {
		t.Fatal("a session without single sign-on got in")
	}
	if !viewerCanAccessService(viewer, nil, []uint{2}, service) {
		t.Fatal("any provider should do")
	}
	service.AccessMethodConfig = domain.JSONObject{"provider_ids": []any{float64(3)}}
	if viewerCanAccessService(viewer, nil, []uint{2}, service) || !viewerCanAccessService(viewer, nil, []uint{2, 3}, service) {
		t.Fatal("only the chosen provider should do")
	}
}
