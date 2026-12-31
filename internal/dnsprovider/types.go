// Package dnsprovider talks to the providers that host the DNS records of a domain.
package dnsprovider

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"portlyn/internal/domain"
)

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Required bool     `json:"required"`
	Secret   bool     `json:"secret"`
	Hint     string   `json:"hint,omitempty"`
	Options  []Option `json:"options,omitempty"`
}

// Type describes a provider. The dashboard builds its form from it.
type Type struct {
	Type   string  `json:"type"`
	Label  string  `json:"label"`
	Fields []Field `json:"fields"`
	// KeyURL is the page where the credentials are created.
	KeyURL string `json:"key_url,omitempty"`
	// CreatesRecords is false where the hub can only answer certificate challenges.
	CreatesRecords bool `json:"creates_records"`

	// permission names what a key may lack, in the words of the provider. Without
	// one a key can do everything as soon as the sign-in works.
	permission  string
	nameServers []string
	minTTL      time.Duration
	propagation time.Duration
}

const defaultPropagation = 5 * time.Minute

func token(key, label, hint string) Field {
	return Field{Key: key, Label: label, Required: true, Secret: true, Hint: hint}
}

var types = []Type{
	{
		Type: domain.DNSProviderTypeCloudflare, Label: "Cloudflare", CreatesRecords: true,
		Fields:      []Field{token("api_token", "API token", `Use the template "Edit zone DNS"`)},
		KeyURL:      "https://dash.cloudflare.com/profile/api-tokens",
		permission:  "Zone, DNS, Edit",
		nameServers: []string{".ns.cloudflare.com"},
	},
	{
		Type: domain.DNSProviderTypeHetzner, Label: "Hetzner", CreatesRecords: true,
		Fields:      []Field{token("api_token", "API token", "From the project in the Hetzner Console that holds the domain")},
		KeyURL:      "https://console.hetzner.com/projects",
		permission:  "Read & Write",
		nameServers: []string{".ns.hetzner.com", ".ns.hetzner.de"},
	},
	{
		Type: domain.DNSProviderTypeNetcup, Label: "netcup", CreatesRecords: true,
		Fields: []Field{
			{Key: "customer_number", Label: "Customer number", Required: true},
			token("api_key", "API key", ""),
			token("api_password", "API password", ""),
		},
		KeyURL:      "https://www.customercontrolpanel.de/daten_aendern.php?sprung=api",
		nameServers: []string{".netcup.net"},
		// New records take up to a quarter of an hour to appear at netcup.
		propagation: 25 * time.Minute,
	},
	{
		Type: domain.DNSProviderTypeIONOS, Label: "IONOS", CreatesRecords: true,
		Fields:      []Field{token("api_key", "API key", "Prefix and secret with a dot in between")},
		KeyURL:      "https://developer.hosting.ionos.com/keys",
		nameServers: []string{".ui-dns.com", ".ui-dns.de", ".ui-dns.org", ".ui-dns.biz"},
	},
	{
		Type: domain.DNSProviderTypeOVH, Label: "OVHcloud", CreatesRecords: true,
		Fields: []Field{
			{Key: "endpoint", Label: "Region", Required: true, Options: []Option{
				{Value: "ovh-eu", Label: "Europe"}, {Value: "ovh-ca", Label: "Canada"}, {Value: "ovh-us", Label: "United States"},
			}},
			token("application_key", "Application key", ""),
			token("application_secret", "Application secret", ""),
			token("consumer_key", "Consumer key", ""),
		},
		KeyURL:      "https://eu.api.ovh.com/createToken/?GET=/domain/zone&GET=/domain/zone/*&POST=/domain/zone/*&PUT=/domain/zone/*&DELETE=/domain/zone/*",
		permission:  "GET, POST, PUT and DELETE on /domain/zone/*",
		nameServers: []string{".ovh.net", ".ovh.ca", ".anycast.me"},
	},
	{
		Type: domain.DNSProviderTypePorkbun, Label: "Porkbun", CreatesRecords: true,
		Fields: []Field{
			token("api_key", "API key", ""),
			token("secret_api_key", "Secret API key", ""),
		},
		KeyURL:      "https://porkbun.com/account/api",
		permission:  "API Access, which is turned on in the details of the domain",
		nameServers: []string{".ns.porkbun.com"},
	},
	{
		Type: domain.DNSProviderTypeINWX, Label: "INWX", CreatesRecords: true,
		Fields: []Field{
			{Key: "username", Label: "User name", Required: true},
			token("password", "Password", ""),
			{Key: "shared_secret", Label: "Two-factor secret (optional)", Secret: true},
		},
		permission:  "to manage name servers",
		nameServers: []string{".inwx.de", ".inwx.com", ".inwx.eu", ".inwx.net"},
	},
	{
		Type: domain.DNSProviderTypeDeSEC, Label: "deSEC", CreatesRecords: true,
		Fields:      []Field{token("token", "Token", "")},
		KeyURL:      "https://desec.io/tokens",
		permission:  "to write",
		nameServers: []string{".desec.io", ".desec.org"},
	},
	{
		Type: domain.DNSProviderTypeGandi, Label: "Gandi", CreatesRecords: true,
		Fields:      []Field{token("access_token", "Personal access token", "")},
		KeyURL:      "https://admin.gandi.net/organizations/account/pat",
		permission:  "Manage domain name technical configurations",
		nameServers: []string{".gandi.net"},
		minTTL:      5 * time.Minute,
	},
	{
		Type: domain.DNSProviderTypeDuckDNS, Label: "Duck DNS",
		Fields:      []Field{token("token", "Token", "")},
		KeyURL:      "https://www.duckdns.org",
		nameServers: []string{".duckdns.org"},
	},
	{
		Type: domain.DNSProviderTypeRoute53, Label: "AWS Route 53", CreatesRecords: true,
		Fields: []Field{
			{Key: "access_key_id", Label: "Access key ID", Hint: "Leave empty to use the AWS credentials of the server"},
			{Key: "secret_access_key", Label: "Secret access key", Secret: true},
			{Key: "session_token", Label: "Session token (optional)", Secret: true},
			{Key: "region", Label: "Region (optional)"},
			{Key: "hosted_zone_id", Label: "Hosted zone ID (optional)"},
			{Key: "profile", Label: "Profile (optional)"},
		},
		KeyURL:      "https://console.aws.amazon.com/iam/home#/security_credentials",
		permission:  "route53:ChangeResourceRecordSets",
		nameServers: []string{".awsdns-"},
	},
	{
		Type: domain.DNSProviderTypeDO, Label: "DigitalOcean", CreatesRecords: true,
		Fields:      []Field{token("api_token", "API token", "")},
		KeyURL:      "https://cloud.digitalocean.com/account/api/tokens",
		permission:  "domain, with create, read and delete",
		nameServers: []string{".digitalocean.com"},
	},
}

