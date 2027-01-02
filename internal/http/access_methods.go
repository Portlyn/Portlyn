package http

import (
	"fmt"
	"strings"

	"portlyn/internal/access"
	"portlyn/internal/acme"
	"portlyn/internal/auth"
	"portlyn/internal/domain"
)

func normalizeOptionalAccessMethod(value string) string {
	switch strings.TrimSpace(value) {
	case "", domain.AccessMethodSession:
		return strings.TrimSpace(value)
	case domain.AccessMethodOIDCOnly:
		return domain.AccessMethodOIDCOnly
	case domain.AccessMethodPIN:
		return domain.AccessMethodPIN
	case domain.AccessMethodEmailCode:
		return domain.AccessMethodEmailCode
	case domain.AccessMethodClientCert:
		return domain.AccessMethodClientCert
	default:
		return ""
	}
}

func derefAccessMethodConfig(value *accessMethodConfigRequest) accessMethodConfigRequest {
	if value == nil {
		return accessMethodConfigRequest{}
	}
	return *value
}

func buildAccessMethodConfig(method string, req accessMethodConfigRequest, existing domain.JSONObject) domain.JSONObject {
	method = proxyMethod(method)
	out := cloneJSONObject(existing)
	switch method {
	case domain.AccessMethodPIN:
		pin := strings.TrimSpace(req.PIN)
		if pin != "" {
			hash, err := auth.HashPassword(pin)
			if err == nil {
				out["pin_hash"] = hash
			}
		}
		if hint := strings.TrimSpace(req.Hint); hint != "" {
			out["hint"] = hint
		} else {
			delete(out, "hint")
		}
	case domain.AccessMethodEmailCode:
		if hint := strings.TrimSpace(req.Hint); hint != "" {
			out["hint"] = hint
		} else {
			delete(out, "hint")
		}
		if allowed := strings.TrimSpace(req.AllowedEmailDomain); allowed != "" {
			out["allowed_email_domain"] = strings.TrimPrefix(strings.ToLower(allowed), "@")
		} else {
			delete(out, "allowed_email_domain")
		}
		if allowedEmails := normalizeAllowedEmails(req.AllowedEmails); len(allowedEmails) > 0 {
			out["allowed_emails"] = allowedEmails
		} else {
			delete(out, "allowed_emails")
		}
	case domain.AccessMethodOIDCOnly:
		out = keepClientCert(providerChoice(req.ProviderIDs), existing)
	default:
		out = keepClientCert(domain.JSONObject{}, existing)
	}
	setClientCert(out, method, req.ClientCert)
	return out
}

func keepClientCert(config, existing domain.JSONObject) domain.JSONObject {
	if value, ok := existing[domain.ClientCertKey]; ok {
		config[domain.ClientCertKey] = value
	}
	return config
}

func setClientCert(config domain.JSONObject, method string, value *string) {
	if method == domain.AccessMethodClientCert || value != nil && *value == "" {
		delete(config, domain.ClientCertKey)
	} else if value != nil {
		config[domain.ClientCertKey] = *value
	}
}

func sanitizeAccessMethodConfig(method string, value domain.JSONObject) domain.JSONObject {
	method = proxyMethod(method)
	out := domain.JSONObject{}
	switch method {
	case domain.AccessMethodPIN:
		if pinHash := strings.TrimSpace(stringValueFromAny(value["pin_hash"])); pinHash != "" {
			out["pin_configured"] = true
		}
		if hint := strings.TrimSpace(stringValueFromAny(value["hint"])); hint != "" {
			out["hint"] = hint
		}
	case domain.AccessMethodEmailCode:
		if hint := strings.TrimSpace(stringValueFromAny(value["hint"])); hint != "" {
			out["hint"] = hint
		}
		if allowed := strings.TrimSpace(stringValueFromAny(value["allowed_email_domain"])); allowed != "" {
			out["allowed_email_domain"] = strings.TrimPrefix(strings.ToLower(allowed), "@")
		}
		if allowedEmails := stringSliceFromAny(value["allowed_emails"]); len(allowedEmails) > 0 {
			out["allowed_emails"] = normalizeAllowedEmails(allowedEmails)
		}
	case domain.AccessMethodOIDCOnly:
		out = providerChoice(domain.ProviderIDs(value))
	}
	if demand := domain.ClientCertDemand(method, value); demand != "" && demand != domain.ClientCertOnly {
		out[domain.ClientCertKey] = demand
	}
	return out
}

