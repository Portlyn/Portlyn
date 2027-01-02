package proxy

import (
	"net/http"

	"portlyn/internal/access"
	"portlyn/internal/domain"
	"portlyn/internal/store"
)

// letIn asks for whatever opens the service and answers the request itself when
// nothing does. The reason is then for the request log. Of the request it
// changes only what the log says about the certificate.
func (m *Manager) letIn(w http.ResponseWriter, r **http.Request, route *Route, key sentKey, path string, closed bool) (decision access.Decision, outcome, reason string) {
	req := *r
	if !route.Terms.SkipsSignIn && route.Terms.CertificateDemand() != "" && m.madeForAnotherHost(req) {
		writeProxyError(w, http.StatusMisdirectedRequest, misdirected, "this connection was made for another host")
		return decision, "denied", misdirected
	}

	certificate, keyOutcome, keyReason, status := "", "", "", http.StatusUnauthorized
	decision = route.Terms.Decide(access.Proofs{
		Certificate: func() access.Certificate {
			result := m.clientCertOf(req)
			*r, certificate = withClientCertName(req, result), result.Reason
			return access.Certificate{Valid: result.Reason == "", Person: access.Person{User: result.User, GroupIDs: result.GroupIDs}}
		},
		Key: func() access.KeyAnswer {
			var answer access.KeyAnswer
			answer, keyOutcome, keyReason = m.checkKey(w, req, route, key, path)
			return answer
		},
		Link:    func() bool { return m.openedBySharedLink(req, *route) },
		Entered: func() bool { return m.enteredBefore(req, *route) },
		Account: func() (access.Person, bool) {
			person, answer, ok := m.personOf(req)
			if !ok {
				status = answer
			}
			return person, ok
		},
		Device: func() (access.Person, bool) {
			if status != http.StatusUnauthorized {
				return access.Person{}, false
			}
			return m.personOfDevice(req)
		},
	})

	switch decision.Refusal {
	case "":
		if decision.Person.User == nil && (decision.Way == access.WayLink || decision.Way == access.WayCertificate) {
			decision.Person, _, _ = m.personOf(req)
		}
		return decision, "", ""
	case access.NeedsCertificate:
		refuseCertificate(w, req, *route, certificate)
		return decision, "denied", certificate
	case access.WrongKey:
		return decision, keyOutcome, keyReason
	case access.NotAllowed:
		if wantsHTML(req) {
			m.redirectToRouteForbidden(w, req, *route)
		} else {
			writeProxyError(w, http.StatusForbidden, "forbidden", "restricted service policy denied access")
		}
		return decision, "denied", "restricted_policy"
	case access.NeedsSignIn:
		if closed && key.value != "" && !key.inCookie && !wantsHTML(req) {
			writeProxyError(w, http.StatusServiceUnavailable, "lockdown", "keys do not work during a lockdown")
			return decision, "denied", refusedLockdown
		}
		redirected := m.askToSignIn(w, req, *route, status)
		if redirected || status == http.StatusUnauthorized && !wantsHTML(req) && !m.sentPortlynCredential(req) {
			return decision, "denied", "login_required"
		}
		return decision, "denied", "authz"
	default:
		writeProxyError(w, http.StatusForbidden, "forbidden", "unsupported access policy")
		return decision, "denied", "authz"
	}
}

// enteredBefore compares access given earlier with the settings of today.
func (m *Manager) enteredBefore(r *http.Request, route Route) bool {
	claims, err := m.auth.RouteAccessCookieClaims(r, route.ServiceID)
	return err == nil && m.grantStillHolds(claims.RouteGrant, route) && m.auth.VisitLasts(r.Context(), claims, m.visitor(r))
}

// personOf returns who is signed in, or the status that says why nobody is.
func (m *Manager) personOf(r *http.Request) (access.Person, int, bool) {
	var (
		person  access.Person
		session *domain.Session
		err     error
	)
	if host := normalizeHost(r.Host); m.isAdminHost(host) {
		person.User, person.GroupIDs, session, err = m.auth.AuthenticateRequest(r.Context(), r)
	} else {
		person.User, person.GroupIDs, session, err = m.auth.AuthenticateHostRequest(r.Context(), r, host)
	}
	if store.Trouble(err) != "" {
		return access.Person{}, http.StatusServiceUnavailable, false
	}
	if err != nil {
		return access.Person{}, http.StatusUnauthorized, false
	}
	if !m.auth.BootstrapAccessAllowed(r.Context(), person.User, session) {
		return access.Person{}, http.StatusForbidden, false
	}
	person.Providers = access.ProvidersOf(session)
	return person, http.StatusOK, true
}
