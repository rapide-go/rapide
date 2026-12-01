package queue

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"fmt"
	"sync"
	"time"

	"github.com/rapide-go/rapide/database/dialect"
	"github.com/rapide-go/rapide/database/schema"
)

// StoredJob represents a row in `jobs`.
type StoredJob struct {
	ID          int64  `db:"id"`
	Queue       string `db:"queue"`
	Name        string `db:"name"`
	Payload     string `db:"payload"`
	Attempts    int    `db:"attempts"`
	MaxAttempts int    `db:"max_attempts"`
	AvailableAt int64  `db:"available_at"`
	CreatedAt   int64  `db:"created_at"`
}

// FailedJob represents a row in `failed_jobs`.
type FailedJob struct {
	ID       int64  `db:"id"`
	Queue    string `db:"queue"`
	Name     string `db:"name"`
	Payload  string `db:"payload"`
	Error    string `db:"error"`
	FailedAt int64  `db:"failed_at"`
}

// SQLStore provides a persistent SQL-backed queue with delayed jobs and `failed_jobs`.
type SQLStore struct {
	db      *sql.DB
	dialect dialect.Dialect

	mu       sync.RWMutex
	handlers map[string]func(ctx context.Context, payload []byte) error
}

// NewSQLStore ensures `jobs` and `failed_jobs` exist via database/schema and returns a SQLStore.
func NewSQLStore(db *sql.DB, d dialect.Dialect) (*SQLStore, error) {
	if d == nil {
		d = dialect.SQLite{}
	}
	sb := schema.NewBuilder(db, d)
	if err := sb.Create("jobs", func(t *schema.Table) {
		t.ID()
		t.String("queue")
		t.String("name")
		t.Text("payload")
		t.Integer("attempts").Default("0")
		t.Integer("max_attempts").Default("3")
		t.Integer("available_at")
		t.Integer("created_at")
	}); err != nil {
		return nil, err
	}
	if err := sb.Create("failed_jobs", func(t *schema.Table) {
		t.ID()
		t.String("queue")
		t.String("name")
		t.Text("payload")
		t.Text("error")
		t.Integer("failed_at")
	}); err != nil {
		return nil, err
	}
	return &SQLStore{
		db:       db,
		dialect:  d,
		handlers: make(map[string]func(ctx context.Context, payload []byte) error),
	}, nil
}

// Handle binds a typed JSON payload handler to a persistent job name (Go 1.27 generic method).
func (s *SQLStore) Handle[P any](name string, fn func(ctx context.Context, payload P) error) {
	s.mu.Lock()
	s.handlers[name] = func(ctx context.Context, raw []byte) error {
		var p P
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &p); err != nil {
				return err
			}
		}
		return fn(ctx, p)
	}
	s.mu.Unlock()
}

// RegisterHandler delegates to s.Handle.
func RegisterHandler[P any](s *SQLStore, name string, fn func(ctx context.Context, payload P) error) {
	s.Handle(name, fn)
}

// Push persists a job immediately onto queueName (default "default").
func (s *SQLStore) Push(ctx context.Context, queueName, name string, payload any, maxAttempts int) error {
	return s.PushAfter(ctx, 0, queueName, name, payload, maxAttempts)
}

// PushAfter persists a delayed job that becomes eligible after delay.
func (s *SQLStore) PushAfter(ctx context.Context, delay time.Duration, queueName, name string, payload any, maxAttempts int) error {
	if queueName == "" {
		queueName = "default"
	}
	if maxAttempts <= 0 {
		maxAttempts = 3
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	q := fmt.Sprintf(
		"INSERT INTO jobs (queue, name, payload, attempts, max_attempts, available_at, created_at) VALUES (%s, %s, %s, %s, %s, %s, %s)",
		s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3),
		s.dialect.Placeholder(4), s.dialect.Placeholder(5), s.dialect.Placeholder(6), s.dialect.Placeholder(7),
	)
	_, err = s.db.ExecContext(ctx, q, queueName, name, string(raw), 0, maxAttempts, now.Add(delay).Unix(), now.Unix())
	return err
}
