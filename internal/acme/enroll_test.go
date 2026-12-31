package acme

import (
	"context"
	"slices"
	"testing"
	"time"

	"portlyn/internal/config"
	"portlyn/internal/dnscheck"
	"portlyn/internal/domain"
)

func namesOf(items []domain.Certificate) [][]string {
	var out [][]string
	for i := range items {
		out = append(out, certificateNames(&items[i]))
	}
	return out
}

func TestServicesThatNeedNoCertificate(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	for _, name := range []string{"localhost", "nas.lan", "home.arpa", "app.internal", "box.test", "single"} {
		created, err := hub.EnsureService(ctx, hub.service(t, hub.domain(t, name), ""))
		if err != nil || len(created) != 0 {
			t.Errorf("%s: %v %v", name, namesOf(created), err)
		}
	}
	base := hub.domain(t, "example.com")
	plain := hub.service(t, base, "plain")
	plain.TLSMode = "none"
	if created, err := hub.EnsureService(ctx, plain); err != nil || len(created) != 0 {
		t.Errorf("without tls: %v %v", namesOf(created), err)
	}
	if created, err := hub.EnsureService(ctx, hub.service(t, base, "*")); err != nil || len(created) != 0 {
		t.Errorf("a wildcard without a DNS provider: %v %v", namesOf(created), err)
	}
}

func TestCoveredHostsAreLeftAlone(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "example.com")
	service := hub.service(t, base, "photos")
	for want := range []int{1, 0} {
		created, err := hub.EnsureService(ctx, service)
		if err != nil || len(created) != 1-want {
			t.Fatalf("round %d: %v %v", want, namesOf(created), err)
		}
	}
	deeper := hub.service(t, base, "a.b")
	if created, err := hub.EnsureService(ctx, deeper); err != nil || len(created) != 1 {
		t.Fatalf("a.b: %v %v", namesOf(created), err)
	}
}

func TestOneCertificateForTheWholeDomain(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	provider := hub.provider(t, "Cloudflare", "example.com")
	base := hub.domain(t, "example.com")

	created, err := hub.EnsureDomain(ctx, base)
	if err != nil || len(created) != 1 {
		t.Fatalf("got %v %v", namesOf(created), err)
	}
	item := created[0]
	if !slices.Equal(certificateNames(&item), []string{"*.example.com", "example.com"}) || item.ChallengeType != domain.CertificateChallengeDNS01 ||
		item.DNSProviderID == nil || *item.DNSProviderID != provider.ID || item.Type != domain.CertificateTypeWildcard {
		t.Fatalf("got %+v", item)
	}
	if created, err := hub.EnsureService(ctx, hub.service(t, base, "photos")); err != nil || len(created) != 0 {
		t.Fatalf("a covered service asked again: %v %v", namesOf(created), err)
	}
	created, err = hub.EnsureService(ctx, hub.service(t, base, "*.lab"))
	if err != nil || !slices.Equal(namesOf(created)[0], []string{"*.lab.example.com", "lab.example.com"}) {
		t.Fatalf("got %v %v", namesOf(created), err)
	}
}

func TestDomainWithoutProviderIsOnlyRequestedWhenItLeadsHere(t *testing.T) {
	for state, want := range map[dnscheck.State]int{dnscheck.StateHere: 1, dnscheck.StateElsewhere: 0, dnscheck.StateMissing: 0} {
		hub := newTestHub(t)
		hub.outside.set("example.com", state, true)
		if _, err := hub.EnsureDomain(context.Background(), hub.domain(t, "example.com")); err != nil {
			t.Fatal(err)
		}
		hub.settle()
		items, err := hub.certificates.List(context.Background())
		if err != nil || len(items) != want {
			t.Errorf("%s: %v %v", state, namesOf(items), err)
		}
	}
}

func TestNamesThatRedirectGetACertificate(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "example.com")
	base.WWWRedirect = domain.WWWToBare
	if err := hub.domains.Update(ctx, &base); err != nil {
		t.Fatal(err)
	}
	created, err := hub.EnsureDomain(ctx, base)
	if err != nil || len(created) != 1 || created[0].PrimaryDomain != "www.example.com" {
		t.Fatalf("got %v %v", namesOf(created), err)
	}
	if err := hub.certificates.Delete(ctx, created[0].ID); err != nil {
		t.Fatal(err)
	}
	if err := hub.EnsureAll(ctx); err != nil || hub.only(t).PrimaryDomain != "www.example.com" {
		t.Fatalf("not requested after a start: %v", err)
	}
	hub.settle()
}

