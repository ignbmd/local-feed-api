package feed

import (
	"context"
	"fmt"
	"hash/fnv"
	"sync"
	"time"

	"local-feed-api/internal/metrics"
	"local-feed-api/internal/store"
)

type Service interface {
	Name() string
	GetFeed(ctx context.Context, userID int64, limit int) ([]store.Event, error)
	AddEvent(ctx context.Context, userID int64, body string) (store.Event, error)
	Stats() map[string]any
}

type baseService struct {
	store   *store.Store
	metrics *metrics.Recorder
}

type NaiveService struct {
	baseService
}

type IndexedService struct {
	baseService
}

func NewNaive(s *store.Store, recorder *metrics.Recorder) *NaiveService {
	return &NaiveService{baseService{store: s, metrics: recorder}}
}

func NewIndexed(s *store.Store, recorder *metrics.Recorder) *IndexedService {
	return &IndexedService{baseService{store: s, metrics: recorder}}
}

func (s *NaiveService) Name() string {
	return "naive"
}

func (s *NaiveService) GetFeed(ctx context.Context, userID int64, limit int) ([]store.Event, error) {
	events, elapsed, err := s.store.FeedNaive(ctx, userID, limit)
	s.metrics.ObserveDB(elapsed)
	return events, err
}

func (s *NaiveService) AddEvent(ctx context.Context, userID int64, body string) (store.Event, error) {
	event, elapsed, err := s.store.InsertEvent(ctx, userID, body)
	s.metrics.ObserveDB(elapsed)
	return event, err
}

func (s *NaiveService) Stats() map[string]any {
	return map[string]any{"variant": s.Name()}
}

func (s *IndexedService) Name() string {
	return "indexed"
}

func (s *IndexedService) GetFeed(ctx context.Context, userID int64, limit int) ([]store.Event, error) {
	events, elapsed, err := s.store.FeedIndexed(ctx, userID, limit)
	s.metrics.ObserveDB(elapsed)
	return events, err
}

func (s *IndexedService) AddEvent(ctx context.Context, userID int64, body string) (store.Event, error) {
	event, elapsed, err := s.store.InsertEvent(ctx, userID, body)
	s.metrics.ObserveDB(elapsed)
	return event, err
}

func (s *IndexedService) Stats() map[string]any {
	return map[string]any{"variant": s.Name()}
}

type CachedService struct {
	baseService
	cache *singleLockCache
}

func NewCached(s *store.Store, recorder *metrics.Recorder, maxEntries int) *CachedService {
	return &CachedService{
		baseService: baseService{store: s, metrics: recorder},
		cache:       newSingleLockCache(maxEntries),
	}
}

func (s *CachedService) Name() string {
	return "cached"
}

func (s *CachedService) GetFeed(ctx context.Context, userID int64, limit int) ([]store.Event, error) {
	key := cacheKey{userID: userID, limit: limit}
	if events, ok := s.cache.get(key); ok {
		s.metrics.CacheHit()
		return cloneEvents(events), nil
	}
	s.metrics.CacheMiss()

	events, elapsed, err := s.store.FeedIndexed(ctx, userID, limit)
	s.metrics.ObserveDB(elapsed)
	if err != nil {
		return nil, err
	}
	if s.cache.set(key, events) {
		s.metrics.CacheEviction()
	}
	return cloneEvents(events), nil
}

func (s *CachedService) AddEvent(ctx context.Context, userID int64, body string) (store.Event, error) {
	event, elapsed, err := s.store.InsertEvent(ctx, userID, body)
	s.metrics.ObserveDB(elapsed)
	if err == nil {
		s.cache.invalidateUser(userID)
	}
	return event, err
}

func (s *CachedService) Stats() map[string]any {
	stats := s.cache.stats()
	stats["variant"] = s.Name()
	return stats
}

type ShardedCachedService struct {
	baseService
	cache *shardedCache
}

func NewShardedCached(s *store.Store, recorder *metrics.Recorder, shards, maxEntries int) *ShardedCachedService {
	return &ShardedCachedService{
		baseService: baseService{store: s, metrics: recorder},
		cache:       newShardedCache(shards, maxEntries),
	}
}

func (s *ShardedCachedService) Name() string {
	return "sharded-cache"
}

func (s *ShardedCachedService) GetFeed(ctx context.Context, userID int64, limit int) ([]store.Event, error) {
	key := cacheKey{userID: userID, limit: limit}
	if events, ok := s.cache.get(key); ok {
		s.metrics.CacheHit()
		return cloneEvents(events), nil
	}
	s.metrics.CacheMiss()

	events, elapsed, err := s.store.FeedIndexed(ctx, userID, limit)
	s.metrics.ObserveDB(elapsed)
	if err != nil {
		return nil, err
	}
	if s.cache.set(key, events) {
		s.metrics.CacheEviction()
	}
	return cloneEvents(events), nil
}

func (s *ShardedCachedService) AddEvent(ctx context.Context, userID int64, body string) (store.Event, error) {
	event, elapsed, err := s.store.InsertEvent(ctx, userID, body)
	s.metrics.ObserveDB(elapsed)
	if err == nil {
		s.cache.invalidateUser(userID)
	}
	return event, err
}

func (s *ShardedCachedService) Stats() map[string]any {
	stats := s.cache.stats()
	stats["variant"] = s.Name()
	return stats
}

