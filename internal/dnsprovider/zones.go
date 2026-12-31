package dnsprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	awsroute53 "github.com/aws/aws-sdk-go-v2/service/route53"
	"github.com/digitalocean/godo"
	"github.com/libdns/libdns"
	ovhapi "github.com/ovh/go-ovh/ovh"
	"github.com/pquerna/otp/totp"
)

const (
	cloudflareURL = "https://api.cloudflare.com/client/v4/zones"
	gandiURL      = "https://api.gandi.net/v5/livedns/domains"
	inwxURL       = "https://api.domrobot.com/jsonrpc/"
	netcupURL     = "https://ccp.netcup.net/run/webservice/servers/endpoint.php?JSON"

	maxAnswer = 4 << 20
	maxPages  = 40
)

func zonesOf(lister libdns.ZoneLister) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		items, err := lister.ListZones(ctx)
		names := make([]string, 0, len(items))
		for _, item := range items {
			names = append(names, item.Name)
		}
		return names, err
	}
}

// call sends a JSON request and reads the JSON answer. The status is an error from 400 on.
func call(ctx context.Context, client *http.Client, method, address, bearer string, body, out any) error {
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		payload = bytes.NewReader(raw)
	}
	request, err := http.NewRequestWithContext(ctx, method, address, payload)
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json")
	if bearer != "" {
		request.Header.Set("Authorization", "Bearer "+bearer)
	}
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return err
	}
	if response.StatusCode >= 400 {
		return fmt.Errorf("status %d: %.300s", response.StatusCode, raw)
	}
	return json.Unmarshal(raw, out)
}

// The module reads only the first page of the list.
func cloudflareZones(address, token string) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		var names []string
		for page := 1; page <= maxPages; page++ {
			var answer struct {
				Result []struct {
					Name string `json:"name"`
				} `json:"result"`
				Info struct {
					Pages int `json:"total_pages"`
				} `json:"result_info"`
			}
			if err := call(ctx, http.DefaultClient, http.MethodGet, fmt.Sprintf("%s?per_page=50&page=%d", address, page), token, nil, &answer); err != nil {
				return nil, err
			}
			for _, zone := range answer.Result {
				names = append(names, zone.Name)
			}
			if page >= answer.Info.Pages {
				break
			}
		}
		return names, nil
	}
}

func gandiZones(address, token string) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		var names []string
		for page := 1; page <= maxPages; page++ {
			var answer []struct {
				Name string `json:"fqdn"`
			}
			if err := call(ctx, http.DefaultClient, http.MethodGet, fmt.Sprintf("%s?per_page=100&page=%d", address, page), token, nil, &answer); err != nil {
				return nil, err
			}
			for _, zone := range answer {
				names = append(names, zone.Name)
			}
			if len(answer) < 100 {
				break
			}
		}
		return names, nil
	}
}

func ovhZones(config map[string]string) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		client, err := ovhapi.NewClient(config["endpoint"], config["application_key"], config["application_secret"], config["consumer_key"])
		if err != nil {
			return nil, err
		}
		var names []string
		err = client.GetWithContext(ctx, "/domain/zone", &names)
		return names, err
	}
}

func digitalOceanZones(token string) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		client := godo.NewFromToken(token)
		var names []string
		for page := 1; page <= maxPages; page++ {
			items, response, err := client.Domains.List(ctx, &godo.ListOptions{Page: page, PerPage: 200})
			if err != nil {
				return nil, err
			}
			for _, item := range items {
				names = append(names, item.Name)
			}
			if response.Links == nil || response.Links.IsLastPage() {
				break
			}
		}
		return names, nil
	}
}

