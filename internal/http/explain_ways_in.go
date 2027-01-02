package http

import (
	"context"
	stdhttp "net/http"
	"slices"
	"strings"
	"time"

	"portlyn/internal/access"
	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
)

// visitNow is what the checks before the ways in have found out.
type visitNow struct {
	rule   string
	closed bool
	at     time.Time
	device *domain.Client
}

// explainWaysIn comes after everything that holds for all visitors. Which proof
// counts is decided by the same code as in the proxy, here they only get a line.
func (s *Server) explainWaysIn(ctx context.Context, e *explanation, item *domain.Service, req explainRequest, now visitNow) {
	terms, group := access.Of(*item)
	if group != nil {
		e.add("service_group", "info", "Access is set in the service group "+group.Name+".")
	}
	if now.closed {
		terms = terms.ForAccounts()
	}
	terms = terms.WithRule(now.rule)
	var (
		certificateProblem string
		wrongKey           string
		account            access.Person
		signIn             bool
		device             string
	)
	// Whoever gets further did not need the certificate.
	doneWithoutCertificate := func() {
		if certificateProblem != "" {
			e.add("client_certificate", "info", certificateProblem)
			certificateProblem = ""
		}
	}
	decision := terms.Decide(access.Proofs{
		Certificate: func() access.Certificate {
			result, name := s.testedCertificate(ctx, req.ClientCertificateID)
			certificateProblem = certificateProblems[result.Reason]
			if result.Reason == "" {
				e.add("client_certificate", "ok", "Client certificate "+name+" is valid.")
			}
			return access.Certificate{Valid: result.Reason == "", Person: access.Person{User: result.User, GroupIDs: result.GroupIDs}}
		},
		Key: func() access.KeyAnswer {
			doneWithoutCertificate()
			if req.ServiceKeyID == 0 {
				return access.NoKey
			}
			name := ""
			if name, wrongKey = s.testedKey(ctx, item, req, now.at); wrongKey != "" {
				return access.KeyRefused
			}
			e.add("service_key", "ok", "Key "+name+" is valid.")
			return access.KeyOpens
		},
		Link: func() bool {
			if req.SharedLink {
				doneWithoutCertificate()
			}
			return req.SharedLink
		},
		Entered: func() bool {
			doneWithoutCertificate()
			if terms.Method == domain.AccessMethodPIN {
				e.add("access_method", "info", "The visitor has to enter the PIN.")
			} else {
				e.add("access_method", "info", "The visitor has to enter a code sent by email.")
			}
			return true
		},
		Account: func() (access.Person, bool) {
			doneWithoutCertificate()
			signIn = true
			account = s.testedPerson(ctx, strings.TrimSpace(req.UserEmail))
			return account, account.User != nil && account.User.Active
		},
		Device: func() (access.Person, bool) {
			person, ok := proxy.PersonOfDevice(ctx, s.auth, now.device)
			if ok {
				device = now.device.Name
			}
			return person, ok
		},
	})

	if req.ServiceKeyID != 0 && terms.AccountsOnly && decision.Refusal != access.NeedsCertificate {
		if decision.Allowed() {
			e.add("service_key", "info", closedWay("Keys", item))
		} else {
			e.check("service_key", "deny_service_key", false, "", closedWay("Keys", item))
			signIn = signIn && req.UserEmail != ""
		}
	}
	if req.SharedLink && terms.AccountsOnly && decision.Refusal != access.NeedsCertificate {
		e.add("shared_link", "info", closedWay("Shared links", item))
	}
	if signIn {
		e.add("access_mode", "info", "Access mode is "+terms.Policy.AccessMode+", user authentication required.")
		s.explainPerson(e, account, device)
	}
	if terms.Method == domain.AccessMethodOIDCOnly && account.User != nil && account.User.Active {
		e.check("single_sign_on", "deny_not_sso", decision.Refusal != access.NeedsSignIn,
			"User signs in with single sign-on.", "User does not sign in with single sign-on.")
	}
	switch decision.Refusal {
	case "":
		switch decision.Way {
		case access.WayLink:
			e.add("shared_link", "ok", "The visitor came with a shared link.")
		case access.WayPublic:
			e.add("access_mode", "ok", "Access mode is public, no user authentication required.")
		}
		if through := terms.Policy.AccessThrough(decision.Person.User, decision.Person.GroupIDs); terms.Policy.AccessMode == domain.AccessModeRestricted && through != "" {
			e.add("restricted_policy", "ok", map[string]string{
				domain.AccessThroughRole:  "User role '" + decision.Person.User.Role + "' matches an allowed role.",
				domain.AccessThroughGroup: "User is in a group allowed for this service.",
				domain.AccessDirect:       "User is allowed for this service directly.",
			}[through])
		}
	case access.NeedsCertificate:
		e.check("client_certificate", "deny_client_certificate", false, "", certificateProblem)
	case access.WrongKey:
		e.check("service_key", "deny_service_key", false, "", wrongKey)
	case access.NotAllowed:
		if signIn {
			e.check("restricted_policy", "deny_restricted_policy", false, "", "Neither the role nor a group of the user is allowed, nor the user directly.")
		} else if terms.CertificateDemand() == domain.ClientCertOnly {
			e.check("client_certificate", "deny_client_certificate", false, "", "The client certificate belongs to nobody who is allowed.")
		} else {
			e.check("restricted_policy", "deny_restricted_policy", false, "", "Only some people get in, and nobody signs in here with an account.")
		}
	case access.Unsupported:
		e.check("access_mode", "deny_unsupported", false, "", "Access mode "+terms.Policy.AccessMode+" is not known.")
	}
}

