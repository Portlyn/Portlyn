package auth

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// signInPlan is what a sign-in would do. The test shows it, a real sign-in carries it out.
type signInPlan struct {
	user      *domain.User
	invited   *domain.Invitation
	identity  domain.UserIdentity
	connects  bool
	role      string
	lastAdmin bool // the provider would take the role away, but nobody else has it
	groups    []uint
}

func (s *Service) planSignIn(ctx context.Context, p *domain.SignInProvider, who *Identity) (*signInPlan, error) {
	plan := &signInPlan{}
	if strings.TrimSpace(who.Subject) == "" {
		return plan, ErrOIDCLinkDenied
	}
	if p.RequireVerifiedEmail && !who.EmailVerified {
		return plan, ErrOIDCEmailUnverified
	}
	if err := s.findAccount(ctx, p, who, plan); err != nil {
		return plan, err
	}
	plan.identity.Email = who.Email
	if err := s.planRights(ctx, p, who, plan); err != nil {
		return plan, err
	}
	switch {
	case plan.user.Active || plan.user.ID == 0:
		return plan, nil
	case plan.user.AwaitingApproval:
		return plan, ErrAwaitingApproval
	default:
		return plan, ErrInactiveUser
	}
}

func (s *Service) findAccount(ctx context.Context, p *domain.SignInProvider, who *Identity, plan *signInPlan) error {
	known, err := s.signInProviders.IdentityBySubject(ctx, p.ID, who.Subject)
	if err == nil {
		plan.identity = *known
		if plan.user, err = s.users.GetByID(ctx, known.UserID); err != nil {
			return err
		}
		// Accounts that their owners connected have an address from somewhere else.
		madeHere := plan.user.AuthProvider == domain.AuthProviderOIDC && plan.user.AuthProviderRef == who.Subject
		if madeHere && domainRefused(p, firstNonEmpty(who.Email, plan.user.Email)) {
			return ErrOIDCEmailBlocked
		}
		return nil
	}
	if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	plan.identity = domain.UserIdentity{ProviderID: p.ID, Subject: who.Subject}

	if who.Email != "" {
		user, err := s.users.GetByEmail(ctx, who.Email)
		if err == nil {
			plan.user, plan.connects = user, true
			if !who.EmailVerified || !p.LinkByEmail {
				return ErrOIDCLinkDenied
			}
			if domainRefused(p, who.Email) {
				return ErrOIDCEmailBlocked
			}
			// Nobody has checked that the address belongs to whoever knows the password.
			if user.EmailSelfChosen {
				return ErrOIDCLinkDenied
			}
			if _, err := s.signInProviders.IdentityOfUser(ctx, p.ID, user.ID); !errors.Is(err, store.ErrNotFound) {
				return errors.Join(ErrOIDCLinkDenied, err)
			}
			return nil
		}
		if !errors.Is(err, store.ErrNotFound) {
			return err
		}
	}

	if err := s.findInvitation(ctx, p, who, plan); err != nil {
		return err
	}
	switch {
	case plan.invited != nil:
	case p.Newcomers != domain.NewcomersEverybody && p.Newcomers != domain.NewcomersDomains:
		return ErrOIDCNoAccount
	case domainRefused(p, who.Email):
		return ErrOIDCEmailBlocked
	case who.Email == "":
		return ErrOIDCNoEmail
	}
	plan.user = &domain.User{
		Email:            who.Email,
		Role:             domain.RoleViewer,
		Active:           !p.ApproveNewcomers,
		AwaitingApproval: p.ApproveNewcomers,
		AuthProvider:     domain.AuthProviderOIDC,
		AuthProviderRef:  who.Subject,
		AuthIssuer:       p.IssuerURL,
		DisplayName:      displayNameOf(who),
		Username:         who.Username,
	}
	if plan.invited != nil {
		plan.user.Role, plan.user.Active, plan.user.AwaitingApproval = plan.invited.Role, true, false
		plan.user.DisplayName = firstNonEmpty(plan.invited.Name, plan.user.DisplayName)
	}
	return nil
}