// auditedService is a service for the audit log. The hash of a short PIN is as
// good as the PIN, and webhooks pass the log on.
func auditedService(item domain.Service) domain.Service {
	item.AccessMethodConfig = sanitizeAccessMethodConfig(item.AccessMethod, item.AccessMethodConfig)
	groups := make([]domain.ServiceGroup, 0, len(item.ServiceGroups))
	for _, group := range item.ServiceGroups {
		groups = append(groups, auditedServiceGroup(group))
	}
	item.ServiceGroups = groups
	return item
}

func auditedServiceGroup(item domain.ServiceGroup) domain.ServiceGroup {
	item.AccessMethodConfig = sanitizeAccessMethodConfig(item.AccessMethod, item.AccessMethodConfig)
	services := make([]domain.Service, 0, len(item.Services))
	for _, service := range item.Services {
		services = append(services, auditedService(service))
	}
	item.Services = services
	return item
}

func providerChoice(ids []uint) domain.JSONObject {
	if len(ids) == 0 {
		return domain.JSONObject{}
	}
	return domain.JSONObject{"provider_ids": ids}
}

func publicAccessMethodConfig(method string, value domain.JSONObject) domain.JSONObject {
	method = proxyMethod(method)
	out := domain.JSONObject{}
	switch method {
	case domain.AccessMethodPIN:
		if pinHash := strings.TrimSpace(stringValueFromAny(value["pin_hash"])); pinHash != "" {
			out["pin_configured"] = true
		}
		if hint := strings.TrimSpace(stringValueFromAny(value["hint"])); hint != "" {
			out["hint"] = hint
		}
	case domain.AccessMethodEmailCode:
		if hint := strings.TrimSpace(stringValueFromAny(value["hint"])); hint != "" {
			out["hint"] = hint
		}
		if domainPresent := strings.TrimSpace(stringValueFromAny(value["allowed_email_domain"])); domainPresent != "" {
			out["domain_restricted"] = true
		}
		if allowedEmails := stringSliceFromAny(value["allowed_emails"]); len(allowedEmails) > 0 {
			out["email_restricted"] = true
		}
	}
	return out
}

func serviceResponse(item domain.Service, health serviceHealthInfo, cert acme.CertInfo) map[string]any {
	terms, inheritedFrom := access.Of(item)
	riskScore, riskReasons := serviceRiskAssessment(item, terms.Policy.AccessMode, terms.Method, terms.Config, nil)
	riskScore, riskReasons = applyCertRisk(riskScore, riskReasons, cert)
	return map[string]any{
		"id":                             item.ID,
		"name":                           item.Name,
		"kind":                           item.Kind(),
		"enabled":                        item.Enabled,
		"domain_id":                      item.DomainID,
		"domain":                         item.Domain,
		"subdomain":                      item.Subdomain,
		"hostname":                       domain.ServiceHost(item),
		"path":                           item.Path,
		"target_url":                     item.TargetURL,
		"tls_mode":                       item.TLSMode,
		"tls":                            serviceTLSResponse(item),
		"pass_host_header":               item.PassHostHeader,
		"upstream_skip_verify":           item.UpstreamSkipVerify,
		"upstream_ca_configured":         strings.TrimSpace(item.UpstreamCAPEM) != "",
		"upstream_server_name":           item.UpstreamServerName,
		"delivery":                       item.Delivery,
		"auth_policy":                    item.AuthPolicy,
		"access_mode":                    item.AccessMode,
		"allowed_roles":                  item.AllowedRoles,
		"allowed_groups":                 item.AllowedGroups,
		"allowed_service_groups":         item.AllowedServiceGroups,
		"allowed_users":                  item.AllowedUsers,
		"access_policy":                  accessPolicyResponse(item),
		"use_group_policy":               item.UseGroupPolicy,
		"access_method":                  normalizeOptionalAccessMethod(item.AccessMethod),
		"access_method_config":           sanitizeAccessMethodConfig(item.AccessMethod, item.AccessMethodConfig),
		"effective_access_mode":          terms.Policy.AccessMode,
		"effective_access_method":        terms.Method,
		"effective_access_method_config": sanitizeAccessMethodConfig(terms.Method, terms.Config),
		"access_message":                 strings.TrimSpace(item.AccessMessage),
		"service_groups":                 serviceGroupsResponse(item.ServiceGroups),
		"inherited_from_group":           serviceGroupBrief(inheritedFrom),
		"service_overrides_group":        strings.TrimSpace(item.AccessMethod) != "",
		"risk_score":                     riskScore,
		"risk_reasons":                   riskReasons,
		"active_cert_source":             cert.Source,
		"active_cert_issuer":             cert.Issuer,
		"active_cert_expires":            cert.ExpiresAt,
		"active_cert_is_bootstrap":       cert.IsBootstrap,
		"active_cert_days_remaining":     cert.DaysRemaining,
		"ip_allowlist":                   item.IPAllowlist,
		"ip_blocklist":                   item.IPBlocklist,
		"allowed_countries":              item.AllowedCountries,
		"blocked_countries":              item.BlockedCountries,
		"blocked_asns":                   item.BlockedASNs,
		"access_windows":                 item.AccessWindows,
		"access_rules":                   item.AccessRules,
		"login_hosts":                    item.LoginHosts,
		"stays_open":                     item.StaysOpen,
		"devices_only":                   item.DevicesOnly,
		"device_sign_in_disabled":        item.DeviceSignInDisabled,
		"node_id":                        item.NodeID,
		"targets":                        targetsResponse(item, health),
		"spread_targets":                 item.SpreadTargets,
		"health_path":                    item.HealthPath,
		"health_status":                  item.HealthStatus,
		"health_interval":                item.HealthInterval,
		"last_deployed_at":               item.LastDeployedAt,
		"deployment_revision":            item.DeploymentRevision,
		"service_status":                 health.Status,
		"service_status_error":           health.Error,
		"service_status_checked_at":      health.CheckedAt,
		"service_status_since":           health.Since,
		"created_at":                     item.CreatedAt,
		"updated_at":                     item.UpdatedAt,
	}
}

