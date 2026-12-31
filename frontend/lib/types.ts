import type { ServiceDelivery } from "@/lib/service-delivery";
import type { OfferedProvider } from "@/lib/sign-in-providers";

export type UserRole = "admin" | "viewer";
export type AuthPolicy = "public" | "authenticated" | "admin_only";
export type AccessMode = "public" | "authenticated" | "restricted";
export type AccessMethod = "session" | "oidc_only" | "pin" | "email_code" | "client_cert" | "";
type TLSMode = "offload" | "passthrough" | "none";
type NodeStatus = "unknown" | "online" | "offline";
type AuthProvider = "local" | "oidc";

export interface ApiErrorPayload {
  error?: {
    code?: string;
    message?: string;
    status?: number;
    request_id?: string;
    timestamp?: string;
  };
}

export interface ApiToken {
  id: number;
  name: string;
  prefix: string;
  role: "admin" | "viewer";
  status: "active" | "revoked" | "expired";
  last_used_at: string | null;
  expires_at: string | null;
  revoked_at: string | null;
  created_at: string;
}

export interface ApiTokenCreated extends ApiToken {
  token: string;
}

export interface User {
  id: number;
  email: string;
  role: UserRole;
  active: boolean;
  must_change_password: boolean;
  awaiting_approval?: boolean;
  /** Names of the connected providers. */
  sign_in_providers?: string[];
  /** The provider this session began with. */
  sign_in_provider_id?: number | null;
  mfa_enabled: boolean;
  auth_provider: AuthProvider;
  auth_provider_ref: string;
  auth_issuer: string;
  display_name: string;
  username: string;
  language?: string;
  last_login_at: string | null;
  created_at: string;
  updated_at: string;
  bootstrap_required?: boolean;
  bootstrap_dismissed?: boolean;
  mfa_required_for_role?: boolean;
}

export interface Group {
  id: number;
  name: string;
  description: string;
  is_system_group: boolean;
  member_count?: number;
  members?: User[];
  created_at: string;
  updated_at: string;
}

export interface AccessWindow {
  name: string;
  days_of_week: string[];
  start_time: string;
  end_time: string;
  timezone: string;
}

export type AccessRuleAction = "allow" | "authenticate" | "deny";

export interface AccessRule {
  name: string;
  action: AccessRuleAction;
  sources: string[];
  paths: string[];
  methods?: string[];
}

export interface NamedNetwork {
  id: number;
  name: string;
  kind: "addresses" | "node" | "devices";
  addresses: string[];
  node_id: number | null;
  node_name?: string;
  /** What the network contains right now. */
  current: string[];
  /** Strangers may have the same address as the node. */
  shared_address: boolean;
  used_by: string[];
}

export interface Lockdown {
  active: boolean;
  changed_by: string;
  changed_at: string;
  services: string[];
  ports: string[];
  stays_open: string[];
}

export interface AccessLogEntry {
  time: string;
  request_id: string;
  method: string;
  host: string;
  path: string;
  status: number;
  latency_ms: number;
  bytes: number;
  bytes_in?: number;
  remote_addr: string;
  peer_addr?: string;
  user_agent: string;
  referer?: string;
  outcome: string;
  reason: string;
  service_id?: number;
  service_name?: string;
  user_id?: number;
  user_email?: string;
  way?: string;
  key_name?: string;
  device?: string;
  device_id?: number;
  device_user_id?: number;
  access_rule?: string;
  client_cert?: string;
  country?: string;
  asn?: number;
  operator?: string;
}

export interface AccessPolicy {
  access_mode: AccessMode;
  allowed_roles: UserRole[];
  allowed_groups: number[];
  allowed_service_groups: number[];
  allowed_users?: number[] | null;
}

export interface AccessMethodConfig {
  pin?: string;
  pin_configured?: boolean;
  hint?: string;
  allowed_email_domain?: string;
  allowed_emails?: string[];
  /** What a device certificate means next to the sign-in. */
  client_cert?: "" | "required" | "accepted";
  provider_ids?: number[];
}

export type WWWRedirect = "" | "to_bare" | "to_www";

