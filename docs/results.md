# Local Feed API Bottleneck Results

This file is the run log for proving that each optimization moves the bottleneck to a new subsystem.

## Setup

```sh
go run ./cmd/feedlab seed --db data/feed.db --users 10000 --events 1000000 --hot-users 100
```

For a faster smoke run:

```sh
go run ./cmd/feedlab seed --db data/feed.db --users 1000 --events 100000 --hot-users 50
```

## Variant Runs

Start one variant:

```sh
go run ./cmd/feedlab serve --db data/feed.db --variant naive --addr :8080
```

Run the benchmark in a second terminal:

```sh
REQUESTS=2000 CONCURRENCY=25 USER_ID=42 ./scripts/bench.sh
curl -s http://127.0.0.1:8080/metrics
```

Capture a profile while the benchmark is running:

```sh
SECONDS=20 NAME=cpu-naive ./scripts/profile.sh
go tool pprof -top results/cpu-naive-*.pprof
```

Repeat for:

```sh
go run ./cmd/feedlab serve --db data/feed.db --variant indexed --addr :8080
go run ./cmd/feedlab serve --db data/feed.db --variant cached --addr :8080
go run ./cmd/feedlab serve --db data/feed.db --variant sharded-cache --addr :8080 --mutex-profile-rate 5 --block-profile-rate 1
```

## Query Plan Evidence

```sh
go run ./cmd/feedlab explain --db data/feed.db
```

Expected indexed evidence should mention `idx_events_user_created_id`.

## Result Table

Fill this after local runs.

| Variant | Requests/s | p95 latency | p99 latency | DB queries | Cache hit rate | Observed bottleneck |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| `naive` |  |  |  |  |  | Full table scan + Go filtering/sorting |
| `indexed` |  |  |  |  |  | SQLite page reads or JSON encoding |
| `cached` |  |  |  |  |  | Single cache mutex or memory growth |
| `sharded-cache` |  |  |  |  |  | Response size, loopback, writes, or remaining DB misses |

## Interpretation Template

- After `naive` -> `indexed`, the dominant cost should move away from scanning/filtering every row.
- After `indexed` -> `cached`, repeated reads should stop hitting SQLite and expose cache behavior plus JSON response cost.
- After `cached` -> `sharded-cache`, lock wait should fall and the remaining bottleneck should become easier to reason about or buy down.

The goal is not to make the system bottleneck-free. The goal is to show where the limit moved and whether that new limit is cheaper to manage.
