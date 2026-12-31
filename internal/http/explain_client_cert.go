package http

import (
	"context"
	"strings"

	"portlyn/internal/clientcert"
	"portlyn/internal/domain"
	"portlyn/internal/proxy"
)

// explainClientCert tells whether the certificate settles who the visitor is.
func (s *Server) explainClientCert(ctx context.Context, e *explanation, demand string, policy domain.AccessPolicy, id uint, link bool) bool {
	const step, decision = "client_certificate", "deny_client_certificate"
	if demand == "" {
		return false
	}
	result := clientcert.Result{Reason: clientcert.Missing}
	name := ""
	if id != 0 {
		result.Reason = clientcert.Unknown
		if item, err := s.clientCerts.GetByID(ctx, id); err == nil {
			checker := clientcert.Checker{Certificates: s.clientCerts, Users: s.users, Groups: s.groups, Logger: s.logger}
			result, name = checker.CheckKnown(ctx, item, false), item.Name
		}
	}
	allowed := policy.AccessMode != domain.AccessModeRestricted || proxy.AllowedByRestrictedPolicy(result.User, result.GroupIDs, policy)
	problem := map[string]string{
		clientcert.Missing:  "No client certificate is sent.",
		clientcert.Unknown:  "The client certificate is not known.",
		clientcert.Expired:  "The client certificate has expired.",
		clientcert.Revoked:  "The client certificate is revoked.",
		clientcert.Inactive: "The person of the client certificate is deactivated.",
	}[result.Reason]
	valid := "Client certificate " + strings.TrimSpace(name) + " is valid."

	switch demand {
	case domain.ClientCertRequired:
		e.check(step, decision, result.Reason == "", valid, problem)
		return false
	case domain.ClientCertAccepted:
		if result.Reason != "" {
			e.add(step, "info", problem)
			return false
		}
		if !allowed {
			e.add(step, "info", "The client certificate belongs to nobody who is allowed.")
			return false
		}
		e.add(step, "ok", valid)
		return true
	}
	if result.Reason != "" && link {
		e.add(step, "info", problem)
		return false
	}
	e.check(step, decision, result.Reason == "", valid, problem)
	if result.Reason == "" && !allowed {
		e.check(step, decision, false, "", "The client certificate belongs to nobody who is allowed.")
	}
	return true
}