func closedWay(what string, item *domain.Service) string {
	if item.IsTerminal() {
		return what + " do not open SSH and VNC services."
	}
	return what + " do not work during a lockdown."
}

func (s *Server) explainPerson(e *explanation, account access.Person, device string) {
	switch {
	case device != "":
		e.add("user_resolved", "ok", "The device "+device+" signs its person in.")
	case account.User == nil:
		e.check("user_resolved", "deny_unauthenticated", false, "", "Provide a user_email to evaluate authenticated access.")
	default:
		e.add("user_resolved", "ok", "User found: "+account.User.Email+" (role="+account.User.Role+")")
		if !account.User.Active {
			e.check("user_active", "deny_inactive_user", false, "", "User account is inactive.")
		}
	}
}

// testedPerson counts every provider the user is connected with.
func (s *Server) testedPerson(ctx context.Context, email string) access.Person {
	if email == "" {
		return access.Person{}
	}
	user, err := s.users.GetByEmail(ctx, email)
	if err != nil {
		return access.Person{}
	}
	groupIDs, err := s.groups.ListGroupIDsForUser(ctx, user.ID)
	if err != nil {
		s.logger.Warn("the groups of a user could not be read", "user_id", user.ID, "error", err)
	}
	return access.Person{User: user, GroupIDs: groupIDs, Providers: s.auth.ConnectedProviders(ctx, user.ID)}
}

func (s *Server) testedKey(ctx context.Context, item *domain.Service, req explainRequest, at time.Time) (name, problem string) {
	keys, err := s.serviceKeys().ListByServiceID(ctx, item.ID)
	if err != nil {
		return "", "The key cannot be read."
	}
	index := slices.IndexFunc(keys, func(key domain.ServiceKey) bool { return key.ID == req.ServiceKeyID })
	switch {
	case index < 0:
		return "", "The key does not belong to the service."
	case keys[index].Expired(at):
		return "", "The key has expired."
	case !proxy.KeyCovers(keys[index], []string{strings.ToUpper(firstNonEmpty(req.Method, stdhttp.MethodGet))}, firstNonEmpty(strings.TrimSpace(req.Path), "/")):
		return "", "The key is not for this path or method."
	}
	return keys[index].Name, ""
}

var certificateProblems = map[string]string{
	clientcert.Missing:  "No client certificate is sent.",
	clientcert.Unknown:  "The client certificate is not known.",
	clientcert.Expired:  "The client certificate has expired.",
	clientcert.Revoked:  "The client certificate is revoked.",
	clientcert.Inactive: "The person of the client certificate is deactivated.",
}

func (s *Server) testedCertificate(ctx context.Context, id uint) (clientcert.Result, string) {
	if id == 0 {
		return clientcert.Result{Reason: clientcert.Missing}, ""
	}
	item, err := s.clientCerts.GetByID(ctx, id)
	if err != nil {
		return clientcert.Result{Reason: clientcert.Unknown}, ""
	}
	checker := clientcert.Checker{Certificates: s.clientCerts, Users: s.users, Groups: s.groups, Logger: s.logger}
	return checker.CheckKnown(ctx, item, false), item.Name
}
