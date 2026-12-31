package acme

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	acmeproblem "github.com/mholt/acmez/v3/acme"

	"portlyn/internal/config"
	"portlyn/internal/dnscheck"
	"portlyn/internal/dnsprovider"
	"portlyn/internal/domain"
)

func TestCertificateIsIssuedWhenTheNameLeadsHere(t *testing.T) {
	hub := newTestHub(t)
	hub.outside.set("photos.example.com", dnscheck.StateHere, true)
	created, err := hub.EnsureService(context.Background(), hub.service(t, hub.domain(t, "example.com"), "photos"))
	if err != nil || len(created) != 1 {
		t.Fatalf("got %d %v", len(created), err)
	}
	hub.settle()
	item := hub.only(t)
	if item.Status != domain.CertificateStatusIssued || item.LastError != "" || item.Step != "" {
		t.Fatalf("got %+v", item)
	}
	if item.IssuedAt == nil || item.NextRenewalAt == nil || !item.NextRenewalAt.Before(item.ExpiresAt) {
		t.Fatalf("dates are missing: %+v", item)
	}
}

func TestMistakesAreFoundWithoutAskingTheAuthority(t *testing.T) {
	cases := []struct {
		state   dnscheck.State
		known   bool
		code    string
		mention string
	}{
		{dnscheck.StateMissing, true, domain.CertificateFailureNoRecord, "photos.example.com"},
		{dnscheck.StateElsewhere, true, domain.CertificateFailurePointsElsewhere, "203.0.113.5"},
		{dnscheck.StateElsewhere, false, domain.CertificateFailureAddressUnknown, "198.51.100.9"},
		{dnscheck.StatePrivate, true, domain.CertificateFailurePrivateAddress, "own network"},
		{dnscheck.StateCloudflare, true, domain.CertificateFailureNotReachable, "Cloudflare"},
		{dnscheck.StateUnknown, true, domain.CertificateFailureOther, "no name server"},
	}
	for _, tc := range cases {
		t.Run(tc.code, func(t *testing.T) {
			hub := newTestHub(t)
			if !tc.known {
				hub.outside.public = nil
			}
			hub.outside.set("photos.example.com", tc.state, false)
			if _, err := hub.EnsureService(context.Background(), hub.service(t, hub.domain(t, "example.com"), "photos")); err != nil {
				t.Fatal(err)
			}
			hub.settle()
			item := hub.only(t)
			if item.Status != domain.CertificateStatusFailed || item.FailureCode != tc.code || !strings.Contains(item.LastError, tc.mention) {
				t.Fatalf("got %s %s %q", item.Status, item.FailureCode, item.LastError)
			}
			if item.NextAttemptAt == nil || time.Until(*item.NextAttemptAt) > recheckMaxDelay {
				t.Errorf("the hub looks again only at %v", item.NextAttemptAt)
			}
			if asked := hub.authority.names(); len(asked) != 0 {
				t.Errorf("the authority was asked for %v", asked)
			}

			hub.outside.set("photos.example.com", dnscheck.StateHere, true)
			if err := hub.work(context.Background(), item.ID, nil); err != nil {
				t.Fatal(err)
			}
			if fixed := hub.only(t); fixed.Status != domain.CertificateStatusIssued || fixed.FailureCode != "" || fixed.FailureCount != 0 {
				t.Errorf("after the fix: %+v", fixed)
			}
		})
	}
}

