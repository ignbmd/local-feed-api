package feed

import (
	"context"
	"path/filepath"
	"testing"

	"local-feed-api/internal/metrics"
	"local-feed-api/internal/store"
)

func TestCachedServiceMatchesIndexedAndInvalidatesOnWrite(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	defer st.Close()

	if err := st.Seed(ctx, store.SeedOptions{Users: 10, Events: 300, HotUsers: 2, Seed: 13}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}

	indexed := NewIndexed(st, metrics.New())
	cached := NewCached(st, metrics.New(), 100)

	expected, err := indexed.GetFeed(ctx, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	actual, err := cached.GetFeed(ctx, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	assertSameIDs(t, expected, actual)

	if _, err := cached.AddEvent(ctx, 1, "cache invalidation marker"); err != nil {
		t.Fatal(err)
	}
	after, err := cached.GetFeed(ctx, 1, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) == 0 || after[0].Body != "cache invalidation marker" {
		t.Fatalf("expected new event at top after invalidation, got %#v", after)
	}
}

func TestShardedCacheBuildsWithDefaultShards(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	defer st.Close()

	if err := st.Seed(ctx, store.SeedOptions{Users: 10, Events: 100, HotUsers: 2, Seed: 17}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}

	service := NewShardedCached(st, metrics.New(), 0, 0)
	if _, err := service.GetFeed(ctx, 1, 10); err != nil {
		t.Fatal(err)
	}
	stats := service.Stats()
	if stats["cache_shards"].(int) != 64 {
		t.Fatalf("expected 64 shards, got %#v", stats["cache_shards"])
	}
}

func assertSameIDs(t *testing.T, expected, actual []store.Event) {
	t.Helper()
	if len(expected) != len(actual) {
		t.Fatalf("length mismatch: expected=%d actual=%d", len(expected), len(actual))
	}
	for i := range expected {
		if expected[i].ID != actual[i].ID {
			t.Fatalf("event %d mismatch: expected=%#v actual=%#v", i, expected[i], actual[i])
		}
	}
}

func openTestStore(t *testing.T) *store.Store {
	t.Helper()

	st, err := store.Open(filepath.Join(t.TempDir(), "feed.db"))
	if err != nil {
		t.Fatal(err)
	}
	return st
}