export interface Domain {
  id: number;
  name: string;
  type: string;
  provider: string;
  notes: string;
  ip_allowlist: string[];
  ip_blocklist: string[];
  /** Null while the hub picks the provider by itself. */
  dns_provider_id?: number | null;
  www_redirect?: WWWRedirect;
  created_at: string;
  updated_at: string;
}

export type NameState = "here" | "missing" | "elsewhere" | "cloudflare" | "private" | "unknown";

export interface DNSRecord {
  type: "A" | "AAAA";
  name: string;
  value: string;
}

export interface DomainDNS {
  domain_id: number;
  domain: string;
  state: NameState;
  addresses: string[];
  names: Array<{ name: string; state: NameState; addresses: string[]; reached: boolean; needed: boolean }>;
  records: DNSRecord[];
  dns_provider_id: number | null;
  creates_records: boolean;
  suggested_provider_type: string;
  name_servers: string[];
}

/** What is known about a name before it is added. Local names have nothing but `public: false`. */
export type NameLookup =
  | { name: string; public: false }
  | ({ name: string; public: true; public_addresses: string[] } & Pick<
      DomainDNS,
      "state" | "addresses" | "records" | "dns_provider_id" | "creates_records" | "suggested_provider_type" | "name_servers"
    >);

export interface HTTPSSettings {
  redirect_http_to_https: boolean;
  redirect_http_to_https_fixed: boolean;
  acme_email: string;
  acme_email_fixed: boolean;
  acme_enabled: boolean;
  public_addresses: string[];
  detected_addresses: string[];
}

