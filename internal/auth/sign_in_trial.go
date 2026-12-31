package auth

import (
	"context"
	"errors"

	"portlyn/internal/domain"
)

// What a sign-in would lead to.
const (
	OutcomeSignsIn    = "signs_in"
	OutcomeConnects   = "connects"
	OutcomeNewAccount = "new_account"
	OutcomeWaits      = "waits"
	OutcomeRefused    = "refused"
)

// SignInTest shows the claims that came back and what a real sign-in would do.
type SignInTest struct {
	ProviderID   uint               `json:"provider_id"`
	ProviderName string             `json:"provider_name"`
	Claims       map[string]any     `json:"claims"`
	Lists        domain.ClaimValues `json:"lists"`
	Outcome      string             `json:"outcome"`
	Reason       string             `json:"reason,omitempty"`
	Email        string             `json:"email"`
	Role         string             `json:"role,omitempty"`
	RoleBefore   string             `json:"role_before,omitempty"`
	LastAdmin    bool               `json:"last_admin"`
	Groups       []string           `json:"groups"`
	GroupsByHand []string           `json:"groups_by_hand"`
}

// refusals are the reasons that settings can change. Everything else is a failure.
var refusals = []struct {
	err  error
	code string
}{
	{ErrOIDCNoAccount, "no_account"},
	{ErrOIDCNoEmail, "no_email"},
	{ErrOIDCEmailBlocked, "email_domain_not_allowed"},
	{ErrOIDCEmailUnverified, "email_not_verified"},
	{ErrOIDCLinkDenied, "oidc_link_denied"},
	{ErrOIDCInvited, "invitation_open"},
	{ErrInactiveUser, "inactive_user"},
}

func (s *Service) testOf(ctx context.Context, p *domain.SignInProvider, who *Identity) (*SignInTest, error) {
	seen := who.lists()
	s.rememberTest(ctx, p, "ok", seen)
	result := &SignInTest{ProviderID: p.ID, ProviderName: p.Name, Claims: who.ownClaims(), Lists: seen, Email: who.Email, Groups: []string{}, GroupsByHand: []string{}}

	plan, err := s.planSignIn(ctx, p, who)
	switch {
	case errors.Is(err, ErrAwaitingApproval):
		result.Outcome = OutcomeWaits
	case err != nil:
		result.Outcome = OutcomeRefused
		for _, refusal := range refusals {
			if errors.Is(err, refusal.err) {
				result.Reason = refusal.code
				return result, nil
			}
		}
		return nil, err
	case plan.user.ID == 0 && plan.user.AwaitingApproval:
		result.Outcome = OutcomeWaits
	case plan.user.ID == 0:
		result.Outcome = OutcomeNewAccount
	case plan.connects:
		result.Outcome = OutcomeConnects
	default:
		result.Outcome = OutcomeSignsIn
	}
	if plan.user.ID != 0 {
		result.Email, result.RoleBefore = plan.user.Email, plan.user.Role
	}
	result.Role, result.LastAdmin = plan.role, plan.lastAdmin
	return result, s.nameGroups(ctx, plan, result)
}

func (s *Service) nameGroups(ctx context.Context, plan *signInPlan, result *SignInTest) error {
	if s.groups == nil {
		return nil
	}
	groups, err := s.groups.List(ctx)
	if err != nil {
		return err
	}
	byHand := map[uint]bool{}
	if plan.user.ID != 0 {
		ids, err := s.groups.ListGroupIDsByHand(ctx, plan.user.ID)
		if err != nil {
			return err
		}
		for _, id := range ids {
			byHand[id] = true
		}
	}
	given := map[uint]bool{}
	for _, id := range plan.groups {
		given[id] = true
	}
	for _, group := range groups {
		switch {
		case byHand[group.ID]:
			result.GroupsByHand = append(result.GroupsByHand, group.Name)
		case given[group.ID]:
			result.Groups = append(result.Groups, group.Name)
		}
	}
	return nil
}
