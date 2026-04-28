package metrics

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type Recorder struct {
	requests     atomic.Int64
	errors       atomic.Int64
	dbQueries    atomic.Int64
	dbDurationNs atomic.Int64
	cacheHits    atomic.Int64
	cacheMisses  atomic.Int64
	evictions    atomic.Int64

	mu        sync.Mutex
	latencies []time.Duration
}

type Snapshot struct {
	Requests       int64   `json:"requests"`
	Errors         int64   `json:"errors"`
	DBQueries      int64   `json:"db_queries"`
	AvgDBMillis    float64 `json:"avg_db_millis"`
	CacheHits      int64   `json:"cache_hits"`
	CacheMisses    int64   `json:"cache_misses"`
	CacheEvictions int64   `json:"cache_evictions"`
	LatencyP50Ms   float64 `json:"latency_p50_ms"`
	LatencyP95Ms   float64 `json:"latency_p95_ms"`
	LatencyP99Ms   float64 `json:"latency_p99_ms"`
	LatencySamples int     `json:"latency_samples"`
}

func New() *Recorder {
	return &Recorder{
		latencies: make([]time.Duration, 0, 10_000),
	}
}

func (r *Recorder) ObserveRequest(d time.Duration, failed bool) {
	r.requests.Add(1)
	if failed {
		r.errors.Add(1)
	}

	r.mu.Lock()
	if len(r.latencies) >= 10_000 {
		copy(r.latencies, r.latencies[1:])
		r.latencies[len(r.latencies)-1] = d
	} else {
		r.latencies = append(r.latencies, d)
	}
	r.mu.Unlock()
}

func (r *Recorder) ObserveDB(d time.Duration) {
	r.dbQueries.Add(1)
	r.dbDurationNs.Add(d.Nanoseconds())
}

func (r *Recorder) CacheHit() {
	r.cacheHits.Add(1)
}

func (r *Recorder) CacheMiss() {
	r.cacheMisses.Add(1)
}

func (r *Recorder) CacheEviction() {
	r.evictions.Add(1)
}

func (r *Recorder) Snapshot() Snapshot {
	dbQueries := r.dbQueries.Load()
	avgDBMillis := 0.0
	if dbQueries > 0 {
		avgDBMillis = float64(r.dbDurationNs.Load()) / float64(dbQueries) / float64(time.Millisecond)
	}

	r.mu.Lock()
	latencies := append([]time.Duration(nil), r.latencies...)
	r.mu.Unlock()

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })

	return Snapshot{
		Requests:       r.requests.Load(),
		Errors:         r.errors.Load(),
		DBQueries:      dbQueries,
		AvgDBMillis:    avgDBMillis,
		CacheHits:      r.cacheHits.Load(),
		CacheMisses:    r.cacheMisses.Load(),
		CacheEvictions: r.evictions.Load(),
		LatencyP50Ms:   percentileMillis(latencies, 0.50),
		LatencyP95Ms:   percentileMillis(latencies, 0.95),
		LatencyP99Ms:   percentileMillis(latencies, 0.99),
		LatencySamples: len(latencies),
	}
}

func percentileMillis(values []time.Duration, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	if p <= 0 {
		return float64(values[0]) / float64(time.Millisecond)
	}
	if p >= 1 {
		return float64(values[len(values)-1]) / float64(time.Millisecond)
	}

	idx := int(float64(len(values)-1) * p)
	return float64(values[idx]) / float64(time.Millisecond)
}