func route53Zones(config map[string]string) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		options := []func(*awsconfig.LoadOptions) error{awsconfig.WithRetryMaxAttempts(2)}
		if region := config["region"]; region != "" {
			options = append(options, awsconfig.WithRegion(region))
		} else {
			options = append(options, awsconfig.WithDefaultRegion("us-east-1"))
		}
		if profile := config["profile"]; profile != "" {
			options = append(options, awsconfig.WithSharedConfigProfile(profile))
		}
		if id := config["access_key_id"]; id != "" {
			options = append(options, awsconfig.WithCredentialsProvider(
				credentials.NewStaticCredentialsProvider(id, config["secret_access_key"], config["session_token"])))
		}
		settings, err := awsconfig.LoadDefaultConfig(ctx, options...)
		if err != nil {
			return nil, err
		}
		client := awsroute53.NewFromConfig(settings)
		if id := config["hosted_zone_id"]; id != "" {
			zone, err := client.GetHostedZone(ctx, &awsroute53.GetHostedZoneInput{Id: aws.String(id)})
			if err != nil {
				return nil, err
			}
			return []string{aws.ToString(zone.HostedZone.Name)}, nil
		}
		var names []string
		pages := awsroute53.NewListHostedZonesPaginator(client, &awsroute53.ListHostedZonesInput{})
		for pages.HasMorePages() {
			page, err := pages.NextPage(ctx)
			if err != nil {
				return nil, err
			}
			for _, zone := range page.HostedZones {
				if zone.Config == nil || !zone.Config.PrivateZone {
					names = append(names, aws.ToString(zone.Name))
				}
			}
		}
		return names, nil
	}
}

func inwxZones(address string, config map[string]string) func(context.Context) ([]string, error) {
	return func(ctx context.Context) ([]string, error) {
		jar, err := cookiejar.New(nil)
		if err != nil {
			return nil, err
		}
		client := &http.Client{Jar: jar}
		request := func(method string, params, out any) error {
			answer := struct {
				Code    int    `json:"code"`
				Message string `json:"msg"`
				Reason  string `json:"reason"`
				Data    any    `json:"resData"`
			}{Data: out}
			if err := call(ctx, client, http.MethodPost, address, "", map[string]any{"method": method, "params": params}, &answer); err != nil {
				return err
			}
			if answer.Code != 1000 && answer.Code != 1500 {
				return fmt.Errorf("%s (%d) %s", answer.Message, answer.Code, answer.Reason)
			}
			return nil
		}

		var login struct {
			Factor string `json:"tfa"`
		}
		if err := request("account.login", map[string]string{"user": config["username"], "pass": config["password"]}, &login); err != nil {
			return nil, err
		}
		defer func() { _ = request("account.logout", map[string]string{}, &struct{}{}) }()
		if login.Factor == "GOOGLE-AUTH" {
			code, err := totp.GenerateCode(config["shared_secret"], time.Now())
			if err != nil {
				return nil, fmt.Errorf("the account needs its two-factor secret: %w", err)
			}
			if err := request("account.unlock", map[string]string{"tan": code}, &struct{}{}); err != nil {
				return nil, err
			}
		}

		var names []string
		for page := 1; page <= maxPages; page++ {
			var list struct {
				Count   int `json:"count"`
				Domains []struct {
					Name string `json:"domain"`
				} `json:"domains"`
			}
			if err := request("nameserver.list", map[string]any{"page": page, "pagelimit": 100}, &list); err != nil {
				return nil, err
			}
			for _, item := range list.Domains {
				names = append(names, item.Name)
			}
			if len(list.Domains) == 0 || len(names) >= list.Count {
				break
			}
		}
		return names, nil
	}
}

// netcup lists domains only for resellers, so there is nothing but the sign-in.
func netcupSignIn(address string, config map[string]string) func(context.Context) error {
	return func(ctx context.Context) error {
		request := func(action string, extra map[string]string) (string, error) {
			param := map[string]string{"customernumber": config["customer_number"], "apikey": config["api_key"]}
			for key, value := range extra {
				param[key] = value
			}
			var answer struct {
				Status  string          `json:"status"`
				Message string          `json:"longmessage"`
				Data    json.RawMessage `json:"responsedata"`
			}
			if err := call(ctx, http.DefaultClient, http.MethodPost, address, "", map[string]any{"action": action, "param": param}, &answer); err != nil {
				return "", err
			}
			if answer.Status != "success" {
				return "", fmt.Errorf("%s", answer.Message)
			}
			var session struct {
				ID string `json:"apisessionid"`
			}
			_ = json.Unmarshal(answer.Data, &session)
			return session.ID, nil
		}
		session, err := request("login", map[string]string{"apipassword": config["api_password"]})
		if err != nil {
			return err
		}
		_, _ = request("logout", map[string]string{"apisessionid": session})
		return nil
	}
}