func accessPolicyResponse(item domain.Service) map[string]any {
	return map[string]any{
		"access_mode":            item.AccessMode,
		"allowed_roles":          item.AllowedRoles,
		"allowed_groups":         item.AllowedGroups,
		"allowed_service_groups": item.AllowedServiceGroups,
		"allowed_users":          item.AllowedUsers,
	}
}

func serviceTLSResponse(item domain.Service) map[string]any {
	return map[string]any{
		"edge": item.TLSMode,
		"upstream": map[string]any{
			"scheme":      upstreamScheme(item.TargetURL),
			"skip_verify": item.UpstreamSkipVerify,
			"ca_pinned":   strings.TrimSpace(item.UpstreamCAPEM) != "",
			"server_name": upstreamServerName(item),
		},
	}
}

func upstreamScheme(targetURL string) string {
	raw := strings.TrimSpace(targetURL)
	if i := strings.Index(raw, "://"); i > 0 {
		return strings.ToLower(raw[:i])
	}
	return ""
}

func serviceGroupsResponse(items []domain.ServiceGroup) []map[string]any {
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		response = append(response, serviceGroupResponse(item))
	}
	return response
}

func serviceGroupResponse(item domain.ServiceGroup) map[string]any {
	return map[string]any{
		"id":                    item.ID,
		"name":                  item.Name,
		"description":           item.Description,
		"default_access_policy": item.DefaultAccessPolicy,
		"access_method":         normalizeOptionalAccessMethod(item.AccessMethod),
		"access_method_config":  sanitizeAccessMethodConfig(item.AccessMethod, item.AccessMethodConfig),
		"access_rules":          append(domain.AccessRuleList{}, item.AccessRules...),
		"services":              serviceGroupServices(item.Services),
		"service_count":         len(item.Services),
		"created_at":            item.CreatedAt,
		"updated_at":            item.UpdatedAt,
	}
}

func serviceGroupServices(items []domain.Service) []map[string]any {
	response := make([]map[string]any, 0, len(items))
	for _, item := range items {
		terms, inheritedFrom := access.Of(item)
		riskScore := riskScoreLabel(item, terms.Method)
		response = append(response, map[string]any{
			"id":                      item.ID,
			"name":                    item.Name,
			"domain_id":               item.DomainID,
			"domain":                  item.Domain,
			"subdomain":               item.Subdomain,
			"hostname":                domain.ServiceHost(item),
			"path":                    item.Path,
			"access_mode":             item.AccessMode,
			"access_method":           normalizeOptionalAccessMethod(item.AccessMethod),
			"effective_access_method": terms.Method,
			"inherited_from_group":    serviceGroupBrief(inheritedFrom),
			"risk_score":              riskScore,
		})
	}
	return response
}