func Build(variant string, s *store.Store, recorder *metrics.Recorder, cacheEntries, cacheShards int) (Service, error) {
	switch variant {
	case "naive":
		return NewNaive(s, recorder), nil
	case "indexed":
		return NewIndexed(s, recorder), nil
	case "cached":
		return NewCached(s, recorder, cacheEntries), nil
	case "sharded-cache":
		return NewShardedCached(s, recorder, cacheShards, cacheEntries), nil
	default:
		return nil, fmt.Errorf("unknown variant %q", variant)
	}
}

type cacheKey struct {
	userID int64
	limit  int
}

type cacheEntry struct {
	key    cacheKey
	events []store.Event
}

type singleLockCache struct {
	mu           sync.Mutex
	maxEntries   int
	items        map[cacheKey][]store.Event
	order        []cacheKey
	lockWait     time.Duration
	lockAcquires int64
}

func newSingleLockCache(maxEntries int) *singleLockCache {
	if maxEntries <= 0 {
		maxEntries = 1_000
	}
	return &singleLockCache{
		maxEntries: maxEntries,
		items:      make(map[cacheKey][]store.Event),
		order:      make([]cacheKey, 0, maxEntries),
	}
}

func (c *singleLockCache) get(key cacheKey) ([]store.Event, bool) {
	start := time.Now()
	c.mu.Lock()
	c.lockWait += time.Since(start)
	c.lockAcquires++
	defer c.mu.Unlock()

	events, ok := c.items[key]
	return events, ok
}

func (c *singleLockCache) set(key cacheKey, events []store.Event) bool {
	start := time.Now()
	c.mu.Lock()
	c.lockWait += time.Since(start)
	c.lockAcquires++
	defer c.mu.Unlock()

	evicted := false
	if _, exists := c.items[key]; !exists {
		c.order = append(c.order, key)
	}
	c.items[key] = cloneEvents(events)

	for len(c.order) > c.maxEntries {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.items, oldest)
		evicted = true
	}
	return evicted
}

func (c *singleLockCache) invalidateUser(userID int64) {
	start := time.Now()
	c.mu.Lock()
	c.lockWait += time.Since(start)
	c.lockAcquires++
	defer c.mu.Unlock()

	next := c.order[:0]
	for _, key := range c.order {
		if key.userID == userID {
			delete(c.items, key)
			continue
		}
		next = append(next, key)
	}
	c.order = next
}

func (c *singleLockCache) stats() map[string]any {
	start := time.Now()
	c.mu.Lock()
	c.lockWait += time.Since(start)
	c.lockAcquires++
	defer c.mu.Unlock()

	avgWaitMs := 0.0
	if c.lockAcquires > 0 {
		avgWaitMs = float64(c.lockWait) / float64(c.lockAcquires) / float64(time.Millisecond)
	}

	return map[string]any{
		"cache_entries":        len(c.items),
		"cache_max_entries":    c.maxEntries,
		"cache_shards":         1,
		"cache_lock_acquires":  c.lockAcquires,
		"avg_lock_wait_millis": avgWaitMs,
	}
}

type shardedCache struct {
	shards []*singleLockCache
}

func newShardedCache(shards, maxEntries int) *shardedCache {
	if shards <= 0 {
		shards = 64
	}
	if maxEntries <= 0 {
		maxEntries = 4_000
	}

	perShard := maxEntries / shards
	if perShard <= 0 {
		perShard = 1
	}

	items := make([]*singleLockCache, shards)
	for i := range items {
		items[i] = newSingleLockCache(perShard)
	}
	return &shardedCache{shards: items}
}

func (c *shardedCache) get(key cacheKey) ([]store.Event, bool) {
	return c.shard(key).get(key)
}

func (c *shardedCache) set(key cacheKey, events []store.Event) bool {
	return c.shard(key).set(key, events)
}

func (c *shardedCache) invalidateUser(userID int64) {
	for _, shard := range c.shards {
		shard.invalidateUser(userID)
	}
}

func (c *shardedCache) stats() map[string]any {
	totalEntries := 0
	totalMax := 0
	totalAcquires := int64(0)
	totalWait := time.Duration(0)
	for _, shard := range c.shards {
		shard.mu.Lock()
		totalEntries += len(shard.items)
		totalMax += shard.maxEntries
		totalAcquires += shard.lockAcquires
		totalWait += shard.lockWait
		shard.mu.Unlock()
	}

	avgWaitMs := 0.0
	if totalAcquires > 0 {
		avgWaitMs = float64(totalWait) / float64(totalAcquires) / float64(time.Millisecond)
	}

	return map[string]any{
		"cache_entries":        totalEntries,
		"cache_max_entries":    totalMax,
		"cache_shards":         len(c.shards),
		"cache_lock_acquires":  totalAcquires,
		"avg_lock_wait_millis": avgWaitMs,
	}
}

func (c *shardedCache) shard(key cacheKey) *singleLockCache {
	h := fnv.New64a()
	_, _ = h.Write([]byte(fmt.Sprintf("%d:%d", key.userID, key.limit)))
	return c.shards[int(h.Sum64()%uint64(len(c.shards)))]
}

func cloneEvents(events []store.Event) []store.Event {
	if len(events) == 0 {
		return nil
	}
	return append([]store.Event(nil), events...)
}