func TestUnreachableHubAsksInGrowingIntervals(t *testing.T) {
	hub := newTestHub(t)
	hub.outside.set("example.com", dnscheck.StateHere, false)
	hub.authority.answer(acmeproblem.Problem{Type: acmeproblem.ProblemTypeConnection, Detail: "Timeout during connect"})
	base := hub.domain(t, "example.com")
	item := &domain.Certificate{DomainID: base.ID, PrimaryDomain: "example.com", Type: "single", Status: "pending", ChallengeType: "http-01", IsAutoRenew: true}
	if err := hub.certificates.Create(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	for range 17 {
		if err := hub.work(context.Background(), item.ID, nil); err != nil {
			t.Fatal(err)
		}
	}
	// After the failures 0, 1, 2, 4, 8 and 16.
	if asked := len(hub.authority.names()); asked != 6 {
		t.Errorf("the authority was asked %d times", asked)
	}
	stored := hub.only(t)
	if stored.FailureCode != domain.CertificateFailureNotReachable || !strings.Contains(stored.LastError, "example.com. Port 80") {
		t.Errorf("got %s %q", stored.FailureCode, stored.LastError)
	}

	hub.authority.answer(nil)
	hub.outside.set("example.com", dnscheck.StateHere, true)
	if err := hub.work(context.Background(), item.ID, nil); err != nil {
		t.Fatal(err)
	}
	if hub.only(t).Status != domain.CertificateStatusIssued {
		t.Error("the open port did not lead to an attempt at once")
	}
}

func TestFailuresAreNamed(t *testing.T) {
	overHTTP := &domain.Certificate{PrimaryDomain: "example.com", ChallengeType: domain.CertificateChallengeHTTP01}
	overDNS := &domain.Certificate{PrimaryDomain: "example.com", ChallengeType: domain.CertificateChallengeDNS01}
	problem := func(kind string) error {
		return fmt.Errorf("example.com: obtaining certificate: %w", acmeproblem.Problem{Type: kind, Detail: "detail"})
	}
	for _, tc := range []struct {
		err  error
		item *domain.Certificate
		code string
	}{
		{problem(acmeproblem.ProblemTypeConnection), overHTTP, domain.CertificateFailureNotReachable},
		{problem(acmeproblem.ProblemTypeUnauthorized), overHTTP, domain.CertificateFailurePointsElsewhere},
		{problem(acmeproblem.ProblemTypeUnauthorized), overDNS, domain.CertificateFailureNotPropagated},
		{problem(acmeproblem.ProblemTypeDNS), overHTTP, domain.CertificateFailureNoRecord},
		{problem(acmeproblem.ProblemTypeCAA), overHTTP, domain.CertificateFailureCAA},
		{problem(acmeproblem.ProblemTypeRateLimited), overHTTP, domain.CertificateFailureRateLimited},
		{problem(acmeproblem.ProblemTypeInvalidContact), overHTTP, domain.CertificateFailureEmailRefused},
		{problem(acmeproblem.ProblemTypeRejectedIdentifier), overHTTP, domain.CertificateFailureNameRefused},
		{fmt.Errorf("presenting: %w", &dnsprovider.Error{Provider: "Cloudflare", Message: "403"}), overDNS, domain.CertificateFailureProviderRefused},
		{fmt.Errorf("presenting: %w", &dnsprovider.Error{Provider: "Cloudflare", Unreachable: true}), overDNS, domain.CertificateFailureProviderDown},
		{errors.New("timed out waiting for record to fully propagate"), overDNS, domain.CertificateFailureNotPropagated},
		{errors.New("something else"), overHTTP, domain.CertificateFailureOther},
	} {
		if got := classify(tc.err, tc.item); got.Code != tc.code || got.Message == "" {
			t.Errorf("%v: got %+v, want %s", tc.err, got, tc.code)
		}
	}
}

func TestUnknownFailureShowsItsCause(t *testing.T) {
	err := fmt.Errorf("example.com: obtaining certificate: %w", fmt.Errorf("presenting: %w", errors.New("disk is full")))
	if got := classify(err, &domain.Certificate{}); got.Message != "disk is full" {
		t.Fatalf("got %q", got.Message)
	}
}

func TestChallengeIsAnsweredOnTheOwnPort(t *testing.T) {
	hub := newTestHub(t, func(cfg *config.Config) { cfg.ProxyHTTPAddr = "0.0.0.0:8000" })
	if port := hub.httpACMEIssuer.AltHTTPPort; port != 8000 {
		t.Fatalf("the challenge would be answered on port %d", port)
	}
}

func TestRateLimitWaitsUntilTheNamedTime(t *testing.T) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	failure := classify(acmeproblem.Problem{
		Type:   acmeproblem.ProblemTypeRateLimited,
		Detail: "too many certificates (5) already issued for this exact set of identifiers in the last 168h0m0s, retry after 2027-01-02 07:30:00 UTC: see https://letsencrypt.org/docs/rate-limits/",
	}, &domain.Certificate{})
	if got := failure.nextAttempt(1, now); !got.Equal(time.Date(2027, 1, 2, 7, 31, 0, 0, time.UTC)) {
		t.Fatalf("got %v", got)
	}
}

