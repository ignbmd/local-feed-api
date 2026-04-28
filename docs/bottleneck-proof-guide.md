# Bottleneck Proof Guide

Panduan ini menjalankan eksperimen end-to-end untuk membuktikan poin utama:

> Saat satu bottleneck dioptimalkan, bottleneck tidak hilang. Batas sistem berpindah ke tempat lain.

Eksperimen memakai empat variant:

1. `naive`: sengaja lambat karena scan semua row, filter di Go, lalu sort.
2. `indexed`: memakai index SQLite untuk memindahkan bottleneck dari scan/sort ke read/JSON.
3. `cached`: memakai in-memory cache untuk memindahkan bottleneck dari SQLite read ke cache/memory/encoding.
4. `sharded-cache`: memecah cache lock untuk memindahkan bottleneck dari single mutex ke limit lain yang lebih mudah diamati.

## 1. Persiapan

Masuk ke project:

```sh
cd /Users/devbox/Developer/local-feed-api
```

Pastikan project sehat:

```sh
go test ./...
```

Buat dataset lokal. Untuk eksperimen penuh:

```sh
go run ./cmd/feedlab seed --db data/feed.db --users 10000 --events 1000000 --hot-users 100
```

Jika ingin run lebih cepat:

```sh
go run ./cmd/feedlab seed --db data/feed.db --users 1000 --events 100000 --hot-users 50
```

Catatan:

- Pakai `data/feed.db` yang sama untuk semua variant.
- Jangan re-seed di tengah eksperimen kecuali mengulang seluruh benchmark.
- Gunakan `USER_ID=42` untuk request yang sama di semua variant.

## 2. Format Pencatatan

Catat hasil di `docs/results.md`.

Untuk setiap variant, ambil:

- `Requests per second` dari output `ab`.
- p95/p99 dari bagian `Percentage of the requests served within a certain time`.
- `db_queries`, `avg_db_millis`, `cache_hits`, `cache_misses`, dan `avg_lock_wait_millis` dari `/metrics`.
- Top functions dari `go tool pprof -top` jika ingin bukti CPU.

Rumus cache hit rate:

```text
cache_hits / (cache_hits + cache_misses) * 100
```

## 3. Variant 1: Naive

Terminal A:

```sh
go run ./cmd/feedlab serve --db data/feed.db --variant naive --addr :8080
```

Terminal B:

```sh
REQUESTS=2000 CONCURRENCY=25 USER_ID=42 ./scripts/bench.sh
curl -s http://127.0.0.1:8080/metrics
```

Ambil CPU profile saat benchmark berjalan:

Terminal B:

```sh
SECONDS=20 NAME=cpu-naive ./scripts/profile.sh
go tool pprof -top results/cpu-naive-*.pprof
```

Yang ingin dibuktikan:

- `naive` melakukan banyak DB work karena membaca semua event.
- CPU/profile harus menunjukkan waktu signifikan di path SQLite scan, row scan, filtering, atau sorting.
- Latency dan throughput menjadi baseline terburuk.

Kesimpulan tahap ini:

```text
Bottleneck awal: full table scan + filter/sort di aplikasi.
```

Stop server dengan `Ctrl-C`.

## 4. Variant 2: Indexed

Cek bukti index:

```sh
go run ./cmd/feedlab explain --db data/feed.db
```

Output harus menyebut:

```text
SEARCH events USING INDEX idx_events_user_created_id (user_id=?)
```

Terminal A:

```sh
go run ./cmd/feedlab serve --db data/feed.db --variant indexed --addr :8080
```

Terminal B:

```sh
REQUESTS=2000 CONCURRENCY=25 USER_ID=42 ./scripts/bench.sh
curl -s http://127.0.0.1:8080/metrics
SECONDS=20 NAME=cpu-indexed ./scripts/profile.sh
go tool pprof -top results/cpu-indexed-*.pprof
```

Yang ingin dibandingkan dengan `naive`:

- Throughput naik atau latency turun.
- `avg_db_millis` turun.
- Profile tidak lagi didominasi full scan/filter/sort.
- Limit berikutnya biasanya JSON encoding, SQLite page read yang lebih kecil, atau HTTP response path.

Kesimpulan tahap ini:

```text
Optimasi index memindahkan bottleneck dari scan/sort besar ke read kecil + JSON/HTTP response.
```

Stop server dengan `Ctrl-C`.

## 5. Variant 3: Cached

Terminal A:

```sh
go run ./cmd/feedlab serve --db data/feed.db --variant cached --addr :8080
```

Warmup cache dulu:

