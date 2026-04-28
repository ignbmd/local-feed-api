# Local Feed API Bottleneck Lab

A local Go + SQLite project for demonstrating that performance tuning usually moves the bottleneck instead of deleting it.

## Quick Start

```sh
go mod tidy
go test ./...
go run ./cmd/feedlab seed --events 100000 --users 1000 --hot-users 50
go run ./cmd/feedlab serve --variant naive
```

In another terminal:

```sh
./scripts/bench.sh
curl -s http://127.0.0.1:8080/metrics
```

Switch variants and compare:

```sh
go run ./cmd/feedlab serve --variant indexed
go run ./cmd/feedlab serve --variant cached
go run ./cmd/feedlab serve --variant sharded-cache --mutex-profile-rate 5 --block-profile-rate 1
```

## Variants

- `naive`: scans all events, filters in Go, then sorts. This intentionally creates a CPU/query-scan bottleneck.
- `indexed`: uses `WHERE user_id = ? ORDER BY created_at DESC LIMIT ?` and the SQLite feed index.
- `cached`: wraps indexed reads with one in-memory cache protected by one mutex.
- `sharded-cache`: splits the cache across shards and caps entries per shard.

See `docs/results.md` for the benchmark workflow and result table.

For the full step-by-step experiment guide, use `docs/bottleneck-proof-guide.md`.