func TestDelaysGrow(t *testing.T) {
	now := time.Now()
	local := localFailure("x", "y")
	for failures, want := range map[int]time.Duration{1: time.Minute, 3: 3 * time.Minute, 500: 10 * time.Minute} {
		if got := local.nextAttempt(failures, now).Sub(now).Round(time.Second); got != want {
			t.Errorf("own check after %d failures: %s, want %s", failures, got, want)
		}
	}
	refused := &Failure{Code: domain.CertificateFailureOther}
	for failures, want := range map[int]time.Duration{1: 5 * time.Minute, 3: 20 * time.Minute, 500: 24 * time.Hour} {
		if got := refused.nextAttempt(failures, now).Sub(now).Round(time.Second); got != want {
			t.Errorf("refusal after %d failures: %s, want %s", failures, got, want)
		}
	}
}

func TestRenewReplacesAValidCertificate(t *testing.T) {
	hub := newTestHub(t)
	hub.outside.set("example.com", dnscheck.StateHere, true)
	base := hub.domain(t, "example.com")
	item := &domain.Certificate{DomainID: base.ID, PrimaryDomain: "example.com", Type: "single", Status: "pending", ChallengeType: "http-01", IsAutoRenew: true}
	if err := hub.certificates.Create(context.Background(), item); err != nil {
		t.Fatal(err)
	}
	if err := hub.work(context.Background(), item.ID, nil); err != nil || hub.authority.forced != 0 {
		t.Fatalf("first attempt: %v, forced %d", err, hub.authority.forced)
	}
	if err := hub.certificates.SetStatus(context.Background(), item.ID, domain.CertificateStatusRenewing); err != nil {
		t.Fatal(err)
	}
	if err := hub.work(context.Background(), item.ID, nil); err != nil || hub.authority.forced != 1 {
		t.Fatalf("renewal: %v, forced %d", err, hub.authority.forced)
	}
}

func TestWithoutHTTPSNothingIsRequested(t *testing.T) {
	hub := newTestHub(t)
	hub.outside.set("photos.example.com", dnscheck.StateHere, true)
	hub.Suspend()
	created, err := hub.EnsureService(context.Background(), hub.service(t, hub.domain(t, "example.com"), "photos"))
	if err != nil || len(created) != 0 || hub.Active() || hub.HasHTTPS() {
		t.Fatalf("created %d, error %v", len(created), err)
	}
	if status := hub.Status(context.Background()); status.Reason != "https_port_taken" {
		t.Errorf("got %+v", status)
	}
}

func TestOwnAuthorityIsAskedForPrivateNames(t *testing.T) {
	hub := newTestHub(t, func(cfg *config.Config) { cfg.ACMECAURL = "https://ca.home.arpa/acme/directory" })
	if _, err := hub.EnsureService(context.Background(), hub.service(t, hub.domain(t, "home.arpa"), "nas")); err != nil {
		t.Fatal(err)
	}
	hub.settle()
	if asked := hub.authority.names(); !slices.Equal(asked, []string{"nas.home.arpa"}) {
		t.Fatalf("asked for %v", asked)
	}
	for host, want := range map[string]bool{"localhost": false, "app.localhost": false, "192.168.1.4": false, "nas": false, "nas.lan": true} {
		if got := hub.Certifiable(host); got != want {
			t.Errorf("%s: %v", host, got)
		}
	}
}

func TestNoEmailDoesNotWaitForTheTerminal(t *testing.T) {
	hub := newTestHub(t)
	// The library keeps the terminal of the process, so another one has to run it.
	if os.Getenv("PORTLYN_TEST_NO_EMAIL") == "" {
		terminal, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer terminal.Close()
		defer writer.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestNoEmailDoesNotWaitForTheTerminal$")
		child.Env, child.Stdin = append(os.Environ(), "PORTLYN_TEST_NO_EMAIL=1"), terminal
		if out, err := child.CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return
	}
	item := &domain.Certificate{PrimaryDomain: "example.com", ChallengeType: domain.CertificateChallengeHTTP01}
	_, issuer, stop, err := hub.configForCertificate(context.Background(), item, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if err := issuer.PreCheck(context.Background(), []string{"example.com"}, true); err != nil {
		t.Fatal(err)
	}
}