func Types() []Type { return types }

// Shown is true for fields that are no secret.
func (t Type) Shown(key string) bool {
	return slices.ContainsFunc(t.Fields, func(field Field) bool { return field.Key == key && !field.Secret })
}

func TypeOf(name string) (Type, bool) {
	for _, item := range types {
		if item.Type == name {
			return item, true
		}
	}
	return Type{}, false
}

// ByNameServers recognizes the provider that answers for a domain.
func ByNameServers(names []string) (Type, bool) {
	for _, name := range names {
		name = "." + strings.TrimSuffix(strings.ToLower(name), ".")
		for _, item := range types {
			for _, known := range item.nameServers {
				if strings.HasSuffix(name, known) || (strings.HasSuffix(known, "-") && strings.Contains(name, known)) {
					return item, true
				}
			}
		}
	}
	return Type{}, false
}

// Validate checks that everything the provider needs is there and drops the rest.
func Validate(name string, config map[string]string) (map[string]string, error) {
	item, ok := TypeOf(name)
	if !ok {
		return nil, fmt.Errorf("unknown DNS provider %q", name)
	}
	out := make(map[string]string, len(item.Fields))
	for _, field := range item.Fields {
		value := strings.TrimSpace(config[field.Key])
		if value == "" {
			if field.Required {
				return nil, fmt.Errorf("%s is missing for %s", field.Label, item.Label)
			}
			continue
		}
		if len(field.Options) > 0 && !hasOption(field.Options, value) {
			return nil, fmt.Errorf("%q is not a known value for %s", value, field.Label)
		}
		out[field.Key] = value
	}
	if item.Type == domain.DNSProviderTypeRoute53 && (out["access_key_id"] == "") != (out["secret_access_key"] == "") {
		return nil, fmt.Errorf("the access key ID and the secret access key belong together")
	}
	return out, nil
}

func hasOption(options []Option, value string) bool {
	for _, option := range options {
		if option.Value == value {
			return true
		}
	}
	return false
}
