package dnsprovider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/libdns/cloudflare"
	"github.com/libdns/desec"
	"github.com/libdns/digitalocean"
	"github.com/libdns/duckdns"
	"github.com/libdns/gandi"
	"github.com/libdns/hetzner/v2"
	"github.com/libdns/inwx"
	"github.com/libdns/ionos"
	"github.com/libdns/libdns"
	"github.com/libdns/netcup"
	"github.com/libdns/ovh"
	"github.com/libdns/porkbun"
	"github.com/libdns/route53"

	"portlyn/internal/domain"
)

type records interface {
	libdns.RecordGetter
	libdns.RecordAppender
	libdns.RecordDeleter
}

// Client is the connection to one account at a provider.
type Client struct {
	Type    Type
	records records
	// zones lists the domains of the account, nil where the provider cannot tell.
	zones func(ctx context.Context) ([]string, error)
	// signIn proves the credentials where there is no list.
	signIn  func(ctx context.Context) error
	secrets []string
}

// Error is an answer of the provider without the credentials it may repeat.
type Error struct {
	Provider string
	Message  string
	// Unreachable is true when the provider did not answer at all.
	Unreachable bool
}

func (e *Error) Error() string { return e.Provider + ": " + e.Message }

// Open prepares the client. Nothing is sent yet.
func Open(name string, config map[string]string) (*Client, error) {
	if name == domain.DNSProviderTypeHetzner && config["api_token"] == "" && config["dns_api_token"] != "" {
		return nil, errors.New("Hetzner turned off its old DNS API. Create a token in the Hetzner Console and enter it here")
	}
	config, err := Validate(name, config)
	if err != nil {
		return nil, err
	}
	kind, _ := TypeOf(name)
	client := &Client{Type: kind}
	for _, field := range kind.Fields {
		if value := config[field.Key]; field.Secret && value != "" {
			client.secrets = append(client.secrets, value, url.QueryEscape(value))
		}
	}

	switch name {
	case domain.DNSProviderTypeCloudflare:
		key := withoutBearer(config["api_token"])
		client.records = &cloudflare.Provider{APIToken: key}
		client.zones = cloudflareZones(cloudflareURL, key)
	case domain.DNSProviderTypeHetzner:
		provider := &hetzner.Provider{APIToken: withoutBearer(config["api_token"])}
		client.records, client.zones = provider, zonesOf(provider)
	case domain.DNSProviderTypeNetcup:
		client.records = &netcup.Provider{CustomerNumber: config["customer_number"], APIKey: config["api_key"], APIPassword: config["api_password"]}
		client.signIn = netcupSignIn(netcupURL, config)
	case domain.DNSProviderTypeIONOS:
		provider := &ionos.Provider{AuthAPIToken: config["api_key"]}
		client.records, client.zones = provider, zonesOf(provider)
	case domain.DNSProviderTypeOVH:
		client.records = &ovh.Provider{
			Endpoint: config["endpoint"], ApplicationKey: config["application_key"],
			ApplicationSecret: config["application_secret"], ConsumerKey: config["consumer_key"],
		}
		client.zones = ovhZones(config)
	case domain.DNSProviderTypePorkbun:
		provider := &porkbun.Provider{APIKey: config["api_key"], APISecretKey: config["secret_api_key"]}
		client.records, client.zones = provider, zonesOf(provider)
	case domain.DNSProviderTypeINWX:
		client.records = &inwx.Provider{Username: config["username"], Password: config["password"], SharedSecret: config["shared_secret"]}
		client.zones = inwxZones(inwxURL, config)
	case domain.DNSProviderTypeDeSEC:
		provider := &desec.Provider{Token: config["token"]}
		client.records, client.zones = provider, zonesOf(provider)
	case domain.DNSProviderTypeGandi:
		client.records = &gandi.Provider{BearerToken: withoutBearer(config["access_token"])}
		client.zones = gandiZones(gandiURL, withoutBearer(config["access_token"]))
	case domain.DNSProviderTypeDuckDNS:
		client.records = &duckdns.Provider{APIToken: config["token"]}
	case domain.DNSProviderTypeRoute53:
		client.records = &route53.Provider{
			Region: config["region"], Profile: config["profile"], AccessKeyId: config["access_key_id"],
			SecretAccessKey: config["secret_access_key"], SessionToken: config["session_token"], HostedZoneID: config["hosted_zone_id"],
		}
		client.zones = route53Zones(config)
	case domain.DNSProviderTypeDO:
		client.records = &digitalocean.Provider{APIToken: config["api_token"]}
		client.zones = digitalOceanZones(config["api_token"])
	default:
		return nil, fmt.Errorf("unknown DNS provider %q", name)
	}
	return client, nil
}