func TestProviderThatComesLaterReplacesFailedRequests(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "example.com")
	if _, err := hub.EnsureService(ctx, hub.service(t, base, "photos")); err != nil {
		t.Fatal(err)
	}
	hub.settle()
	if hub.only(t).Status != domain.CertificateStatusFailed {
		t.Fatal("expected the request to fail without a record")
	}
	hub.provider(t, "Cloudflare", "example.com")
	if _, err := hub.EnsureDomain(ctx, base); err != nil {
		t.Fatal(err)
	}
	hub.settle()
	if item := hub.only(t); item.PrimaryDomain != "*.example.com" || item.Status != domain.CertificateStatusIssued {
		t.Fatalf("got %+v", item)
	}
}

func TestProviderIsChosenByItsDomains(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "home.example.com")
	pick := func() string {
		t.Helper()
		provider, err := hub.ProviderFor(ctx, base)
		if err != nil {
			t.Fatal(err)
		}
		if provider == nil {
			return ""
		}
		return provider.Name
	}
	if got := pick(); got != "" {
		t.Errorf("without any: %q", got)
	}
	first := hub.provider(t, "unknown list")
	if got := pick(); got != "unknown list" {
		t.Errorf("the only one: %q", got)
	}
	hub.provider(t, "parent", "example.com", "other.org")
	if got := pick(); got != "parent" {
		t.Errorf("one that lists the domain: %q", got)
	}
	hub.provider(t, "exact", "home.example.com")
	if got := pick(); got != "exact" {
		t.Errorf("the closer one: %q", got)
	}
	base.DNSProviderID = &first.ID
	if got := pick(); got != "unknown list" {
		t.Errorf("the chosen one: %q", got)
	}
	first.IsActive = false
	if err := hub.dnsProviders.Update(ctx, &first); err != nil {
		t.Fatal(err)
	}
	if got := pick(); got != "" {
		t.Errorf("a paused one was used: %q", got)
	}
}

func TestStartCoversTheDashboardAndServices(t *testing.T) {
	hub := newTestHub(t, func(cfg *config.Config) { cfg.FrontendBaseURL = "https://Portlyn.example.com" })
	ctx := context.Background()
	hub.service(t, hub.domain(t, "example.org"), "blog")
	for range 2 {
		if err := hub.EnsureAll(ctx); err != nil {
			t.Fatal(err)
		}
	}
	items, err := hub.certificates.List(ctx)
	if err != nil || len(items) != 2 || items[0].PrimaryDomain != "portlyn.example.com" || items[1].PrimaryDomain != "blog.example.org" {
		t.Fatalf("got %v %v", namesOf(items), err)
	}
	if base, err := hub.domains.GetByName(ctx, "portlyn.example.com"); err != nil || base.Type != "subdomain" {
		t.Fatalf("the domain of the dashboard is missing: %v", err)
	}
}

func TestAMovedDashboardGetsACertificate(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	hub.service(t, hub.domain(t, "example.org"), "blog")
	settings, err := hub.settings.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings.FrontendBaseURL = "https://new.example.com"
	if err := hub.settings.Upsert(ctx, settings); err != nil {
		t.Fatal(err)
	}
	created, err := hub.EnsureDashboard(ctx)
	if err != nil || !slices.ContainsFunc(created, func(item domain.Certificate) bool { return item.PrimaryDomain == "new.example.com" }) ||
		slices.ContainsFunc(created, func(item domain.Certificate) bool { return item.PrimaryDomain == "blog.example.org" }) {
		t.Fatalf("got %v %v", namesOf(created), err)
	}
}

