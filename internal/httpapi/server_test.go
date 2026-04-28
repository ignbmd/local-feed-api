package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"local-feed-api/internal/feed"
	"local-feed-api/internal/metrics"
	"local-feed-api/internal/store"
)

func TestServerFeedAndMetrics(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "feed.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	if err := st.Seed(ctx, store.SeedOptions{Users: 10, Events: 200, HotUsers: 2, Seed: 19}); err != nil {
		t.Fatal(err)
	}
	if err := st.EnsureIndex(ctx); err != nil {
		t.Fatal(err)
	}

	recorder := metrics.New()
	service := feed.NewCached(st, recorder, 100)
	server := httptest.NewServer(New(service, recorder).Handler())
	defer server.Close()

	resp, err := http.Get(server.URL + "/feed/1?limit=10")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var feedBody struct {
		Variant string        `json:"variant"`
		Count   int           `json:"count"`
		Events  []store.Event `json:"events"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&feedBody); err != nil {
		t.Fatal(err)
	}
	if feedBody.Variant != "cached" {
		t.Fatalf("expected cached variant, got %q", feedBody.Variant)
	}
	if feedBody.Count != len(feedBody.Events) || feedBody.Count == 0 {
		t.Fatalf("unexpected feed count: count=%d events=%d", feedBody.Count, len(feedBody.Events))
	}

	metricsResp, err := http.Get(server.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer metricsResp.Body.Close()
	if metricsResp.StatusCode != http.StatusOK {
		t.Fatalf("expected metrics 200, got %d", metricsResp.StatusCode)
	}

	var metricsBody map[string]any
	if err := json.NewDecoder(metricsResp.Body).Decode(&metricsBody); err != nil {
		t.Fatal(err)
	}
	if _, ok := metricsBody["metrics"]; !ok {
		t.Fatal("expected metrics payload")
	}
	if _, ok := metricsBody["service"]; !ok {
		t.Fatal("expected service stats payload")
	}
}
