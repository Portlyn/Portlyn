package proxy

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"portlyn/internal/domain"
)

func TestOneReasonAnswersAtATime(t *testing.T) {
	const mac = "00:11:22:33:44:55"
	maintenance := domain.Maintenance{On: true, WhenDown: true}
	whenDown := domain.Maintenance{WhenDown: true}
	redirect := &domain.ServiceRedirect{}
	for _, c := range []struct {
		name     string
		paused   bool
		delivery domain.StoredDelivery
		mac      string
		waited   bool
		status   int
		code     string
		packets  int
	}{
		{"paused", true, domain.StoredDelivery{Maintenance: maintenance}, mac, false, 503, "paused", 0},
		{"paused redirect", true, domain.StoredDelivery{Maintenance: maintenance, Redirect: redirect}, "", false, 503, "paused", 0},
		{"maintenance", false, domain.StoredDelivery{Maintenance: maintenance}, mac, false, 503, "maintenance", 0},
		{"maintained redirect", false, domain.StoredDelivery{Maintenance: maintenance, Redirect: redirect}, "", false, 503, "maintenance", 0},
		{"redirect", false, domain.StoredDelivery{Maintenance: whenDown, Redirect: redirect}, "", false, 307, "", 0},
		{"waking", false, domain.StoredDelivery{Maintenance: whenDown}, mac, false, 503, "target_waking", 1},
		{"page while down after waiting", false, domain.StoredDelivery{Maintenance: whenDown}, mac, true, 503, "maintenance", 0},
		{"gave up waiting", false, domain.StoredDelivery{}, mac, true, 503, "target_asleep", 0},
		{"page while down", false, domain.StoredDelivery{Maintenance: whenDown}, "", false, 503, "maintenance", 0},
		{"not answering", false, domain.StoredDelivery{}, "", false, 502, "upstream_unavailable", 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			targets := []domain.ServiceTarget{{URL: closedAddress(t), MAC: c.mac}, {URL: closedAddress(t)}}
			route := routeTo(targets...)
			if c.delivery.Redirect != nil {
				route.Service.Targets = nil
			}
			route.Paused, route.Delivery = c.paused, c.delivery
			m := newRuntimeManager(route)
			packets := make(chan uint, 10)
			m.SetWaker(func(_ context.Context, _ domain.Service, target domain.ServiceTarget) error {
				packets <- target.ID
				return nil
			})
			if c.waited {
				now := time.Now()
				m.wakes.waits = map[uint]*wakeWait{1: {started: now.Add(-wakeLimit - time.Second), visited: now, asked: now}}
			}
			rec := request(m, http.MethodGet, "", nil)
			if rec.Code != c.status || !strings.Contains(rec.Body.String(), c.code) || strings.Count(rec.Body.String(), `"code"`) > 1 {
				t.Fatalf("%d %s", rec.Code, rec.Body)
			}
			for range c.packets {
				select {
				case <-packets:
				case <-time.After(5 * time.Second):
					t.Fatal("nobody woke the machine")
				}
			}
			time.Sleep(20 * time.Millisecond)
			if len(packets) != 0 {
				t.Fatal("the machine was woken for nothing")
			}
		})
	}
}

func TestSettingsApplyToEveryTarget(t *testing.T) {
	slow := make(chan struct{})
	defer close(slow)
	calls := 0
	second := startApp(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		_, _ = io.Copy(io.Discard, r.Body)
		if r.URL.Path == "/slow" {
			select {
			case <-slow:
			case <-r.Context().Done():
			}
			return
		}
		w.Header().Set("Set-Cookie", "session=1; Path=/")
		w.Header().Set("X-Seen", r.Header.Get("X-Theme"))
	})
	route := routeTo(domain.ServiceTarget{URL: closedAddress(t)}, domain.ServiceTarget{URL: second.URL + "/base"}, domain.ServiceTarget{URL: second.URL})
	route.Path, route.Service.SpreadTargets = "/app", true
	route.Delivery = domain.StoredDelivery{
		UploadMB:        1,
		AnswerSeconds:   1,
		RequestHeaders:  []domain.HeaderRule{{Name: "X-Theme", Value: "dark"}},
		ResponseHeaders: []domain.HeaderRule{{Name: "Set-Cookie", Remove: true}},
	}
	m := newRuntimeManager(route)
	for range 3 {
		rec := askWith(m, http.MethodGet, "http://app.example.com/app/", nil, nil)
		cookies := rec.Result().Cookies()
		if rec.Code != http.StatusOK || rec.Header().Get("X-Seen") != "dark" {
			t.Fatalf("%d %v", rec.Code, rec.Header())
		}
		if len(cookies) != 1 || !strings.HasPrefix(cookies[0].Name, targetCookie) || cookies[0].Path != "/app" {
			t.Fatalf("the visitor is not kept on a target: %v", cookies)
		}
	}
	calls = 0
	if rec := askWith(m, http.MethodPost, "http://app.example.com/app/", strings.NewReader(strings.Repeat("x", 2<<20)), nil); rec.Code != http.StatusRequestEntityTooLarge || calls != 0 {
		t.Fatalf("too large: %d after %d calls", rec.Code, calls)
	}
	unknown := io.MultiReader(strings.NewReader(strings.Repeat("x", 2<<20)))
	if rec := askWith(m, http.MethodPost, "http://app.example.com/app/", unknown, nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("too large without a length: %d", rec.Code)
	}
	route.Service.Targets, route.Path = route.Service.Targets[2:], "/"
	route.Service.TargetURL, route.TargetURL = second.URL, second.URL
	if rec := askWith(newRuntimeManager(route), http.MethodGet, "http://app.example.com/slow", nil, nil); rec.Code != http.StatusGatewayTimeout {
		t.Fatalf("too slow: %d %s", rec.Code, rec.Body)
	}
}
