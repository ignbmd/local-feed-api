package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"runtime"
	"time"

	"local-feed-api/internal/config"
	"local-feed-api/internal/feed"
	"local-feed-api/internal/httpapi"
	"local-feed-api/internal/metrics"
	"local-feed-api/internal/store"
)

func main() {
	log.SetFlags(0)

	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	ctx := context.Background()
	var err error
	switch os.Args[1] {
	case "seed":
		err = runSeed(ctx, os.Args[2:])
	case "serve":
		err = runServe(ctx, os.Args[2:])
	case "explain":
		err = runExplain(ctx, os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}

	if err != nil {
		log.Fatal(err)
	}
}

func runSeed(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	dbPath := fs.String("db", config.DefaultDBPath, "SQLite database path")
	users := fs.Int("users", config.DefaultUsers, "number of users")
	events := fs.Int("events", config.DefaultEvents, "number of events")
	hotUsers := fs.Int("hot-users", config.DefaultHotUsers, "number of users that receive 70% of events")
	seed := fs.Int64("seed", config.DefaultSeed, "deterministic random seed")
	withIndex := fs.Bool("with-index", false, "create feed index after seeding")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	start := time.Now()
	if err := st.Seed(ctx, store.SeedOptions{
		Users:    *users,
		Events:   *events,
		HotUsers: *hotUsers,
		Seed:     *seed,
	}); err != nil {
		return err
	}
	if *withIndex {
		if err := st.EnsureIndex(ctx); err != nil {
			return err
		}
	}

	total, err := st.CountEvents(ctx)
	if err != nil {
		return err
	}

	fmt.Printf("seeded db=%s events=%d users=%d hot_users=%d with_index=%t elapsed=%s\n", *dbPath, total, *users, *hotUsers, *withIndex, time.Since(start).Round(time.Millisecond))
	return nil
}

func runServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	dbPath := fs.String("db", config.DefaultDBPath, "SQLite database path")
	addr := fs.String("addr", config.DefaultAddr, "HTTP listen address")
	variant := fs.String("variant", "indexed", "feed variant: naive, indexed, cached, sharded-cache")
	cacheEntries := fs.Int("cache-entries", config.DefaultCacheEntries, "maximum cache entries")
	cacheShards := fs.Int("cache-shards", config.DefaultCacheShards, "cache shards for sharded-cache")
	mutexProfileRate := fs.Int("mutex-profile-rate", 0, "runtime.SetMutexProfileFraction value")
	blockProfileRate := fs.Int("block-profile-rate", 0, "runtime.SetBlockProfileRate value")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *mutexProfileRate > 0 {
		runtime.SetMutexProfileFraction(*mutexProfileRate)
	}
	if *blockProfileRate > 0 {
		runtime.SetBlockProfileRate(*blockProfileRate)
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.CreateSchema(ctx); err != nil {
		return err
	}
	if *variant != "naive" {
		if err := st.EnsureIndex(ctx); err != nil {
			return err
		}
	}

	recorder := metrics.New()
	service, err := feed.Build(*variant, st, recorder, *cacheEntries, *cacheShards)
	if err != nil {
		return err
	}

	api := httpapi.New(service, recorder)
	fmt.Printf("serving addr=%s db=%s variant=%s\n", *addr, *dbPath, service.Name())
	return http.ListenAndServe(*addr, api.Handler())
}

func runExplain(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("explain", flag.ExitOnError)
	dbPath := fs.String("db", config.DefaultDBPath, "SQLite database path")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return err
	}
	defer st.Close()

	if err := st.EnsureIndex(ctx); err != nil {
		return err
	}

	plan, err := st.ExplainIndexed(ctx)
	if err != nil {
		return err
	}
	for _, line := range plan {
		fmt.Println(line)
	}
	return nil
}

func usage() {
	fmt.Println(`usage:
  feedlab seed    [--db data/feed.db] [--users 10000] [--events 1000000] [--hot-users 100] [--seed 42] [--with-index]
  feedlab serve   [--db data/feed.db] [--addr :8080] [--variant naive|indexed|cached|sharded-cache]
  feedlab explain [--db data/feed.db]

example:
  go run ./cmd/feedlab seed --events 100000
  go run ./cmd/feedlab serve --variant cached
  ab -n 2000 -c 25 'http://127.0.0.1:8080/feed/42?limit=100'`)
}
