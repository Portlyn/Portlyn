package http

import (
	"maps"
	"reflect"
	"slices"
	"testing"

	"portlyn/internal/setup"
)

// setupTable says where the columns of a table are in the file: under their own
// name, under another one, or nowhere for a reason.
type setupTable struct {
	section string
	as      map[string]string
	out     map[string]string
}

const (
	outState    = "is what the hub notices while it runs"
	outPersonal = "belongs to one person, not to the setup"
	outToken    = "is only worth something with a secret that the hub shows once"
	outKey      = "is a key that stays on this hub"
	outHistory  = "is history"
)

// tablesNotInSetup are left out as a whole.
var tablesNotInSetup = map[string]string{
	"access_requests":          "is a question that waits for an answer",
	"api_tokens":               outToken,
	"app_shortcuts":            outPersonal,
	"audit_logs":               outHistory,
	"changes":                  outState,
	"certificate_sans":         "comes back with its certificate",
	"certificates":             "the hub gets them for domains and services, uploaded ones have a private key",
	"client_certificates":      "is a file on the device of a person, revoked ones stay with their hub",
	"clients":                  "the key of a device only exists on the device",
	"distributed_kvs":          outState,
	"distributed_locks":        outState,
	"invitations":              outToken,
	"join_guests":              outState,
	"join_link_ports":          "comes with its join link",
	"join_links":               outToken,
	"lockdowns":                "is an emergency, a file must neither start nor end it",
	"login_tokens":             outToken,
	"monitor_states":           outState,
	"node_addresses":           outState,
	"node_enrollment_tokens":   outToken,
	"schema_migrations":        outState,
	"service_exposure_reports": outState,
	"service_host_keys":        "is confirmed by a person who looks at the server",
	"service_keys":             outToken,
	"service_visits":           outHistory,
	"sessions":                 outState,
	"setup_file_entries":       "is about the file itself",
	"shared_links":             outToken,
	"sqlite_sequence":          outState,
	"stored_tls_certificates":  outKey,
	"terminal_sessions":        outState,
	"traffic_hours":            outHistory,
	"traffic_visitors":         outHistory,
	"uptime_hours":             outHistory,
	"user_credentials":         "a passkey only exists on the device",
	"user_identities":          "comes back when the person signs in with the provider",
}

