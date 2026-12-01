package session

import (
	"context"
	"database/sql"
	"encoding/json/v2"
	"errors"
	"fmt"
	"time"

	"github.com/rapide-go/rapide/database/dialect"
	"github.com/rapide-go/rapide/database/schema"
)

// SQLStore persists sessions in any SQL database.
type SQLStore struct {
	db      *sql.DB
	dialect dialect.Dialect
	table   string
}

// NewSQLStore ensures the sessions table exists via database/schema and returns a Store.
func NewSQLStore(db *sql.DB, d dialect.Dialect, table ...string) (*SQLStore, error) {
	if d == nil {
		d = dialect.SQLite{}
	}
	tbl := "sessions"
	if len(table) > 0 && table[0] != "" {
		tbl = table[0]
	}
	if err := dialect.ValidateIdentifier(tbl); err != nil {
		return nil, err
	}
	err := schema.NewBuilder(db, d).Create(tbl, func(t *schema.Table) {
		t.String("id").Unique()
		t.Text("payload")
		t.Integer("expires_at")
	})
	if err != nil {
		return nil, err
	}
	return &SQLStore{db: db, dialect: d, table: tbl}, nil
}

func (s *SQLStore) Load(ctx context.Context, id string) (map[string]any, time.Time, bool, error) {
	q := fmt.Sprintf("SELECT payload, expires_at FROM %s WHERE id = %s",
		s.dialect.Quote(s.table), s.dialect.Placeholder(1))
	var (
		payload string
		expUnix int64
	)
	err := s.db.QueryRowContext(ctx, q, id).Scan(&payload, &expUnix)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, time.Time{}, false, nil
	}
	if err != nil {
		return nil, time.Time{}, false, err
	}
	exp := time.Unix(expUnix, 0)
	if time.Now().After(exp) {
		_ = s.Delete(ctx, id)
		return nil, time.Time{}, false, nil
	}
	data := make(map[string]any)
	if payload != "" {
		if err := json.Unmarshal([]byte(payload), &data); err != nil {
			return nil, time.Time{}, false, err
		}
	}
	return data, exp, true, nil
}

func (s *SQLStore) Save(ctx context.Context, id string, data map[string]any, expiresAt time.Time) error {
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if err := s.Delete(ctx, id); err != nil {
		return err
	}
	q := fmt.Sprintf("INSERT INTO %s (id, payload, expires_at) VALUES (%s, %s, %s)",
		s.dialect.Quote(s.table), s.dialect.Placeholder(1), s.dialect.Placeholder(2), s.dialect.Placeholder(3))
	_, err = s.db.ExecContext(ctx, q, id, string(raw), expiresAt.Unix())
	return err
}

func (s *SQLStore) Delete(ctx context.Context, id string) error {
	q := fmt.Sprintf("DELETE FROM %s WHERE id = %s",
		s.dialect.Quote(s.table), s.dialect.Placeholder(1))
	_, err := s.db.ExecContext(ctx, q, id)
	return err
}

func (s *SQLStore) Sweep(ctx context.Context, now time.Time) error {
	q := fmt.Sprintf("DELETE FROM %s WHERE expires_at < %s",
		s.dialect.Quote(s.table), s.dialect.Placeholder(1))
	_, err := s.db.ExecContext(ctx, q, now.Unix())
	return err
}
