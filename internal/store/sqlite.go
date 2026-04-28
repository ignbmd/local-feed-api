package store

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Event struct {
	ID        int64  `json:"id"`
	UserID    int64  `json:"user_id"`
	CreatedAt int64  `json:"created_at"`
	Body      string `json:"body"`
}

type Store struct {
	db *sql.DB
}

type SeedOptions struct {
	Users    int
	Events   int
	HotUsers int
	Seed     int64
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	db, err := sql.Open("sqlite3", path+"?_busy_timeout=5000&_journal_mode=WAL&_synchronous=NORMAL")
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) CreateSchema(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	body TEXT NOT NULL
);`)
	return err
}

func (s *Store) EnsureIndex(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE INDEX IF NOT EXISTS idx_events_user_created_id ON events(user_id, created_at DESC, id DESC);`)
	return err
}

func (s *Store) DropIndex(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `DROP INDEX IF EXISTS idx_events_user_created;`)
	return err
}

func (s *Store) Reset(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
DROP TABLE IF EXISTS events;
CREATE TABLE events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	user_id INTEGER NOT NULL,
	created_at INTEGER NOT NULL,
	body TEXT NOT NULL
);`)
	return err
}

func (s *Store) Seed(ctx context.Context, opts SeedOptions) error {
	if opts.Users <= 0 {
		return fmt.Errorf("users must be > 0")
	}
	if opts.Events <= 0 {
		return fmt.Errorf("events must be > 0")
	}
	if opts.HotUsers <= 0 || opts.HotUsers > opts.Users {
		return fmt.Errorf("hot users must be between 1 and users")
	}
	if opts.Seed == 0 {
		opts.Seed = 42
	}

	if err := s.Reset(ctx); err != nil {
		return err
	}

	rng := rand.New(rand.NewSource(opts.Seed))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `INSERT INTO events(user_id, created_at, body) VALUES (?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli()
	for i := 0; i < opts.Events; i++ {
		userID := int64(1 + rng.Intn(opts.Users))
		if rng.Float64() < 0.70 {
			userID = int64(1 + rng.Intn(opts.HotUsers))
		}

		createdAt := base + int64(i*1000) + int64(rng.Intn(500))
		body := fmt.Sprintf("event-%08d user-%d payload-%d", i+1, userID, rng.Intn(1_000_000))
		if _, err := stmt.ExecContext(ctx, userID, createdAt, body); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (s *Store) CountEvents(ctx context.Context) (int64, error) {
	var total int64
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM events`).Scan(&total)
	return total, err
}

func (s *Store) InsertEvent(ctx context.Context, userID int64, body string) (Event, time.Duration, error) {
	body = strings.TrimSpace(body)
	if body == "" {
		return Event{}, 0, fmt.Errorf("body is required")
	}
	if userID <= 0 {
		return Event{}, 0, fmt.Errorf("user_id must be > 0")
	}

	event := Event{
		UserID:    userID,
		CreatedAt: time.Now().UTC().UnixMilli(),
		Body:      body,
	}

	start := time.Now()
	res, err := s.db.ExecContext(ctx, `INSERT INTO events(user_id, created_at, body) VALUES (?, ?, ?)`, event.UserID, event.CreatedAt, event.Body)
	elapsed := time.Since(start)
	if err != nil {
		return Event{}, elapsed, err
	}

	event.ID, err = res.LastInsertId()
	if err != nil {
		return Event{}, elapsed, err
	}

	return event, elapsed, nil
}

func (s *Store) FeedIndexed(ctx context.Context, userID int64, limit int) ([]Event, time.Duration, error) {
	start := time.Now()
	rows, err := s.db.QueryContext(ctx, `
SELECT id, user_id, created_at, body
FROM events
WHERE user_id = ?
ORDER BY created_at DESC, id DESC
LIMIT ?;`, userID, limit)
	queryTime := time.Since(start)
	if err != nil {
		return nil, queryTime, err
	}
	defer rows.Close()

	events, err := scanEvents(rows)
	return events, time.Since(start), err
}

func (s *Store) FeedNaive(ctx context.Context, userID int64, limit int) ([]Event, time.Duration, error) {
	start := time.Now()
	rows, err := s.db.QueryContext(ctx, `SELECT id, user_id, created_at, body FROM events;`)
	if err != nil {
		return nil, time.Since(start), err
	}
	defer rows.Close()

	var events []Event
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.UserID, &event.CreatedAt, &event.Body); err != nil {
			return nil, time.Since(start), err
		}
		if event.UserID == userID {
			events = append(events, event)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, time.Since(start), err
	}

	sort.Slice(events, func(i, j int) bool {
		if events[i].CreatedAt == events[j].CreatedAt {
			return events[i].ID > events[j].ID
		}
		return events[i].CreatedAt > events[j].CreatedAt
	})
	if len(events) > limit {
		events = events[:limit]
	}

	return events, time.Since(start), nil
}

func (s *Store) ExplainIndexed(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `
EXPLAIN QUERY PLAN
SELECT id, user_id, created_at, body
FROM events
WHERE user_id = 1
ORDER BY created_at DESC, id DESC
LIMIT 100;`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var plan []string
	for rows.Next() {
		var id, parent, notUsed int
		var detail string
		if err := rows.Scan(&id, &parent, &notUsed, &detail); err != nil {
			return nil, err
		}
		plan = append(plan, detail)
	}
	return plan, rows.Err()
}

func scanEvents(rows *sql.Rows) ([]Event, error) {
	var events []Event
	for rows.Next() {
		var event Event
		if err := rows.Scan(&event.ID, &event.UserID, &event.CreatedAt, &event.Body); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