// findInvitation protects an invited address like that of an account: only a
// provider that is trusted with addresses may give it to somebody.
func (s *Service) findInvitation(ctx context.Context, p *domain.SignInProvider, who *Identity, plan *signInPlan) error {
	if who.Email == "" {
		return nil
	}
	invitation, err := s.signInProviders.InvitationFor(ctx, who.Email, time.Now())
	switch {
	case errors.Is(err, store.ErrNotFound):
		return nil
	case err != nil:
		return err
	case !who.EmailVerified || !p.LinkByEmail:
		return ErrOIDCInvited
	case domainRefused(p, who.Email):
		return ErrOIDCEmailBlocked
	}
	plan.invited = invitation
	return nil
}

func domainRefused(p *domain.SignInProvider, email string) bool {
	return p.Newcomers == domain.NewcomersDomains && !slices.Contains(p.EmailDomains, emailDomain(email))
}

func (s *Service) planRights(ctx context.Context, p *domain.SignInProvider, who *Identity, plan *signInPlan) error {
	values := who.valuesFor(p.GroupsClaim)
	plan.role = plan.user.Role
	// Without a value to look for nobody would ever be an admin.
	if len(p.AdminValues) > 0 && p.GroupsClaim != "" && (s.fallbackOIDC.ManageRoles || (plan.user.ID == 0 && plan.invited == nil)) {
		plan.role = domain.RoleViewer
		if containsAny(values, p.AdminValues) {
			plan.role = domain.RoleAdmin
		}
	}
	if plan.user.ID != 0 && plan.user.Active && plan.user.Role == domain.RoleAdmin && plan.role != domain.RoleAdmin {
		others, err := s.users.CountActiveAdmins(ctx, &plan.user.ID)
		if err != nil {
			return err
		}
		if others == 0 {
			plan.role, plan.lastAdmin = domain.RoleAdmin, true
		}
	}
	return s.planGroups(ctx, p, values, plan)
}

func (s *Service) planGroups(ctx context.Context, p *domain.SignInProvider, values []string, plan *signInPlan) error {
	if s.groups == nil || len(p.GroupMappings) == 0 {
		return nil
	}
	existing, err := s.groups.List(ctx)
	if err != nil {
		return err
	}
	for _, mapping := range p.GroupMappings {
		exists := slices.ContainsFunc(existing, func(group domain.Group) bool { return group.ID == mapping.GroupID })
		if exists && containsAny(values, mapping.Values) && !slices.Contains(plan.groups, mapping.GroupID) {
			plan.groups = append(plan.groups, mapping.GroupID)
		}
	}
	return nil
}

func containsAny(values, wanted []string) bool {
	return slices.ContainsFunc(wanted, func(value string) bool { return value != "" && slices.Contains(values, value) })
}

func (s *Service) carryOut(ctx context.Context, plan *signInPlan, who *Identity) error {
	user := plan.user
	columns := map[string]any{}
	if user.ID != 0 {
		var err error
		if columns, err = s.profileChanges(ctx, user, who); err != nil {
			return err
		}
	}
	if user.Role != plan.role {
		slog.Warn("role changed by single sign-on", "user_id", user.ID, "old_role", user.Role, "new_role", plan.role)
		user.Role = plan.role
		columns["role"] = plan.role
	}
	if plan.lastAdmin {
		slog.Warn("single sign-on would remove the last admin, role kept", "user_id", user.ID)
	}
	err := s.signInProviders.Apply(ctx, store.SignIn{User: user, Columns: columns, Identity: plan.identity, Groups: plan.groups, Invitation: plan.invited})
	s.InvalidateUser(user.ID)
	return err
}

// profileChanges follows the provider for accounts it created. Accounts made here
// only get what is still empty.
func (s *Service) profileChanges(ctx context.Context, user *domain.User, who *Identity) (map[string]any, error) {
	columns := map[string]any{}
	owned := user.AuthProvider == domain.AuthProviderOIDC
	if name := displayNameOf(who); name != user.DisplayName && (owned || user.DisplayName == "") {
		user.DisplayName, columns["display_name"] = name, name
	}
	if who.Username != user.Username && (owned || user.Username == "") {
		user.Username, columns["username"] = who.Username, who.Username
	}
	if !owned || !who.EmailVerified || who.Email == "" || who.Email == user.Email {
		return columns, nil
	}
	if _, err := s.users.GetByEmail(ctx, who.Email); !errors.Is(err, store.ErrNotFound) {
		return columns, err
	}
	user.Email, columns["email"] = who.Email, who.Email
	return columns, nil
}

func displayNameOf(who *Identity) string {
	name, _, _ := strings.Cut(who.Email, "@")
	return firstNonEmpty(who.Name, who.Username, name)
}
