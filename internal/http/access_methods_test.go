package http

import (
	"testing"

	"portlyn/internal/domain"
	"portlyn/internal/proxy"
)

func TestRestrictedPolicyAllowsUserByRoleAndGroup(t *testing.T) {
	user := &domain.User{ID: 1, Role: domain.RoleViewer, Active: true}

	if !proxy.AllowedByRestrictedPolicy(user, nil, domain.AccessPolicy{
		AccessMode:   domain.AccessModeRestricted,
		AllowedRoles: domain.JSONStringSlice{domain.RoleViewer},
	}) {
		t.Fatal("expected viewer role to satisfy restricted policy")
	}

	if !proxy.AllowedByRestrictedPolicy(user, []uint{42}, domain.AccessPolicy{
		AccessMode:    domain.AccessModeRestricted,
		AllowedGroups: domain.JSONUintSlice{42},
	}) {
		t.Fatal("expected matching group to satisfy restricted policy")
	}

	if proxy.AllowedByRestrictedPolicy(user, []uint{7}, domain.AccessPolicy{
		AccessMode:    domain.AccessModeRestricted,
		AllowedGroups: domain.JSONUintSlice{42},
	}) {
		t.Fatal("expected non-member group to be denied")
	}
}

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
