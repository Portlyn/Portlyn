package auth

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// invite writes an invitation for lena, which is who the provider signs in.
func (p *providerSetup) invite(t *testing.T, invitation domain.Invitation) *domain.Invitation {
	t.Helper()
	invitation.Email, invitation.TokenHash, invitation.ExpiresAt = "lena@example.com", "hash", time.Now().Add(time.Hour)
	if invitation.Role == "" {
		invitation.Role = domain.RoleViewer
	}
	if err := p.invitations().Create(context.Background(), &invitation, time.Now()); err != nil {
		t.Fatal(err)
	}
	return &invitation
}

func (p *providerSetup) invitations() *store.InvitationStore {
	return store.NewInvitationStore(p.db)
}

func TestAnInvitedPersonComesInThroughAProvider(t *testing.T) {
	ctx := context.Background()
	for name, settings := range map[string]domain.SignInProvider{
		"nobody new":    {Newcomers: domain.NewcomersNobody, LinkByEmail: true},
		"with approval": {Newcomers: domain.NewcomersEverybody, ApproveNewcomers: true, LinkByEmail: true},
		"their domain":  {Newcomers: domain.NewcomersDomains, EmailDomains: domain.JSONStringSlice{"example.com"}, LinkByEmail: true},
	} {
		t.Run(name, func(t *testing.T) {
			p := setUpProvider(t, settings)
			family := p.group(t, "Family")
			home := &domain.Domain{Name: "example.com", Type: "root"}
			if err := p.db.Create(home).Error; err != nil {
				t.Fatal(err)
			}
			photos := &domain.Service{Name: "Photos", DomainID: home.ID, Subdomain: "photos", AccessMode: domain.AccessModeRestricted}
			open := &domain.Service{Name: "Open", DomainID: home.ID, AccessMode: domain.AccessModeAuthenticated, Subdomain: "open"}
			for _, service := range []*domain.Service{photos, open} {
				if err := p.db.Create(service).Error; err != nil {
					t.Fatal(err)
				}
			}
			invitation := p.invite(t, domain.Invitation{Name: "Mum", GroupIDs: domain.JSONUintSlice{family}, ServiceIDs: domain.JSONUintSlice{photos.ID, open.ID, 99}})

			lena := p.mustSignIn(t).User
			if !lena.Active || lena.AwaitingApproval || lena.Role != domain.RoleViewer || lena.DisplayName != "Mum" || lena.EmailSelfChosen {
				t.Fatalf("%+v", lena)
			}
			if groups, err := p.service.groups.ListGroupIDsByHand(ctx, lena.ID); err != nil || !slices.Equal(groups, []uint{family}) {
				t.Fatalf("groups %v, %v", groups, err)
			}
			for service, want := range map[*domain.Service]int{photos: 1, open: 0} {
				if stored, err := store.NewServiceStore(p.db).GetByID(ctx, service.ID); err != nil || len(stored.AllowedUsers) != want {
					t.Fatalf("%s lets in %v, %v", service.Name, stored.AllowedUsers, err)
				}
			}
			if _, err := p.invitations().GetByID(ctx, invitation.ID); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("the invitation can be used again: %v", err)
			}
			if again := p.mustSignIn(t).User; again.ID != lena.ID {
				t.Fatalf("a second account: %+v", again)
			}
		})
	}
}

