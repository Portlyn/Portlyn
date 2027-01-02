// Package access decides who gets into a service. The proxy, open terminals, the
// list of apps and the access tester all ask here.
package access

import (
	"maps"
	"slices"
	"strings"

	"portlyn/internal/domain"
)

// Terms is what a service asks of its visitors. Whatever holds for everybody,
// like networks and hours, is checked before.
type Terms struct {
	Policy domain.AccessPolicy
	Method string
	Config domain.JSONObject
	// AccountsOnly holds for SSH and VNC, and for the rest during a lockdown.
	// Keys, links, PINs, codes and devices do not count then.
	AccountsOnly bool
	// SkipsSignIn is set by a rule that lets people in.
	SkipsSignIn bool
	// DeviceSignIn lets devices in the tunnel stand for their person.
	DeviceSignIn bool
}

// Of returns the terms a service has by its settings, and the service group they
// come from.
func Of(service domain.Service) (Terms, *domain.ServiceGroup) {
	policy, method, config, group := chosen(service)
	return Given(service, policy, method, config), group
}

// Mode is the access mode a service has itself, without its group.
func Mode(service domain.Service) string {
	return withLegacy(domain.AccessPolicy{AccessMode: service.AccessMode}, service.AuthPolicy).AccessMode
}

// Given is for terms that were already read from the settings.
func Given(service domain.Service, policy domain.AccessPolicy, method string, config domain.JSONObject) Terms {
	terms := Terms{Policy: withLegacy(policy, service.AuthPolicy), Method: normalizedMethod(method), Config: clone(config), DeviceSignIn: !service.DeviceSignInDisabled}
	if service.IsTerminal() {
		return terms.ForAccounts()
	}
	return terms
}

// ForAccounts is what is left during a lockdown, and always for SSH and VNC. The
// certificate of a device does not replace the sign-in, but stays necessary
// where it was.
func (t Terms) ForAccounts() Terms {
	t.AccountsOnly, t.SkipsSignIn, t.Config = true, false, clone(t.Config)
	switch t.CertificateDemand() {
	case domain.ClientCertAccepted:
		delete(t.Config, domain.ClientCertKey)
	case domain.ClientCertOnly:
		t.Config[domain.ClientCertKey] = domain.ClientCertRequired
	}
	if t.public() {
		t.Policy.AccessMode = domain.AccessModeAuthenticated
	}
	if t.Method != domain.AccessMethodOIDCOnly {
		t.Method = domain.AccessMethodSession
	}
	return t
}

// WithRule adds what the access rule that matches says.
func (t Terms) WithRule(action string) Terms {
	switch action {
	case domain.AccessRuleAllow:
		t.SkipsSignIn = !t.AccountsOnly
	case domain.AccessRuleAuthenticate:
		if t.public() {
			t.Policy.AccessMode = domain.AccessModeAuthenticated
		}
	}
	return t
}

func (t Terms) CertificateDemand() string {
	return domain.ClientCertDemand(t.Method, t.Config)
}

// AsksToSignIn is false for services that may still ask for a certificate.
func (t Terms) AsksToSignIn() bool {
	return !t.public() || t.Method != domain.AccessMethodSession
}

// LimitedToPeople is true where naming one more person makes a difference.
func (t Terms) LimitedToPeople() bool {
	return t.Policy.AccessMode == domain.AccessModeRestricted &&
		(t.Method == domain.AccessMethodSession || t.Method == domain.AccessMethodOIDCOnly || t.Method == domain.AccessMethodClientCert)
}

func (t Terms) public() bool {
	mode := strings.TrimSpace(t.Policy.AccessMode)
	return mode == "" || mode == domain.AccessModePublic
}

func chosen(service domain.Service) (domain.AccessPolicy, string, domain.JSONObject, *domain.ServiceGroup) {
	if !service.UseGroupPolicy {
		return domain.AccessPolicy{
			AccessMode:           service.AccessMode,
			AllowedRoles:         service.AllowedRoles,
			AllowedGroups:        service.AllowedGroups,
			AllowedServiceGroups: service.AllowedServiceGroups,
			AllowedUsers:         service.AllowedUsers,
		}, service.AccessMethod, service.AccessMethodConfig, nil
	}
	groups := slices.Clone(service.ServiceGroups)
	slices.SortFunc(groups, func(a, b domain.ServiceGroup) int { return int(a.ID) - int(b.ID) })
	for _, group := range groups {
		if strings.TrimSpace(group.DefaultAccessPolicy.AccessMode) == "" && strings.TrimSpace(group.AccessMethod) == "" {
			continue
		}
		method, config := group.AccessMethod, group.AccessMethodConfig
		if strings.TrimSpace(service.AccessMethod) != "" {
			method, config = service.AccessMethod, service.AccessMethodConfig
		}
		return group.DefaultAccessPolicy.AlsoFor(service.AllowedUsers), method, config, &group
	}
	return domain.AccessPolicy{}, service.AccessMethod, service.AccessMethodConfig, nil
}

// withLegacy reads the setting that came before access modes.
func withLegacy(policy domain.AccessPolicy, legacy string) domain.AccessPolicy {
	if strings.TrimSpace(policy.AccessMode) != "" {
		return policy
	}
	switch legacy {
	case domain.AuthPolicyPublic:
		policy.AccessMode = domain.AccessModePublic
	case domain.AuthPolicyAdminOnly:
		policy.AccessMode = domain.AccessModeRestricted
		policy.AllowedRoles = domain.JSONStringSlice{domain.RoleAdmin}
	default:
		policy.AccessMode = domain.AccessModeAuthenticated
	}
	return policy
}

func normalizedMethod(value string) string {
	switch method := strings.TrimSpace(value); method {
	case domain.AccessMethodOIDCOnly, domain.AccessMethodPIN, domain.AccessMethodEmailCode, domain.AccessMethodClientCert:
		return method
	default:
		return domain.AccessMethodSession
	}
}

func clone(config domain.JSONObject) domain.JSONObject {
	if len(config) == 0 {
		return domain.JSONObject{}
	}
	return maps.Clone(config)
}