var tablesInSetup = map[string]setupTable{
	"app_settings": {
		section: setup.Settings,
		as: map[string]string{
			"auth_login_o_id_c_label": "auth_login_oidc_label", "auth_route_o_id_c_label": "auth_route_oidc_label",
			"crowd_sec_enabled": "crowdsec_enabled", "crowd_sec_api_url": "crowdsec_api_url", "crowd_sec_api_key_encrypted": "crowdsec_api_key",
			"crowd_sec_poll_interval_secs": "crowdsec_poll_interval_secs", "update_check_disabled": "update_check_enabled",
			"request_log_disabled": "request_log_enabled", "geo_ip_db_path": "geoip_db_path", "tunnel_c_id_r": "tunnel_cidr",
		},
		out: map[string]string{
			"o_id_c_enabled": "moved to sign_in_providers", "o_id_c_issuer_url": "moved to sign_in_providers", "o_id_c_client_id": "moved to sign_in_providers",
			"o_id_c_client_secret": "moved to sign_in_providers", "o_id_c_redirect_url": "moved to sign_in_providers", "o_id_c_allowed_email_domains": "moved to sign_in_providers",
			"o_id_c_admin_role_claim_path": "moved to sign_in_providers", "o_id_c_admin_role_value": "moved to sign_in_providers", "o_id_c_provider_label": "moved to sign_in_providers",
			"o_id_c_allow_email_linking": "moved to sign_in_providers", "o_id_c_require_verified_email": "moved to sign_in_providers",
			"tunnel_server_private_key": outKey, "tunnel_server_public_key": outKey, "dashboard_temporary_host": outState,
		},
	},
	"nodes": {
		section: setup.Nodes,
		as:      map[string]string{"m_tls_cert_sha256": "mtls_cert_sha256"},
		out: map[string]string{
			"enrollment_token_id": outState, "heartbeat_endpoint": outState, "heartbeat_version": outState, "last_heartbeat_ip": outState, "last_heartbeat_code": outState,
			"last_heartbeat_error": outState, "heartbeat_failed_at": outState, "last_seen_at": outState, "last_heartbeat_at": outState, "version": outState, "status": outState,
			"load": outState, "bandwidth_in_kbps": outState, "bandwidth_out_kbps": outState, "heartbeat_token_hash": outKey, "wg_public_key": outKey, "wg_preshared_key": outKey,
			"wg_endpoint": outState, "wg_allowed_ips": "follows from the address in the tunnel", "wg_tunnel_ip": "the hub hands it out", "wg_last_handshake": outState,
			"wg_rx_bytes": outState, "wg_tx_bytes": outState, "local_networks": outState, "platform": outState, "tunnel_status": outState, "tunnel_revoked_at": outState,
		},
	},
	"container_hosts": {
		section: setup.Nodes,
		as:      map[string]string{"labels_allowed": dockerLabels, "node_id": "name"},
		out:     map[string]string{"hidden": "only tidies up a list"},
	},
	"named_networks": {section: setup.Networks, as: map[string]string{"node_id": "node"}},
	"users": {
		section: setup.Users,
		as:      map[string]string{"password_hash": "password"},
		out: map[string]string{
			"must_change_password": outPersonal, "mfa_enabled": outPersonal, "mfa_secret": outPersonal, "mfa_pending_secret": outPersonal, "mfa_recovery_codes": outPersonal,
			"mfa_pending_recovery_codes": outPersonal, "mfa_last_totp_counter": outPersonal, "auth_provider": "accounts of providers come back with the first sign-in",
			"auth_provider_ref": outPersonal, "auth_issuer": outPersonal, "display_name": outPersonal, "username": outPersonal, "webauthn_handle": outPersonal,
			"email_self_chosen": outState, "awaiting_approval": "whoever is in the file is approved", "language": outPersonal, "last_login_at": outState,
		},
	},
	"groups": {section: setup.Groups, out: map[string]string{"is_system_group": "those of the hub are always there"}},
	"group_memberships": {
		section: setup.Groups,
		as:      map[string]string{"group_id": "name", "user_id": "members"},
		out:     map[string]string{"provider_id": "members from a provider come back with their sign-in"},
	},
	"sign_in_providers": {
		section: setup.SignInProviders,
		out: map[string]string{
			"redirect_url": "only providers from before 1.8 have one", "end_session_url": "the provider tells it", "seen_values": outState, "last_tested_at": outState, "last_test_result": outState,
		},
	},
	"client_authorities": {
		section: setup.ClientAuthorities,
		out:     map[string]string{"key_encrypted": outKey, "uploaded": "the own authority stays with its list of revoked certificates", "expires_at": "is in the certificate"},
	},
	"dns_providers": {
		section: setup.DNSProviders,
		as:      map[string]string{"config_encrypted": "config"},
		out: map[string]string{
			"config_hint": outState, "last_tested_at": outState, "last_test_status": outState, "last_test_error": outState, "has_stored_secret": outState, "zones": outState,
			"supported_challenges": "follows from the type",
		},
	},
	"domains": {section: setup.Domains, as: map[string]string{"dns_provider_id": "dns_provider"}},
	"service_groups": {
		section: setup.ServiceGroups,
	},
	"service_group_memberships": {section: setup.Services, as: map[string]string{"service_id": "name", "service_group_id": "service_groups"}},
	"services": {
		section: setup.Services,
		as: map[string]string{
			"domain_id": "domain", "node_id": "node", "upstream_capem": "upstream_ca_pem", "access_mode": "access_policy", "allowed_roles": "access_policy",
			"allowed_groups": "access_policy", "allowed_service_groups": "access_policy", "allowed_users": "access_policy",
		},
		out: map[string]string{"auth_policy": "follows from access_policy", "last_deployed_at": outState, "deployment_revision": outState},
	},
	"service_targets": {
		section: setup.Services,
		as:      map[string]string{"service_id": "name", "position": "targets", "url": "targets", "node_id": "targets", "mac": "targets"},
		out:     map[string]string{"tunnel_port": outState, "woken_at": outState, "wake_missed": outState},
	},
	"service_containers": {
		section: setup.Services,
		as:      map[string]string{"service_id": "name", "node_id": "node", "name": "container", "port": "container", "target_url": "target_url"},
		out:     map[string]string{"by_label": "services of labels stay out", "fixed": "services of labels stay out", "paused": outState, "problem": outState, "seen_at": outState},
	},
	"port_forwards": {
		section: setup.Ports,
		as:      map[string]string{"node_id": "node"},
		out:     map[string]string{"tunnel_port": outState},
	},
	"audit_webhooks": {
		section: setup.Webhooks,
		as:      map[string]string{"secret_hashed": "secret"},
		out:     map[string]string{"secret_preview": outState, "last_fired_at": outState, "last_status": outState, "last_error": outState},
	},
}