func (c *Client) GetRecords(ctx context.Context, zone string) ([]libdns.Record, error) {
	return bounded(ctx, c, func() ([]libdns.Record, error) { return c.records.GetRecords(ctx, dotted(zone)) })
}

func (c *Client) AppendRecords(ctx context.Context, zone string, items []libdns.Record) ([]libdns.Record, error) {
	raised := make([]libdns.Record, len(items))
	for i, item := range items {
		record := item.RR()
		record.TTL = max(record.TTL, c.Type.minTTL)
		raised[i] = record
	}
	return bounded(ctx, c, func() ([]libdns.Record, error) { return c.records.AppendRecords(ctx, dotted(zone), raised) })
}

func (c *Client) DeleteRecords(ctx context.Context, zone string, items []libdns.Record) ([]libdns.Record, error) {
	return bounded(ctx, c, func() ([]libdns.Record, error) { return c.records.DeleteRecords(ctx, dotted(zone), items) })
}

// Propagation is how long a new record may take until the name servers know it.
func (c *Client) Propagation() time.Duration {
	if c.Type.propagation > 0 {
		return c.Type.propagation
	}
	return defaultPropagation
}

// bounded ends the wait with the context, some modules ignore it.
func bounded[T any](ctx context.Context, c *Client, call func() (T, error)) (T, error) {
	type answer struct {
		value T
		err   error
	}
	done := make(chan answer, 1)
	go func() {
		value, err := call()
		done <- answer{value, err}
	}()
	select {
	case got := <-done:
		return got.value, c.wrap(got.err)
	case <-ctx.Done():
		var zero T
		return zero, c.wrap(ctx.Err())
	}
}

func (c *Client) wrap(err error) error {
	if err == nil {
		return nil
	}
	var known *Error
	if errors.As(err, &known) {
		return err
	}
	return &Error{Provider: c.Type.Label, Message: c.redact(spoken(err.Error())), Unreachable: unreachable(err)}
}

// printedError is how the module for Cloudflare shows an answer.
var printedError = regexp.MustCompile(`\[\{Code:\d+ Message:(.+?) ErrorChain:`)

// spoken takes the sentence out of an answer in JSON.
func spoken(text string) string {
	if found := printedError.FindStringSubmatch(text); found != nil {
		return found[1]
	}
	start := strings.IndexAny(text, "{[")
	if start < 0 {
		return text
	}
	var answer any
	if err := json.NewDecoder(strings.NewReader(text[start:])).Decode(&answer); err != nil {
		return text
	}
	if found := message(answer); found != "" {
		return found
	}
	return text
}

func message(answer any) string {
	switch answer := answer.(type) {
	case map[string]any:
		for _, key := range []string{"message", "msg", "detail", "error"} {
			if found, ok := answer[key].(string); ok && found != "" {
				return found
			}
		}
		for _, item := range answer {
			if found := message(item); found != "" {
				return found
			}
		}
	case []any:
		for _, item := range answer {
			if found := message(item); found != "" {
				return found
			}
		}
	}
	return ""
}

func (c *Client) redact(text string) string {
	for _, secret := range c.secrets {
		text = strings.ReplaceAll(text, secret, "***")
	}
	return strings.TrimSpace(text)
}

func unreachable(err error) bool {
	var network net.Error
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || errors.As(err, &network)
}

func withoutBearer(raw string) string {
	value := strings.Trim(strings.TrimSpace(raw), `"'`)
	if len(value) > 7 && strings.EqualFold(value[:7], "bearer ") {
		value = value[7:]
	}
	return strings.TrimSpace(value)
}

func dotted(zone string) string { return strings.TrimSuffix(zone, ".") + "." }
