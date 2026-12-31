package http

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"portlyn/internal/config"
	"portlyn/internal/domain"
)

func TestHandleReadyzReturnsOKWhenDependenciesHealthy(t *testing.T) {
	server := &Server{
		cfg:    config.Config{AppVersion: "test", ProxyHTTPAddr: ":80", ProxyHTTPSAddr: ":443"},
		logger: slog.Default(),
		healthChecks: []HealthCheck{
			NewNamedHealthCheck("database", func(_ context.Context) error { return nil }),
			NewNamedHealthCheck("redis", func(_ context.Context) error { return nil }),
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()

	server.handleReadyz(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("expected status ok, got %#v", body["status"])
	}
}

func TestHandleReadyzReturnsServiceUnavailableWhenDependencyFails(t *testing.T) {
	server := &Server{
		cfg:    config.Config{AppVersion: "test"},
		logger: slog.Default(),
		healthChecks: []HealthCheck{
			NewNamedHealthCheck("database", func(_ context.Context) error { return errors.New("db down") }),
		},
	}

	req := httptest.NewRequest(http.MethodGet, "/readyz", nil)
	rec := httptest.NewRecorder()

	server.handleReadyz(rec, req)

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503, got %d", rec.Code)
	}

	var body struct {
		Status string            `json:"status"`
		Readyz []StatusCondition `json:"readyz"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if body.Status != "error" {
		t.Fatalf("expected overall error, got %q", body.Status)
	}
	if len(body.Readyz) != 1 || body.Readyz[0].Level != HealthLevelError {
		t.Fatalf("expected failed dependency details, got %#v", body.Readyz)
	}
}

func TestHandleLivezAlwaysReturnsOK(t *testing.T) {
	server := &Server{
		cfg:    config.Config{AppVersion: "test"},
		logger: slog.Default(),
	}

	req := httptest.NewRequest(http.MethodGet, "/livez", nil)
	rec := httptest.NewRecorder()

	server.handleLivez(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestEvaluateServiceHealthReturnsPendingWhenServiceNotDeployed(t *testing.T) {
	server := &Server{}

	health := server.evaluateServiceHealth(context.Background(), domain.Service{
		Name:      "Genusswerk",
		Enabled:   true,
		TargetURL: "http://host.docker.internal:333",
	})

	if health.Status != "pending" {
		t.Fatalf("expected pending, got %q", health.Status)
	}
	if health.Error != "" {
		t.Fatalf("expected no error, got %q", health.Error)
	}
}

func TestAPausedServiceIsNotAProblem(t *testing.T) {
	now := time.Now()
	health := (&Server{}).evaluateServiceHealth(context.Background(), domain.Service{Name: "off", TargetURL: "http://127.0.0.1:333", LastDeployedAt: &now})
	if health.Status != "paused" || health.Error != "" {
		t.Fatalf("%+v", health)
	}
}

func TestEvaluateServiceHealthReturnsUnhealthyWhenTargetIsDown(t *testing.T) {
	server := &Server{}
	now := time.Now()

	health := server.evaluateServiceHealth(context.Background(), domain.Service{
		Name:           "Genusswerk",
		Enabled:        true,
		TargetURL:      "http://127.0.0.1:333",
		LastDeployedAt: &now,
	})

	if health.Status != "unhealthy" {
		t.Fatalf("expected unhealthy, got %q", health.Status)
	}
	if health.Error == "" {
		t.Fatal("expected an error message for unhealthy target")
	}
}
