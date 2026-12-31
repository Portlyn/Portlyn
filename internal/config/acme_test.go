package config

import "testing"

func TestCertificatesAreOnWithoutBeingAsked(t *testing.T) {
	cases := []struct {
		name            string
		env             map[string]string
		enabled, forced bool
	}{
		{"nothing set", nil, true, false},
		{"empty like in docker compose", map[string]string{"ACME_ENABLED": ""}, true, false},
		{"turned off", map[string]string{"ACME_ENABLED": "false"}, false, false},
		{"turned on", map[string]string{"ACME_ENABLED": "true"}, true, true},
		{"no https listener", map[string]string{"PROXY_HTTPS_ADDR": ""}, false, false},
		{"own certificate file", map[string]string{"TLS_CERT_FILE": "/tls/cert.pem", "TLS_KEY_FILE": "/tls/key.pem"}, false, false},
		{"development on localhost", map[string]string{"ALLOW_INSECURE_DEV_MODE": "true"}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			setStrongSecrets(t)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatalf("load config: %v", err)
			}
			if cfg.ACMEEnabled != tc.enabled || cfg.ACMERequired != tc.forced {
				t.Fatalf("enabled %v required %v, want %v and %v", cfg.ACMEEnabled, cfg.ACMERequired, tc.enabled, tc.forced)
			}
			if !cfg.ACMELeader {
				t.Fatal("a single hub has to renew without ACME_LEADER")
			}
		})
	}
}

func TestRedirectIsOnlyFixedWhenSet(t *testing.T) {
	setStrongSecrets(t)
	for value, want := range map[string]string{"": "unset", "true": "true", "false": "false"} {
		t.Setenv("REDIRECT_HTTP_TO_HTTPS", value)
		cfg, err := Load()
		if err != nil {
			t.Fatalf("load config: %v", err)
		}
		got := "unset"
		if cfg.RedirectHTTPToHTTPS != nil {
			got = map[bool]string{true: "true", false: "false"}[*cfg.RedirectHTTPToHTTPS]
		}
		if got != want {
			t.Errorf("REDIRECT_HTTP_TO_HTTPS=%q gives %s, want %s", value, got, want)
		}
	}
}
