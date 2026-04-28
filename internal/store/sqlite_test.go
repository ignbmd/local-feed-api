package store

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSeedCreatesExpectedRows(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	defer st.Close()

	if err := st.Seed(ctx, SeedOptions{Users: 10, Events: 250, HotUsers: 2, Seed: 7}); err != nil {
		t.Fatal(err)
	}

	total, err := st.CountEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if total != 250 {
		t.Fatalf("expected 250 rows, got %d", total)
	}
}

func TestIndexedFeedReturnsNewestFirst(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	defer st.Close()

	if err := st.Reset(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.InsertEvent(ctx, 1, "old"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.InsertEvent(ctx, 1, "new"); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}

	events, _, err := st.FeedIndexed(ctx, 1, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].Body != "new" || events[1].Body != "old" {
		t.Fatalf("expected newest first, got %#v", events)
	}
}

func TestNaiveMatchesIndexed(t *testing.T) {
	ctx := context.Background()
	st := openTestStore(t)
	defer st.Close()

	if err := st.Seed(ctx, SeedOptions{Users: 20, Events: 500, HotUsers: 3, Seed: 11}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}

	naive, _, err := st.FeedNaive(ctx, 2, 25)
	if err != nil {
		t.Fatal(err)
	}
	indexed, _, err := st.FeedIndexed(ctx, 2, 25)
	if err != nil {
		t.Fatal(err)
	}

	if len(naive) != len(indexed) {
		t.Fatalf("length mismatch: naive=%d indexed=%d", len(naive), len(indexed))
	}
	for i := range naive {
		if naive[i].ID != indexed[i].ID {
			t.Fatalf("event %d mismatch: naive=%#v indexed=%#v", i, naive[i], indexed[i])
		}
	}
}

func openTestStore(t *testing.T) *Store {
	t.Helper()

	st, err := Open(filepath.Join(t.TempDir(), "feed.db"))
	if err != nil {
		t.Fatal(err)
	}
	return st
}
