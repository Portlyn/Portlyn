package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"golang.org/x/oauth2"
)

// GitHubAddress is where people sign in when no other server is given.
const GitHubAddress = "https://github.com"

func (c *providerClient) setGitHubEndpoints(address string) {
	address = strings.TrimRight(address, "/")
	c.githubAPI = address + "/api/v3"
	if address == GitHubAddress {
		c.githubAPI = "https://api.github.com"
	}
	c.oauth.Endpoint = oauth2.Endpoint{AuthURL: address + "/login/oauth/authorize", TokenURL: address + "/login/oauth/access_token"}
}

// githubScopes only asks for the organisations when they are used or looked at.
func (c *providerClient) githubScopes(test bool) []string {
	scopes := []string{"read:user", "user:email"}
	if test || c.groupsClaim != "" {
		scopes = append(scopes, "read:org")
	}
	return scopes
}

// githubIdentity puts the account into the form that the other providers use.
func (c *providerClient) githubIdentity(ctx context.Context, token string) (*Identity, error) {
	var account struct {
		ID    int64  `json:"id"`
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	scopes, err := c.githubGet(ctx, token, "/user", &account)
	if err != nil {
		return nil, err
	}
	if account.ID == 0 {
		return nil, ErrInvalidToken
	}
	var emails []struct {
		Email    string `json:"email"`
		Primary  bool   `json:"primary"`
		Verified bool   `json:"verified"`
	}
	if _, err := c.githubGet(ctx, token, "/user/emails", &emails); err != nil {
		return nil, err
	}
	identity := &Identity{Subject: strconv.FormatInt(account.ID, 10), Name: account.Name, Username: account.Login}
	for _, entry := range emails {
		if entry.Verified && (entry.Primary || identity.Email == "") {
			identity.Email, identity.EmailVerified = strings.ToLower(entry.Email), true
		}
	}
	identity.Claims = map[string]any{"sub": identity.Subject, "login": account.Login, "name": account.Name, "email": identity.Email, "email_verified": identity.EmailVerified}

	if !strings.Contains(scopes, "read:org") {
		return identity, nil
	}
	var orgs []struct {
		Login string `json:"login"`
	}
	if _, err := c.githubGet(ctx, token, "/user/orgs?per_page=100", &orgs); err != nil {
		return nil, err
	}
	var teams []struct {
		Slug         string `json:"slug"`
		Organization struct {
			Login string `json:"login"`
		} `json:"organization"`
	}
	if _, err := c.githubGet(ctx, token, "/user/teams?per_page=100", &teams); err != nil {
		return nil, err
	}
	names := make([]any, 0, len(orgs)+len(teams))
	for _, org := range orgs {
		names = append(names, org.Login)
	}
	for _, team := range teams {
		names = append(names, team.Organization.Login+"/"+team.Slug)
	}
	identity.Claims["groups"] = names
	return identity, nil
}

func (c *providerClient) githubGet(ctx context.Context, token, path string, target any) (scopes string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.githubAPI+path, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("github answered %s for %s", resp.Status, path)
	}
	return resp.Header.Get("X-OAuth-Scopes"), json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(target)
}