export interface Certificate {
  id: number;
  domain_id: number;
  domain?: Domain;
  primary_domain: string;
  type: "single" | "wildcard" | "multi_san";
  status: "pending" | "issued" | "failed" | "expiring_soon" | "renewing";
  last_error: string;
  failure_code: string;
  step: "" | "name" | "reach" | "order" | "wait";
  imported: boolean;
  challenge_type: "http-01" | "dns-01";
  issuer: "letsencrypt_prod" | "letsencrypt_staging";
  sans: { id?: number; certificate_id?: number; domain_name: string }[];
  issued_at: string | null;
  expires_at: string;
  next_renewal_at: string | null;
  renewal_window_days: number;
  is_auto_renew: boolean;
  failure_count: number;
  next_attempt_at: string | null;
  dns_provider_id: number | null;
  dns_provider?: DNSProvider | null;
  last_checked_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface DNSProvider {
  id: number;
  name: string;
  type: string;
  is_active: boolean;
  last_tested_at: string | null;
  last_test_status: "" | "ok" | "failed" | "unreachable" | "unverified";
  last_test_error: string;
  /** The domains that the credentials may manage. */
  zones: string[];
  has_stored_secret: boolean;
  masked_config?: Record<string, string>;
  supported_challenges: string[];
  created_at: string;
  updated_at: string;
}

export interface DNSProviderKind {
  type: string;
  label: string;
  key_url?: string;
  creates_records: boolean;
  fields: Array<{
    key: string;
    label: string;
    required: boolean;
    secret: boolean;
    hint?: string;
    options?: Array<{ value: string; label: string }>;
  }>;
}

type TunnelStatus = "inactive" | "provisioned" | "connected" | "stale";
type TunnelProblem = "revoked" | "missing" | "off" | "failed" | "blocked";

export interface Node {
  id: number;
  name: string;
  description: string;
  enrollment_token_id: number | null;
  heartbeat_auth_mode: string;
  heartbeat_endpoint: string;
  heartbeat_version: string;
  mtls_cert_sha256: string;
  last_heartbeat_ip: string;
  last_heartbeat_code: number;
  last_heartbeat_error: string;
  heartbeat_failed_at: string | null;
  last_seen_at: string | null;
  last_heartbeat_at: string | null;
  version: string;
  status: NodeStatus | string;
  load: number;
  bandwidth_in_kbps: number;
  bandwidth_out_kbps: number;
  wg_public_key?: string;
  wg_endpoint?: string;
  wg_allowed_ips?: string;
  wg_tunnel_ip?: string;
  wg_last_handshake?: string | null;
  wg_rx_bytes?: number;
  wg_tx_bytes?: number;
  advertised_subnets?: string;
  local_networks?: string;
  platform?: string;
  tunnel_status?: TunnelStatus | string;
  tunnel_problem?: TunnelProblem;
  created_at: string;
  updated_at: string;
}

export type PortProtocol = "tcp" | "udp" | "tcp+udp";

export interface PortForwardStatus {
  state: "listening" | "pending" | "error" | "disabled" | "lockdown";
  error?: string;
  active: number;
  total: number;
  denied: number;
  last_denied?: { ip: string; reason: string; country?: string; asn?: number; operator?: string; at: string };
  rx_bytes: number;
  tx_bytes: number;
  unpublished?: string[];
}

export interface StartPageFields {
  start_page: "" | "everyone" | "some";
  start_page_groups: number[];
  start_page_users: number[];
}

export interface PortForward extends Partial<StartPageFields> {
  id: number;
  name: string;
  protocol: PortProtocol;
  listen_port: number;
  port_count: number;
  target_host: string;
  target_port: number;
  node_id: number | null;
  node_name?: string;
  proxy_protocol: boolean;
  ip_allowlist: string[];
  ip_blocklist: string[];
  allowed_countries: string[];
  blocked_countries: string[];
  blocked_asns: number[];
  stays_open?: boolean;
  proxy_protocol_version: number;
  game: string;
  hostname: string;
  join_required: boolean;
  address?: string;
  game_status?: GameStatus;
  enabled: boolean;
  status: PortForwardStatus;
  created_at: string;
  updated_at: string;
}

export interface GameStatus {
  online: boolean;
  players: number;
  max_players: number;
  version?: string;
}

export interface PortForwardPayload extends StartPageFields {
  name: string;
  protocol: PortProtocol;
  listen_port: number;
  port_count: number;
  target_host: string;
  target_port: number;
  node_id?: number;
  clear_node_id?: boolean;
  proxy_protocol: boolean;
  ip_allowlist: string[];
  ip_blocklist: string[];
  allowed_countries: string[];
  blocked_countries: string[];
  blocked_asns: number[];
  stays_open: boolean;
  proxy_protocol_version?: number;
  game: string;
  hostname: string;
  join_required?: boolean;
}

export interface MeshClient {
  id: number;
  name: string;
  description: string;
  wg_public_key?: string;
  wg_tunnel_ip?: string;
  wg_allowed_ips?: string;
  allowed_node_ids?: string;
  networks: string;
  ports: string;
  user_id: number | null;
  outdated: boolean;
  enabled: boolean;
  wg_last_handshake?: string | null;
  tunnel_status?: TunnelStatus | string;
  created_at: string;
  updated_at: string;
}

export interface MyDevice {
  id: number;
  name: string;
  outdated: boolean;
  enabled: boolean;
  last_handshake: string | null;
  created_at: string;
}

export interface MyDevices {
  limit: number;
  devices: MyDevice[];
}

export interface MeshClientConfigResponse {
  client: MeshClient;
  config_text: string;
  address: string;
  allowed_ips: string[];
}

export interface TunnelSettings {
  enabled: boolean;
  configured: boolean;
  server_public_key?: string;
  server_endpoint?: string;
  listen_port?: number;
  port_fixed?: boolean;
  cidr?: string;
  server_tunnel_ip?: string;
  config_path?: string;
  error?: string;
  dns_enabled: boolean;
  dns_resolver: string;
  devices_per_person: number;
  configured_peer_count: number;
  connected_peer_count: number;
}

export interface ExposureReport {
  id: number;
  service_id: number;
  score: number;
  checked_at: string;
  dns_resolvable: boolean;
  https_valid: boolean;
  https_expires_in_days: number;
  http_to_https_redirect: boolean;
  hsts_present: boolean;
  csp_present: boolean;
  x_frame_options: boolean;
  auth_enforced: boolean;
  geoip_configured: boolean;
  findings: string[];
  last_error: string;
}

export interface AuditWebhook {
  id: number;
  name: string;
  url: string;
  format: "generic" | "slack" | "discord" | "ntfy";
  secret_preview?: string;
  event_types: string[];
  active: boolean;
  last_fired_at: string | null;
  last_status: number;
  last_error: string;
  created_at: string;
  updated_at: string;
}

export interface UserCredential {
  id: number;
  user_id: number;
  credential_id: string;
  attestation_type: string;
  aaguid: string;
  sign_count: number;
  transports: string[];
  label: string;
  user_verified: boolean;
  created_at: string;
  last_used_at: string | null;
}

export interface ServiceGroup {
  id: number;
  name: string;
  description: string;
  default_access_policy: AccessPolicy;
  access_method: AccessMethod;
  access_method_config: AccessMethodConfig;
  access_rules?: AccessRule[];
  services?: Service[];
  service_count?: number;
  created_at: string;
  updated_at: string;
}

export type ServiceKind = "web" | "ssh" | "vnc";

export interface Service {
  id: number;
  kind?: ServiceKind;
  name: string;
  enabled: boolean;
  domain_id: number;
  domain?: Domain;
  subdomain: string;
  hostname?: string;
  path: string;
  target_url: string;
  tls_mode: TLSMode;
  pass_host_header: boolean;
  upstream_skip_verify: boolean;
  upstream_server_name?: string;
  delivery?: ServiceDelivery;
  auth_policy: AuthPolicy;
  access_mode: AccessMode;
  allowed_roles: UserRole[];
  allowed_groups: number[];
  allowed_service_groups: number[];
  allowed_users?: number[] | null;
  use_group_policy: boolean;
  access_method: AccessMethod;
  access_method_config: AccessMethodConfig;
  effective_access_mode?: AccessMode;
  effective_access_method?: Exclude<AccessMethod, "">;
  effective_access_method_config?: AccessMethodConfig;
  access_message: string;
  risk_score?: string;
  risk_reasons?: string[];
  ip_allowlist: string[];
  ip_blocklist: string[];
  allowed_countries: string[];
  blocked_countries: string[];
  blocked_asns: number[];
  access_windows: AccessWindow[];
  access_rules?: AccessRule[];
  login_hosts?: string[];
  stays_open?: boolean;
  devices_only?: boolean;
  device_sign_in_disabled?: boolean;
  service_groups?: ServiceGroup[];
  inherited_from_group?: { id: number; name: string } | null;
  service_overrides_group?: boolean;
  node_id?: number | null;
  node?: Node | null;
  targets?: ServiceTarget[];
  spread_targets?: boolean;
  health_path?: string;
  health_status?: number;
  health_interval?: number;
  last_deployed_at: string | null;
  deployment_revision: number;
  service_status?: string;
  service_status_error?: string;
  service_status_checked_at?: string;
  service_status_since?: string | null;
  created_at: string;
  updated_at: string;
}

export interface ServiceTarget {
  id: number;
  url: string;
  node_id: number | null;
  mac: string;
  status: string;
  error?: string;
  checked_at?: string | null;
  woken_at?: string | null;
}

export interface WakeAnswer {
  mac?: string;
  same_network: boolean;
}

export interface AuditLog {
  id: number;
  timestamp: string;
  request_id?: string;
  user_id: number | null;
  action: string;
  resource_type: string;
  resource_id: number | null;
  method?: string;
  host?: string;
  path?: string;
  status_code?: number;
  latency_ms?: number;
  remote_addr?: string;
  user_agent?: string;
  details: string;
  created_at: string;
}

export interface AuditLogListResponse {
  items: AuditLog[];
  total: number;
  limit: number;
  offset: number;
}

export interface SessionInfo {
  id: number;
  user_id: number;
  token_id: string;
  label: string;
  user_agent: string;
  remote_addr: string;
  last_seen_at: string | null;
  expires_at: string;
  revoked_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface NodeEnrollmentToken {
  id: number;
  name: string;
  description: string;
  expires_at: string | null;
  single_use: boolean;
  active: boolean;
  used_at: string | null;
  node_id: number | null;
  last_attempt_at?: string | null;
  last_attempt_name?: string;
  last_attempt_error?: "used" | "expired" | "insecure" | "tunnel_off" | "";
  created_at: string;
  updated_at: string;
}

export interface NodeEnrollmentTokenCreateResponse extends NodeEnrollmentToken {
  token: string;
  setup_command: string;
}

export interface SystemOverview {
  status: string;
  checked_at: string;
  runtime: {
    version: string;
    api_status: string;
    db_status: string;
    proxy_status: string;
    http_addr: string;
    proxy_http_addr: string;
    proxy_https_addr: string;
    tls_enabled: boolean;
    acme_enabled: boolean;
    acme_challenge_types: string[];
    redirect_http_to_https: boolean;
    checked_at: string;
  };
  certificates: {
    default_issuer: string;
    supported_issuers: string[];
    dns_provider_count: number;
    dns_provider_types: string[];
    expiring_window_days: number;
    supports_wildcard: boolean;
    supports_multi_san: boolean;
    supports_dns_challenges: boolean;
  };
  security: {
    oidc_enabled: boolean;
    otp_enabled: boolean;
    csrf_enabled: boolean;
    cookie_secure: boolean;
    cookie_http_only: boolean;
    cookie_same_site_session: string;
    cookie_same_site_refresh: string;
    require_mfa_for_admins: boolean;
    admins_without_mfa: number;
    node_heartbeat_auth_mode: string;
    node_mtls_enabled: boolean;
    security_headers_enabled: boolean;
    smtp_enabled: boolean;
    smtp_configured: boolean;
    jwt_ttl_seconds: number;
    refresh_token_ttl_seconds: number;
    auth_rate_limit_attempts: number;
    auth_rate_limit_window_seconds: number;
  };
  counts: {
    services: number;
    domains: number;
    certificates: number;
    dns_providers: number;
    nodes_online: number;
    nodes_offline: number;
    users: number;
    groups: number;
    service_groups: number;
    proxy_routes: number;
    auth_failures_24h: number;
  };
  warnings: {
    expiring_certificates: Certificate[];
    failed_certificates: Certificate[];
    offline_nodes: Node[];
    risky_services: Array<{
      id: number;
      name: string;
      domain_name: string;
      path: string;
      access_mode: AccessMode;
      access_method: AccessMethod;
      risk_score: string;
      reasons: string[];
      use_group_policy: boolean;
      inherited_from_group?: string;
    }>;
    config: Array<{ code: string; message: string; names?: string[]; built_at?: string; address?: string }>;
  };
  health: {
    livez: { name: string; scope: string; level: string; summary: string; reason?: string; checked_at: string };
    readyz: Array<{ name: string; scope: string; level: string; summary: string; reason?: string; checked_at: string }>;
    services: Array<{
      name: string;
      scope: string;
      level: string;
      summary: string;
      reason?: string;
      checked_at: string;
      since?: string;
      service_id?: number;
    }>;
    cluster: Array<{ name: string; scope: string; level: string; summary: string; reason?: string; checked_at: string }>;
  };
}

export interface LoginResponse {
  token?: string;
  user: User;
  requires_mfa?: boolean;
  mfa_token?: string;
  mfa_expires_at?: string;
  next?: string;
  bootstrap_required?: boolean;
}

export interface AuthConfigResponse {
  providers: OfferedProvider[];
  otp_enabled: boolean;
  local_login_disabled: boolean;
  passkeys_here: boolean;
  ui: AuthUISettings;
  /** Own texts by language and field. */
  texts?: AuthTexts;
}

export type AuthTexts = Partial<Record<string, Partial<Record<string, string>>>>;

export interface AuthUISettings {
  brand_name: string;
  logo_url: string;
  background_color: string;
  background_accent: string;
  panel_color: string;
  button_color: string;
  text_color: string;
  muted_text_color: string;
  login_title: string;
  login_subtitle: string;
  route_login_title: string;
  route_login_subtitle: string;
  forbidden_title: string;
  forbidden_subtitle: string;
  login_password_label: string;
  login_oidc_label: string;
  login_otp_request_label: string;
  login_otp_verify_label: string;
  route_continue_label: string;
  route_oidc_label: string;
  route_pin_label: string;
  route_email_send_label: string;
  route_email_verify_label: string;
  forbidden_retry_label: string;
}

export interface UpdateStatus {
  enabled: boolean;
  current_version: string;
  latest_version?: string;
  update_available: boolean;
  release_url?: string;
  checked_at?: string;
  install_method: "docker" | "binary";
}

export interface BackupStatus {
  enabled: boolean;
  keep: number;
  directory: string;
  failure?: string;
  items: Array<{ name: string; size: number; created: string }>;
}

export interface AuthSettings {
  id: number;
  frontend_base_url: string;
  update_check_enabled: boolean;
  update_check_env_disabled: boolean;
  auth_texts?: AuthTexts;
  auth_brand_name: string;
  auth_logo_url: string;
  auth_background_color: string;
  auth_background_accent: string;
  auth_panel_color: string;
  auth_button_color: string;
  auth_text_color: string;
  auth_muted_text_color: string;
  auth_login_title: string;
  auth_login_subtitle: string;
  auth_route_login_title: string;
  auth_route_login_subtitle: string;
  auth_forbidden_title: string;
  auth_forbidden_subtitle: string;
  auth_login_password_label: string;
  auth_login_oidc_label: string;
  auth_login_otp_request_label: string;
  auth_login_otp_verify_label: string;
  auth_route_continue_label: string;
  auth_route_oidc_label: string;
  auth_route_pin_label: string;
  auth_route_email_send_label: string;
  auth_route_email_verify_label: string;
  auth_forbidden_retry_label: string;
  local_login_disabled: boolean;
  otp_enabled: boolean;
  otp_token_ttl_seconds: number;
  otp_request_limit: number;
  otp_request_window_seconds: number;
  require_mfa_for_admins: boolean;
  require_mfa_for_admins_fixed?: boolean;
  smtp_enabled: boolean;
  smtp_host: string;
  smtp_port: number;
  smtp_username: string;
  smtp_password_configured: boolean;
  smtp_from_email: string;
  smtp_from_name: string;
  smtp_encryption: "none" | "starttls" | "implicit_tls";
  smtp_insecure_skip_verify: boolean;
  jwt_ttl_seconds?: number;
  refresh_token_ttl_seconds?: number;
  auth_rate_limit_attempts?: number;
  auth_rate_limit_window_seconds?: number;
  csrf_enabled?: boolean;
  cookie_secure?: boolean;
  cookie_http_only?: boolean;
  cookie_same_site_session?: string;
  cookie_same_site_refresh?: string;
  created_at: string;
  updated_at: string;
}

export interface MFAStatus {
  enabled: boolean;
  pending_setup: boolean;
  recovery_code_count: number;
  issuer: string;
  require_for_admins: boolean;
  required_for_current_user: boolean;
}

export interface MFASetup {
  secret: string;
  otpauth_url: string;
  recovery_codes: string[];
}

export interface UserPayload {
  email: string;
  password?: string;
  role: UserRole;
  active: boolean;
}

export interface DomainPayload {
  name: string;
  type?: "root" | "subdomain";
  notes: string;
  ip_allowlist: string[];
  ip_blocklist: string[];
  www_redirect: WWWRedirect;
  auto_certificate?: boolean;
  /** Zero lets the hub choose. */
  dns_provider_id?: number;
}

export interface CertificatePayload {
  names: string[];
  challenge_type?: "http-01" | "dns-01";
  dns_provider_id?: number;
  issuer: "letsencrypt_prod" | "letsencrypt_staging";
  is_auto_renew: boolean;
}

export interface DNSProviderPayload {
  name: string;
  type: string;
  config?: Record<string, string>;
  is_active: boolean;
}

export interface RouteAuthService {
  id: number;
  name: string;
  domain_name: string;
  path: string;
  access_mode: AccessMode;
  access_method: Exclude<AccessMethod, "">;
  access_method_config: AccessMethodConfig;
  access_message: string;
  inherited_from_group?: { id: number; name: string } | null;
  service_overrides_group: boolean;
  /** Only for services that take nothing but single sign-on. */
  providers?: OfferedProvider[];
}
