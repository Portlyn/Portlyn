package proxy

import (
	"context"
	"errors"
	"testing"
	"time"

	"portlyn/internal/domain"
	"portlyn/internal/routing"
	"portlyn/internal/store"
)

type awayCache struct {
	ConfigCache
	away bool
}

func (c *awayCache) InvalidateHost(ctx context.Context, host string) error {
	if c.away {
		return errors.New("connection refused")
	}
	return c.ConfigCache.InvalidateHost(ctx, host)
}

func (c *awayCache) InvalidateAll(ctx context.Context) error {
	if c.away {
		return errors.New("connection refused")
	}
	return c.ConfigCache.InvalidateAll(ctx)
}

type fixedStamp struct{ stamp store.ChangeStamp }

func (f *fixedStamp) Stamp(context.Context) (store.ChangeStamp, error) { return f.stamp, nil }

func TestAChangeCountsWhileTheSharedCacheIsAway(t *testing.T) {
	route := protectedRoute("http://127.0.0.1:1")
	g := newKeyGate(t, ManagerOptions{}, route)
	cache := &awayCache{ConfigCache: NewInMemoryConfigCache()}
	g.manager.cache = cache
	g.manager.changes = &fixedStamp{}
	ctx := t.Context()
	if err := cache.SetRoutesForHost(ctx, route.Host, []routing.RouteConfig{{ServiceID: 1, Host: route.Host, EffectivePolicy: domain.AccessPolicy{AccessMode: domain.AccessModePublic}}}, time.Hour); err != nil {
		t.Fatal(err)
	}

	cache.away = true
	if err := g.manager.InvalidateHost(ctx, route.Host); err != nil {
		t.Errorf("a saved change is reported as failed: %v", err)
	}
	watch := changeWatch{again: true}
	g.manager.followChanges(ctx, &watch)
	g.manager.followChanges(ctx, &watch)

	if _, found, _ := cache.GetRoutesForHost(ctx, route.Host); !found {
		t.Fatal("the shared cache is empty already")
	}

	cache.away = false
	g.manager.followChanges(ctx, &watch)
	if _, found, _ := cache.GetRoutesForHost(ctx, route.Host); found {
		t.Error("old settings stay in the shared cache")
	}
}