func fieldsOfSetup(section string) []string {
	if section != setup.Settings {
		return SetupFieldOrder(section)
	}
	var names []string
	for _, field := range setupSettingFields() {
		names = append(names, field.name)
	}
	return names
}

// A new table or column has to go into the file or into the lists above, with
// the reason why it does not.
func TestTheSetupFileForgetsNothing(t *testing.T) {
	server := newSetupTestServer(t)
	migrator := server.db.Migrator()
	tables, err := migrator.GetTables()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range tables {
		table, inFile := tablesInSetup[name]
		if inFile == (tablesNotInSetup[name] != "") {
			t.Errorf("table %s: put it into the setup file or say why not", name)
		}
		if !inFile {
			continue
		}
		fields := fieldsOfSetup(table.section)
		columns, err := migrator.ColumnTypes(name)
		if err != nil {
			t.Fatal(err)
		}
		left := maps.Clone(table.as)
		if left == nil {
			left = map[string]string{}
		}
		maps.Copy(left, table.out)
		for _, column := range columns {
			_, listed := left[column.Name()]
			delete(left, column.Name())
			if slices.Contains([]string{"id", "created_at", "updated_at"}, column.Name()) || table.out[column.Name()] != "" {
				continue
			}
			field := column.Name()
			if listed {
				field = table.as[field]
			}
			if !slices.Contains(fields, field) {
				t.Errorf("%s.%s: put it into %s of the setup file or say why not", name, column.Name(), table.section)
			}
		}
		for column := range left {
			t.Errorf("%s.%s does not exist any more", name, column)
		}
	}
	for _, listed := range []([]string){slices.Collect(maps.Keys(tablesInSetup)), slices.Collect(maps.Keys(tablesNotInSetup))} {
		for _, name := range listed {
			if !slices.Contains(tables, name) {
				t.Errorf("table %s does not exist any more", name)
			}
		}
	}
}

// The API takes these, a file does not.
var requestFieldsNotInSetup = map[string]string{
	"nodes.last_seen_at":                 outState,
	"nodes.version":                      outState,
	"nodes.status":                       outState,
	"client_authorities.private_key_pem": outKey,
	"domains.auto_certificate":           "domains of a file always get theirs",
	"service_groups.service_ids":         "services name their groups",
	"services.node":                      "is the name for node_id",
	"services.clear_node_id":             "a missing node says the same",
	"services.auth_policy":               "follows from access_policy",
}

func TestTheSetupFileSaysWhatItRefuses(t *testing.T) {
	seen := map[string]bool{}
	for _, kind := range setupKinds {
		for _, name := range kind.skip {
			key := kind.section + "." + name
			seen[key] = true
			if requestFieldsNotInSetup[key] == "" {
				t.Errorf("%s: say why it is not in the setup file", key)
			}
		}
		for _, field := range requestFields(reflect.TypeOf(kind.request), func(*setupField) bool { return true }) {
			seen[kind.section+"."+field.name] = true
		}
	}
	for key := range requestFieldsNotInSetup {
		if !seen[key] {
			t.Errorf("%s does not exist any more", key)
		}
	}
}
