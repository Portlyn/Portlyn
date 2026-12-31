package traffic

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"testing"
	"time"

	"portlyn/internal/accesslog"
	"portlyn/internal/domain"
	"portlyn/internal/portforward"
)

type fakeStore struct {
	fail     bool
	hours    map[hourKey]domain.TrafficHour
	visitors map[visitorKey][]byte
}

func (f *fakeStore) Add(_ context.Context, hours []domain.TrafficHour, visitors []domain.TrafficVisitors) error {
	if f.fail {
		return errors.New("database is gone")
	}
	for _, item := range hours {
		key := hourKey{item.Hour, item.Kind, item.Target}
		sum := f.hours[key]
		plus(&sum, item)
		f.hours[key] = sum
	}
	for _, item := range visitors {
		f.visitors[visitorKey{item.Day, item.Target}] = item.Sketch
	}
	return nil
}

func (f *fakeStore) DropBefore(context.Context, time.Time) error { return nil }

func newCounter() (*Counter, *fakeStore, *time.Time) {
	now := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	fake := &fakeStore{hours: map[hourKey]domain.TrafficHour{}, visitors: map[visitorKey][]byte{}}
	return NewCounter(Options{Store: fake, Key: []byte("key"), Now: func() time.Time { return now }}), fake, &now
}

func TestRequestsAreCountedForWhatTheyAre(t *testing.T) {
	counter, fake, now := newCounter()
	ask := func(entry accesslog.Entry) {
		entry.ServiceID, entry.RemoteAddr, entry.Country, entry.Bytes, entry.BytesIn = 4, "203.0.113.7", "DE", 100, 10
		counter.Request(entry)
	}
	ask(accesslog.Entry{Outcome: "proxied", Status: 200})
	ask(accesslog.Entry{Outcome: "proxied", Status: 404})
	ask(accesslog.Entry{Outcome: "proxied", Status: 502})
	ask(accesslog.Entry{Outcome: "denied", Reason: "blocked_country", Status: 403})
	ask(accesslog.Entry{Outcome: "denied", Reason: "login_required", Status: 302})
	fake.fail = true
	if counter.Save(context.Background()) == nil {
		t.Fatal("no error")
	}
	fake.fail = false
	ask(accesslog.Entry{Outcome: "proxied", Status: 200})
	for range 2 {
		if err := counter.Save(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	hour := now.Unix() / 3600
	want := domain.TrafficHour{Requests: 6, Errors: 1, Refused: 1, BytesIn: 60, BytesOut: 600}
	for _, key := range []hourKey{{hour, "service", "4"}, {hour, "country", "DE"}} {
		if got := fake.hours[key]; got != want {
			t.Errorf("%v: %+v", key, got)
		}
	}
	for _, target := range []string{"4", "all"} {
		if got := ParseSketch(fake.visitors[visitorKey{hour / 24, target}]).Count(); got != 1 {
			t.Errorf("%s: %d visitors", target, got)
		}
	}
}

func TestOnlyPeopleWhoGotInAreVisitors(t *testing.T) {
	for name, c := range map[string]struct {
		entry accesslog.Entry
		want  string
	}{
		"visitor":        {accesslog.Entry{ServiceID: 1, Outcome: "proxied", RemoteAddr: "::ffff:203.0.113.7"}, "203.0.113.7"},
		"IPv6 device":    {accesslog.Entry{ServiceID: 1, Outcome: "proxied", RemoteAddr: "2001:db8:1:2:aaaa::1"}, "2001:db8:1:2::"},
		"refused":        {accesslog.Entry{ServiceID: 1, Outcome: "denied", RemoteAddr: "203.0.113.7"}, ""},
		"no service":     {accesslog.Entry{Outcome: "proxied", RemoteAddr: "203.0.113.7"}, ""},
		"strange source": {accesslog.Entry{ServiceID: 1, Outcome: "proxied", RemoteAddr: "@"}, ""},
	} {
		addr, ok := visitorOf(c.entry)
		if ok != (c.want != "") || ok && addr.String() != c.want {
			t.Errorf("%s: %s %v", name, addr, ok)
		}
	}
}

func TestTheHashOfAnAddressChangesEveryDay(t *testing.T) {
	counter, _, now := newCounter()
	addr := netip.MustParseAddr("203.0.113.7")
	today := counter.hash(*now, addr)
	if counter.hash(now.Add(time.Hour), addr) != today {
		t.Fatal("it changed within a day")
	}
	if counter.hash(now.Add(24*time.Hour), addr) == today {
		t.Fatal("a visitor can be followed from day to day")
	}
	if other := NewCounter(Options{Key: []byte("other")}); other.hash(*now, addr) == today {
		t.Fatal("the key does not matter")
	}
}

func TestPortsAddWhatTheyGained(t *testing.T) {
	counter, fake, now := newCounter()
	totals := map[uint]portforward.Totals{3: {Connections: 5, Refused: 1, BytesIn: 100, BytesOut: 200}}
	counter.totals = func() map[uint]portforward.Totals { return totals }
	save := func() {
		if err := counter.Save(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	save()
	*now = now.Add(time.Hour)
	totals = map[uint]portforward.Totals{3: {Connections: 7, Refused: 1, BytesIn: 100, BytesOut: 900}}
	save()
	save()
	hour := now.Unix() / 3600
	if got := fake.hours[hourKey{hour - 1, "port", "3"}]; got != (domain.TrafficHour{Requests: 6, Refused: 1, BytesIn: 100, BytesOut: 200}) {
		t.Errorf("%+v", got)
	}
	if got := fake.hours[hourKey{hour, "port", "3"}]; got != (domain.TrafficHour{Requests: 2, BytesOut: 700}) {
		t.Errorf("%+v", got)
	}
}

func TestASketchIsCloseAndSurvivesStoring(t *testing.T) {
	counter, _, now := newCounter()
	for _, want := range []int{0, 1, 10, 300, 5000, 100_000} {
		one, two := &Sketch{}, &Sketch{}
		for i := range want {
			hash := counter.hash(*now, netip.MustParseAddr(fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255)))
			one.Add(hash)
			if i%2 == 0 {
				two.Add(hash)
			}
		}
		merged := ParseSketch(two.Bytes())
		merged.Merge(ParseSketch(one.Bytes()))
		if got := merged.Count(); math.Abs(float64(got)-float64(want)) > float64(want)*0.1 {
			t.Errorf("%d visitors were counted as %d", want, got)
		}
		if size := len(one.Bytes()); size > sketchSize {
			t.Errorf("%d bytes", size)
		}
	}
	ParseSketch([]byte{255, 255, 3, 1})
}