```sh
REQUESTS=200 CONCURRENCY=10 USER_ID=42 ./scripts/bench.sh
curl -s http://127.0.0.1:8080/metrics
```

Run benchmark utama:

```sh
REQUESTS=2000 CONCURRENCY=25 USER_ID=42 ./scripts/bench.sh
curl -s http://127.0.0.1:8080/metrics
SECONDS=20 NAME=cpu-cached ./scripts/profile.sh
go tool pprof -top results/cpu-cached-*.pprof
```

Yang ingin dibandingkan dengan `indexed`:

- `cache_hits` naik setelah warmup.
- `db_queries` bertambah jauh lebih lambat daripada request count.
- `avg_db_millis` tidak lagi menjadi cerita utama.
- Limit berikutnya bisa muncul sebagai single cache lock, memory/cache growth, JSON encoding, atau HTTP overhead.

Kesimpulan tahap ini:

```text
Cache memindahkan bottleneck dari SQLite read ke cache/memory/response encoding.
```

Stop server dengan `Ctrl-C`.

## 6. Variant 4: Sharded Cache

Terminal A:

```sh
go run ./cmd/feedlab serve --db data/feed.db --variant sharded-cache --addr :8080 --mutex-profile-rate 5 --block-profile-rate 1
```

Warmup:

```sh
REQUESTS=200 CONCURRENCY=10 USER_ID=42 ./scripts/bench.sh
curl -s http://127.0.0.1:8080/metrics
```

Run benchmark utama:

```sh
REQUESTS=2000 CONCURRENCY=25 USER_ID=42 ./scripts/bench.sh
curl -s http://127.0.0.1:8080/metrics
SECONDS=20 NAME=cpu-sharded-cache ./scripts/profile.sh
go tool pprof -top results/cpu-sharded-cache-*.pprof
```

Yang ingin dibandingkan dengan `cached`:

- `cache_shards` harus lebih dari 1.
- `avg_lock_wait_millis` harus turun atau tetap kecil.
- Jika lock bukan lagi limit utama, limit berikutnya kemungkinan response size, JSON encoding, loopback network, atau write invalidation.

Kesimpulan tahap ini:

```text
Sharding cache lock memindahkan bottleneck dari single lock ke limit lain yang lebih murah untuk dikelola.
```

Stop server dengan `Ctrl-C`.

## 7. Tabel Pembuktian

Isi tabel ini di `docs/results.md`:

| Variant | Requests/s | p95 latency | p99 latency | DB queries | Cache hit rate | Observed bottleneck |
| --- | ---: | ---: | ---: | ---: | ---: | --- |
| `naive` | dari `ab` | dari `ab` | dari `ab` | dari `/metrics` | 0% | Full table scan + Go filtering/sorting |
| `indexed` | dari `ab` | dari `ab` | dari `ab` | dari `/metrics` | 0% | Indexed read + JSON/HTTP response |
| `cached` | dari `ab` | dari `ab` | dari `ab` | dari `/metrics` | hit rate setelah warmup | Cache lock/memory/encoding |
| `sharded-cache` | dari `ab` | dari `ab` | dari `ab` | dari `/metrics` | hit rate setelah warmup | Response/encoding/writes/remaining misses |

## 8. Cara Menarik Kesimpulan

Jangan simpulkan "variant terakhir tidak punya bottleneck". Itu salah.

Kesimpulan yang benar berbentuk seperti ini:

```text
Pada variant naive, bottleneck berada di scan/filter/sort.
Setelah index ditambahkan, bottleneck itu turun dan batas sistem berpindah ke read kecil + JSON/HTTP response.
Setelah cache ditambahkan, SQLite bukan lagi limit utama untuk repeated reads; batas pindah ke cache, memory, lock, dan response encoding.
Setelah cache di-shard, single lock menjadi lebih kecil pengaruhnya; limit tersisa pindah ke response path, write invalidation, atau cache misses.

Jadi optimisasi tidak menghapus bottleneck. Optimisasi memindahkan bottleneck ke tempat yang lebih murah dan lebih mudah dikendalikan.
```

## 9. Checklist Validasi

- [ ] Semua variant memakai database yang sama.
- [ ] `naive`, `indexed`, `cached`, dan `sharded-cache` dites dengan request count/concurrency yang sama.
- [ ] Cached variants di-warmup sebelum benchmark utama.
- [ ] Query plan indexed menyebut `idx_events_user_created_id`.
- [ ] `/metrics` dicatat setelah benchmark.
- [ ] `docs/results.md` diisi dengan angka aktual.
- [ ] Kesimpulan menyebut perpindahan bottleneck, bukan klaim bottleneck hilang.
