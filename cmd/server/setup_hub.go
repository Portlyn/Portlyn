package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"gorm.io/gorm"

	"portlyn/internal/auth"
	"portlyn/internal/config"
	"portlyn/internal/domain"
	apihttp "portlyn/internal/http"
	"portlyn/internal/setup"
	"portlyn/internal/store"
)

type setupHub interface {
	export(context.Context) ([]byte, error)
	apply(context.Context, *setup.File, apihttp.SetupOptions) (*apihttp.SetupResult, error)
}

// openHub picks the way to the hub: the API of another one, the API of this
// one while it runs, or its database while it does not.
func openHub(ctx context.Context, address, token string) (setupHub, func(), error) {
	nothing := func() {}
	if address != "" {
		if token == "" {
			return nil, nil, errors.New("--token or PORTLYN_TOKEN is missing, create one under API tokens or with 'portlyn token create'")
		}
		parsed, err := url.Parse(address)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return nil, nil, fmt.Errorf("%q is no address like https://portlyn.example.com", address)
		}
		return apiHub{base: strings.TrimRight(address, "/"), token: token}, nothing, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return nil, nil, fmt.Errorf("load config: %w", err)
	}
	db, err := store.NewDatabase(cfg)
	if err != nil {
		return nil, nil, fmt.Errorf("open database: %w", err)
	}
	if own := ownAPIURL(cfg.HTTPAddr); hubAnswers(ctx, own) {
		if token != "" {
			return apiHub{base: own, token: token}, nothing, nil
		}
		token, forget, err := temporaryToken(ctx, db)
		return apiHub{base: own, token: token}, forget, err
	}
	if err := store.Migrate(ctx, db); err != nil {
		return nil, nil, fmt.Errorf("migrate database: %w", err)
	}
	settings := store.NewAppSettingsStore(db)
	if err := settings.SeedDefaults(ctx, cfg); err != nil {
		return nil, nil, fmt.Errorf("seed settings: %w", err)
	}
	server, err := apihttp.NewSetupServer(cfg, quietLogger(), db)
	return databaseHub{server}, nothing, err
}

func hubAnswers(ctx context.Context, base string) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/livez", nil)
	if err != nil {
		return false
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return false
	}
	_ = response.Body.Close()
	return response.StatusCode == http.StatusOK
}

// temporaryToken lets whoever can open the database use the running hub.
func temporaryToken(ctx context.Context, db *gorm.DB) (string, func(), error) {
	prefix, token, hash, err := auth.GenerateAPIToken()
	if err != nil {
		return "", nil, err
	}
	expires := time.Now().UTC().Add(5 * time.Minute)
	item := &domain.APIToken{Name: "Command line", Prefix: prefix, TokenHash: hash, Role: domain.RoleAdmin, ExpiresAt: &expires}
	if err := store.NewAPITokenStore(db).Create(ctx, item); err != nil {
		return "", nil, fmt.Errorf("create token: %w", err)
	}
	return token, func() { _ = db.WithContext(ctx).Delete(item).Error }, nil
}

type databaseHub struct {
	server *apihttp.Server
}

func (h databaseHub) export(ctx context.Context) ([]byte, error) {
	return h.server.ExportSetup(ctx, 0)
}

func (h databaseHub) apply(ctx context.Context, file *setup.File, opts apihttp.SetupOptions) (*apihttp.SetupResult, error) {
	return h.server.ApplySetup(ctx, file, opts)
}

type apiHub struct {
	base, token string
}

func (h apiHub) export(ctx context.Context) ([]byte, error) {
	return h.call(ctx, http.MethodGet, "/setup-file/export", nil)
}

func (h apiHub) apply(ctx context.Context, file *setup.File, opts apihttp.SetupOptions) (*apihttp.SetupResult, error) {
	body, err := json.Marshal(file)
	if err != nil {
		return nil, err
	}
	query := url.Values{"dry_run": {strconv.FormatBool(opts.DryRun)}, "prune": {strconv.FormatBool(opts.Prune)}}
	data, err := h.call(ctx, http.MethodPost, "/setup-file/apply?"+query.Encode(), body)
	if err != nil {
		return nil, err
	}
	return decodeResult(data)
}

func (h apiHub) call(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, h.base+"/api/v1"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+h.token)
	request.Header.Set("Content-Type", "application/yaml")
	client := http.Client{Timeout: time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer func() { _ = response.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(response.Body, 2*setup.MaxBytes))
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusOK && !strings.HasPrefix(response.Header.Get("Content-Type"), "text/html") {
		return data, nil
	}
	var problem struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &problem) == nil && problem.Error.Message != "" {
		return nil, errors.New(problem.Error.Message)
	}
	return nil, fmt.Errorf("%s answered %s", h.base, response.Status)
}