func TestWhoCannotUseAnInvitationThroughAProvider(t *testing.T) {
	for name, tt := range map[string]struct {
		settings domain.SignInProvider
		claims   map[string]any
		want     error
	}{
		"provider that is not trusted with addresses": {settings: domain.SignInProvider{Newcomers: domain.NewcomersEverybody}, want: ErrOIDCInvited},
		"address not confirmed":                       {settings: domain.SignInProvider{Newcomers: domain.NewcomersEverybody, LinkByEmail: true}, claims: map[string]any{"email_verified": false}, want: ErrOIDCInvited},
		"domain not allowed":                          {settings: domain.SignInProvider{Newcomers: domain.NewcomersDomains, EmailDomains: domain.JSONStringSlice{"example.org"}, LinkByEmail: true}, want: ErrOIDCEmailBlocked},
		"another address":                             {settings: domain.SignInProvider{Newcomers: domain.NewcomersNobody, LinkByEmail: true}, claims: map[string]any{"email": "max@example.com"}, want: ErrOIDCNoAccount},
	} {
		t.Run(name, func(t *testing.T) {
			p := setUpProvider(t, tt.settings)
			invitation := p.invite(t, domain.Invitation{Role: domain.RoleAdmin})
			for claim, value := range tt.claims {
				p.Claims[claim] = value
			}
			if _, err := p.signIn(t); !errors.Is(err, tt.want) {
				t.Fatalf("got %v, want %v", err, tt.want)
			}
			if users, err := p.users.List(context.Background()); err != nil || len(users) != 0 {
				t.Fatalf("accounts %v, %v", users, err)
			}
			if _, err := p.invitations().GetByID(context.Background(), invitation.ID); err != nil {
				t.Fatalf("the invitation is gone: %v", err)
			}
		})
	}
}

func TestAProviderThatDecidesAboutAdminsAlsoDoesForInvitations(t *testing.T) {
	for _, manages := range []bool{true, false} {
		p := setUpProvider(t, domain.SignInProvider{LinkByEmail: true, GroupsClaim: "groups", AdminValues: domain.JSONStringSlice{"admins"}})
		p.service.fallbackOIDC.ManageRoles = manages
		p.invite(t, domain.Invitation{Role: domain.RoleAdmin})
		want := domain.RoleAdmin
		if manages {
			want = domain.RoleViewer
		}
		if got := p.mustSignIn(t).User.Role; got != want {
			t.Errorf("manages roles %v: %s", manages, got)
		}
	}
}

func TestSingleSignOnTakesNoAddressThatNobodyChecked(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, domain.SignInProvider{Newcomers: domain.NewcomersEverybody, LinkByEmail: true})
	hash, err := HashPassword("known to a stranger")
	if err != nil {
		t.Fatal(err)
	}
	stranger := p.user(t, domain.User{Email: "max@example.com", PasswordHash: hash, MustChangePassword: true})
	if _, err := p.service.CompleteAccountSetup(ctx, stranger.ID, "lena@example.com", "known to a stranger"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.signIn(t); !errors.Is(err, ErrOIDCLinkDenied) {
		t.Fatalf("the account of a stranger was taken over: %v", err)
	}
	if err := p.users.UpdateColumns(ctx, stranger.ID, map[string]any{"email_self_chosen": false}); err != nil {
		t.Fatal(err)
	}
	if got := p.mustSignIn(t).User.ID; got != stranger.ID {
		t.Fatal("not linked")
	}
}

func TestRightsTakenAwayBySingleSignOnEndAtOnce(t *testing.T) {
	ctx := context.Background()
	p := setUpProvider(t, domain.SignInProvider{Newcomers: domain.NewcomersEverybody, GroupsClaim: "groups", AdminValues: domain.JSONStringSlice{"admins"}})
	p.service.cacheTTL = time.Minute
	p.user(t, domain.User{Email: "root@example.com", Role: domain.RoleAdmin})
	p.Claims["groups"] = []string{"admins"}
	laptop := p.mustSignIn(t)
	if user, _, _, err := p.service.AuthenticateAccessToken(ctx, laptop.Token); err != nil || user.Role != domain.RoleAdmin {
		t.Fatalf("not an admin before: %v %v", user, err)
	}
	invitation := &domain.Invitation{Name: "Accomplice", Role: domain.RoleAdmin, TokenHash: "hash", ExpiresAt: time.Now().Add(time.Hour), CreatedByID: &laptop.User.ID}
	if err := p.invitations().Create(ctx, invitation, time.Now()); err != nil {
		t.Fatal(err)
	}
	p.Claims["groups"] = []string{}
	p.mustSignIn(t)
	if user, _, _, err := p.service.AuthenticateAccessToken(ctx, laptop.Token); err != nil || user.Role != domain.RoleViewer {
		t.Fatalf("the other browser keeps the rights: %v %v", user, err)
	}
	if _, err := p.invitations().GetByID(ctx, invitation.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("the invitation still works: %v", err)
	}
}