func serviceRiskAssessment(item domain.Service, accessMode, method string, config domain.JSONObject, settings *domain.AppSettings) (string, []string) {
	score := 0
	reasons := make([]string, 0)
	demand := domain.ClientCertDemand(method, config)
	if accessMode == domain.AccessModePublic && (demand == "" || demand == domain.ClientCertAccepted) {
		score += 3
		reasons = append(reasons, "public access")
	}
	if accessMode == domain.AccessModeAuthenticated {
		score++
	}
	switch method {
	case domain.AccessMethodPIN:
		score += 2
		reasons = append(reasons, "shared pin access")
	case domain.AccessMethodEmailCode:
		score += 2
		reasons = append(reasons, "email code access")
	case domain.AccessMethodSession:
		score++
	}
	if len(item.IPAllowlist) == 0 && len(item.IPBlocklist) == 0 {
		score++
	}
	target := strings.ToLower(strings.TrimSpace(item.TargetURL + " " + item.Name + " " + item.Path))
	if strings.Contains(target, "/admin") || strings.Contains(target, "admin") || strings.Contains(target, ":22") || strings.Contains(target, ":5432") || strings.Contains(target, ":3306") {
		score += 2
		reasons = append(reasons, "admin-like target")
	}
	if settings != nil {
		if method == domain.AccessMethodOIDCOnly && !settings.OIDCEnabled {
			score += 2
			reasons = append(reasons, "oidc_only without active oidc")
		}
		if method == domain.AccessMethodEmailCode && (!settings.OTPEnabled || !settings.SMTPEnabled || strings.TrimSpace(settings.SMTPHost) == "") {
			score += 2
			reasons = append(reasons, "email code without smtp/otp")
		}
	}
	switch {
	case score >= 5:
		return "high", reasons
	case score >= 3:
		return "medium", reasons
	default:
		return "low", reasons
	}
}

func escalateRisk(label string) string {
	switch label {
	case "low":
		return "medium"
	case "medium":
		return "high"
	default:
		return "high"
	}
}

func applyCertRisk(label string, reasons []string, cert acme.CertInfo) (string, []string) {
	switch {
	case cert.IsBootstrap || cert.Source == acme.CertSourceBootstrap:
		reasons = append(reasons, "edge serving self-signed bootstrap certificate")
		return escalateRisk(label), reasons
	case cert.Source == acme.CertSourceNone:
		reasons = append(reasons, "no edge certificate available")
		return escalateRisk(label), reasons
	case cert.ExpiresAt != nil && cert.DaysRemaining <= 14:
		reasons = append(reasons, fmt.Sprintf("edge certificate expires in %dd", cert.DaysRemaining))
		if cert.DaysRemaining <= 7 {
			return escalateRisk(label), reasons
		}
		return label, reasons
	default:
		return label, reasons
	}
}

func riskScoreLabel(item domain.Service, method string) string {
	score, _ := serviceRiskAssessment(item, item.AccessMode, method, item.AccessMethodConfig, nil)
	return score
}

func serviceGroupBrief(item *domain.ServiceGroup) map[string]any {
	if item == nil {
		return nil
	}
	return map[string]any{
		"id":   item.ID,
		"name": item.Name,
	}
}

func stringValueFromAny(value any) string {
	if typed, ok := value.(string); ok {
		return typed
	}
	return ""
}

func stringSliceFromAny(value any) []string {
	switch typed := value.(type) {
	case []string:
		return typed
	case []any:
		out := make([]string, 0, len(typed))
		for _, item := range typed {
			if value := stringValueFromAny(item); strings.TrimSpace(value) != "" {
				out = append(out, value)
			}
		}
		return out
	default:
		return nil
	}
}

func normalizeAllowedEmails(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		normalized := strings.ToLower(strings.TrimSpace(value))
		if normalized == "" {
			continue
		}
		if _, ok := seen[normalized]; ok {
			continue
		}
		seen[normalized] = struct{}{}
		out = append(out, normalized)
	}
	return out
}

func cloneJSONObject(value domain.JSONObject) domain.JSONObject {
	if len(value) == 0 {
		return domain.JSONObject{}
	}
	out := make(domain.JSONObject, len(value))
	for key, item := range value {
		out[key] = item
	}
	return out
}

func proxyMethod(value string) string {
	terms, _ := access.Of(domain.Service{AccessMethod: value})
	return terms.Method
}