func TestOnlyWhatIsDueIsWorkedOn(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "example.com")
	now := time.Now().UTC()
	later, earlier := now.Add(time.Hour), now.Add(-time.Minute)
	create := func(name, status string, expires time.Time, next *time.Time, renew, imported bool) {
		t.Helper()
		hub.outside.set(name, dnscheck.StateHere, true)
		if err := hub.certificates.Create(ctx, &domain.Certificate{
			DomainID: base.ID, PrimaryDomain: name, Type: "single", Status: status, ChallengeType: "http-01",
			ExpiresAt: expires, NextAttemptAt: next, IsAutoRenew: renew, Imported: imported,
		}); err != nil {
			t.Fatal(err)
		}
	}
	soon, far := now.Add(10*24*time.Hour), now.Add(80*24*time.Hour)
	create("new.example.com", "pending", time.Time{}, nil, true, false)
	create("again.example.com", "renewing", far, nil, true, false)
	create("due.example.com", "failed", time.Time{}, &earlier, true, false)
	create("soon.example.com", "expiring_soon", soon, nil, true, false)
	create("waits.example.com", "failed", time.Time{}, &later, true, false)
	create("valid.example.com", "issued", far, nil, true, false)
	create("manual.example.com", "expiring_soon", soon, nil, false, false)
	create("own.example.com", "expiring_soon", soon, nil, true, true)

	hub.RequestDue(ctx)
	hub.settle()
	asked := hub.authority.names()
	slices.Sort(asked)
	if want := []string{"again.example.com", "due.example.com", "new.example.com", "soon.example.com"}; !slices.Equal(asked, want) {
		t.Fatalf("asked for %v, want %v", asked, want)
	}
}

func TestTwoHubsDoNotRequestTheSameCertificate(t *testing.T) {
	first := newTestHub(t)
	second := attachTestHub(t, first.cfg, first.db)
	ctx := context.Background()
	base := first.domain(t, "example.com")
	item := &domain.Certificate{DomainID: base.ID, PrimaryDomain: "example.com", Type: "single", Status: "pending", ChallengeType: "http-01", IsAutoRenew: true}
	if err := first.certificates.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	for _, hub := range []*testHub{first, second} {
		hub.outside.set("example.com", dnscheck.StateHere, true)
	}
	first.authority.block = make(chan struct{})
	first.RequestDue(ctx)
	for len(first.authority.names()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	second.RequestDue(ctx)
	second.settle()
	close(first.authority.block)
	first.settle()
	second.RequestDue(ctx)
	second.settle()
	if asked := second.authority.names(); len(asked) != 0 {
		t.Fatalf("the second hub asked for %v", asked)
	}
	if got := first.only(t); got.Status != domain.CertificateStatusIssued {
		t.Fatalf("got %+v", got)
	}
}

func TestEditDuringAnAttemptIsNotLost(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	base := hub.domain(t, "example.com")
	hub.outside.set("old.example.com", dnscheck.StateHere, true)
	hub.outside.set("new.example.com", dnscheck.StateHere, true)
	item := &domain.Certificate{DomainID: base.ID, PrimaryDomain: "old.example.com", Type: "single", Status: "pending", ChallengeType: "http-01", IsAutoRenew: true}
	if err := hub.certificates.Create(ctx, item); err != nil {
		t.Fatal(err)
	}
	hub.authority.block = make(chan struct{})
	hub.Request(item.ID)
	for len(hub.authority.names()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	edited, err := hub.certificates.GetByID(ctx, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	edited.PrimaryDomain = "new.example.com"
	if err := hub.certificates.Update(ctx, edited); err != nil {
		t.Fatal(err)
	}
	hub.Request(item.ID)
	close(hub.authority.block)
	hub.settle()
	if got := hub.only(t); got.PrimaryDomain != "new.example.com" || got.Status != domain.CertificateStatusIssued {
		t.Fatalf("got %+v", got)
	}
	if asked := hub.authority.names(); !slices.Equal(asked, []string{"old.example.com", "new.example.com"}) {
		t.Fatalf("asked for %v", asked)
	}
}

func TestDuckDNSIsNotAskedForOtherDomains(t *testing.T) {
	hub := newTestHub(t)
	ctx := context.Background()
	provider := hub.provider(t, "duck")
	provider.Type = domain.DNSProviderTypeDuckDNS
	if err := hub.dnsProviders.Update(ctx, &provider); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"example.com": false, "home.duckdns.org": true} {
		found, err := hub.ProviderFor(ctx, hub.domain(t, name))
		if err != nil || (found != nil) != want {
			t.Errorf("%s: got %v %v", name, found, err)
		}
	}
}
