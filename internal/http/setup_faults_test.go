package http

import (
	"context"
	"crypto/rand"
	"errors"
	stdhttp "net/http"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/setup"
)

func setupProblem(t *testing.T, server *Server, text string) string {
	t.Helper()
	_, err := server.ApplySetup(context.Background(), parseSetup(t, text), SetupOptions{})
	if err == nil {
		t.Fatalf("applied without a problem:\n%s", text)
	}
	return err.Error()
}

func TestSetupNeverGuessesWhichEntryIsMeant(t *testing.T) {
	ctx := context.Background()
	server := newSetupTestServer(t)
	for text, want := range map[string]string{
		"nodes: [{name: nas}, {name: nas}]":                   "node nas: is in the file twice",
		"domains: [{name: example.com}, {name: Example.com}]": "domain Example.com: is in the file twice",
		"domains: [{name: example.com}]\nservices:\n" +
			"  - {name: One, domain: example.com, target_url: 'http://10.0.0.1'}\n" +
			"  - {name: Two, domain: example.com, target_url: 'http://10.0.0.2'}\n": "service Two: is in the file twice",
	} {
		if problem := setupProblem(t, server, text); problem != want {
			t.Errorf("got %q, want %q", problem, want)
		}
	}
	for range 2 {
		if err := server.nodes.Create(ctx, &domain.Node{Name: "old", Status: domain.NodeStatusUnknown}); err != nil {
			t.Fatal(err)
		}
	}
	if problem := setupProblem(t, server, "nodes: [{name: old}]"); !strings.Contains(problem, `more than one node called "old"`) {
		t.Fatal(problem)
	}
	if count, _ := server.nodes.Count(ctx); count != 2 {
		t.Fatalf("%d nodes instead of 2", count)
	}
}

func TestSetupRefusesWhatIsNoSecret(t *testing.T) {
	server := newSetupTestServer(t)
	applySetup(t, server, "settings: { smtp_password: { env: TEST_SETUP_SMTP } }", SetupOptions{})
	if problem := setupProblem(t, server, "settings: { smtp_password: { evn: TEST_SETUP_SMTP } }"); !strings.Contains(problem, "smtp_password") {
		t.Fatal(problem)
	}
}

func TestSetupShowsRulesInWordsAndExportsThemShort(t *testing.T) {
	server := newSetupTestServer(t)
	const text = `
domains: [{name: example.com}]
services:
  - name: Wiki
    domain: example.com
    target_url: http://10.0.0.1
    access_rules:
      - { action: deny, paths: [/admin] }
      - { action: allow, sources: [10.0.0.0/8, 192.168.0.0/16] }
`
	words := setupWords(applySetup(t, server, text, SetupOptions{}))
	if !strings.Contains(words, "access_rules: action deny, paths /admin; action allow, sources 10.0.0.0/8, 192.168.0.0/16\n") {
		t.Fatal(words)
	}
	exported, err := server.ExportSetup(context.Background(), 0)
	_, services, _ := strings.Cut(string(exported), "services:")
	if err != nil || strings.Contains(services, `""`) || strings.Contains(services, "[]") {
		t.Fatalf("%v\n%s", err, exported)
	}
	if again := applySetup(t, server, string(exported), SetupOptions{}); len(again.Changes) != 0 {
		t.Fatal(setupWords(again))
	}
}

func TestPreparedNodeIsTakenOnceOnPostgres(t *testing.T) {
	ctx := context.Background()
	server := newSetupTestServer(t, onTestPostgres(t))
	for range 20 {
		name := rand.Text()
		if err := server.nodes.Create(ctx, &domain.Node{Name: name, Status: domain.NodeStatusUnknown}); err != nil {
			t.Fatal(err)
		}
		var ids [4]uint
		var wg sync.WaitGroup
		for i := range ids {
			wg.Go(func() {
				now := time.Now().UTC()
				node := &domain.Node{Name: name, HeartbeatTokenHash: rand.Text(), LastSeenAt: &now, LastHeartbeatAt: &now, Status: domain.NodeStatusOnline}
				if _, err := server.nodes.EnrollWithToken(ctx, node, 0, false, now, nil); err != nil {
					t.Error(err)
				}
				ids[i] = node.ID
			})
		}
		wg.Wait()
		slices.Sort(ids[:])
		if len(slices.Compact(slices.Clone(ids[:]))) != len(ids) {
			t.Fatalf("two agents share a node: %v", ids)
		}
	}
}

func TestSetupSurvivesAPanic(t *testing.T) {
	server := newSetupTestServer(t)
	_, err := server.callHandler(context.Background(), func(stdhttp.ResponseWriter, *stdhttp.Request) { panic("broken") }, stdhttp.MethodPost, nil, nil)
	if !errors.Is(err, errInternalSetup) {
		t.Fatal(err)
	}
}

func TestSetupNamesTheProblemBehindAnInternalError(t *testing.T) {
	server := newSetupTestServer(t)
	kind := setupKindOf(setup.Domains)
	create := kind.create
	defer func() { kind.create = create }()
	kind.create = func(*Server) stdhttp.HandlerFunc {
		return func(w stdhttp.ResponseWriter, _ *stdhttp.Request) { w.WriteHeader(stdhttp.StatusInternalServerError) }
	}
	problem := setupProblem(t, server, "nodes: [{name: nas, typo: x}]\ndomains: [{name: example.com}]")
	if problem != `node nas: unknown field "typo"` {
		t.Fatal(problem)
	}
}

func TestMissingSetupFileIsSaidWithoutItsPath(t *testing.T) {
	server := newSetupTestServer(t)
	path := filepath.Join(t.TempDir(), "home.yaml")
	if server.applySetupFile(context.Background(), path, nil); server.setup.problem != "the file is missing" {
		t.Fatal(server.setup.problem)
	}
}

func TestSetupLeavesNothingRunning(t *testing.T) {
	server := newSetupTestServer(t)
	applySetup(t, server, wholeSetup, SetupOptions{})
	before := runtime.NumGoroutine()
	for range 20 {
		applySetup(t, server, wholeSetup, SetupOptions{DryRun: true})
	}
	time.Sleep(50 * time.Millisecond)
	if after := runtime.NumGoroutine(); after > before+5 {
		t.Fatalf("%d goroutines instead of %d", after, before)
	}
}
