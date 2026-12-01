package database_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/rapide-go/rapide/database"
)

func init() {
	sql.Register("rapide_mock", &mockDriver{})
}

type mockDriver struct{}

func (d *mockDriver) Open(_ string) (driver.Conn, error) { return &mockConn{}, nil }

type mockConn struct{}

func (c *mockConn) Prepare(_ string) (driver.Stmt, error) { return nil, nil }
func (c *mockConn) Close() error                          { return nil }
func (c *mockConn) Begin() (driver.Tx, error)             { return &mockTx{}, nil }

func (c *mockConn) ExecContext(_ context.Context, _ string, _ []driver.NamedValue) (driver.Result, error) {
	return driver.RowsAffected(1), nil
}

func (c *mockConn) QueryContext(_ context.Context, query string, _ []driver.NamedValue) (driver.Rows, error) {
	if query == "EMPTY" {
		return &mockRows{cols: []string{"id", "title"}}, nil
	}
	return &mockRows{
		cols: []string{"id", "title"},
		data: [][]driver.Value{
			{int64(1), "First"},
			{int64(2), "Second"},
		},
	}, nil
}

type mockTx struct{}

func (t *mockTx) Commit() error   { return nil }
func (t *mockTx) Rollback() error { return nil }

type mockRows struct {
	cols []string
	data [][]driver.Value
	idx  int
}

func (r *mockRows) Columns() []string { return r.cols }
func (r *mockRows) Close() error      { return nil }
func (r *mockRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		return io.EOF
	}
	copy(dest, r.data[r.idx])
	r.idx++
	return nil
}

type postRow struct {
	ID    int64  `db:"id"`
	Title string `db:"title"`
}

func TestDatabaseGenericMethodsAndHook(t *testing.T) {
	t.Parallel()

	var hooked int
	db, err := database.Open(t.Context(), database.Config{
		Driver: "rapide_mock",
		DSN:    "test",
	}, database.WithQueryHook(func(_ context.Context, _ string, _ time.Duration, _ error) {
		hooked++
	}))
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}
	defer db.Close()

	// All[T]
	posts, err := db.All[postRow](t.Context(), "SELECT id, title FROM posts")
	if err != nil || len(posts) != 2 || posts[0].Title != "First" || posts[1].ID != 2 {
		t.Fatalf("unexpected All result: %+v (err=%v)", posts, err)
	}

	// One[T]
	one, err := db.One[postRow](t.Context(), "SELECT id, title FROM posts LIMIT 1")
	if err != nil || one.ID != 1 {
		t.Fatalf("unexpected One result: %+v (err=%v)", one, err)
	}

	// One[T] -> sql.ErrNoRows
	_, err = db.One[postRow](t.Context(), "EMPTY")
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}

	// Iter[T]
	var titles []string
	for p, err := range db.Iter[postRow](t.Context(), "SELECT id, title FROM posts") {
		if err != nil {
			t.Fatalf("Iter error: %v", err)
		}
		titles = append(titles, p.Title)
	}
	if len(titles) != 2 || titles[1] != "Second" {
		t.Fatalf("unexpected Iter titles: %v", titles)
	}

	// Tx
	if err := db.Tx(t.Context(), func(tx *database.Tx) error {
		_, err := tx.Exec(t.Context(), "UPDATE posts SET title = ?", "x")
		return err
	}); err != nil {
		t.Fatalf("Tx failed: %v", err)
	}

	if hooked != 5 {
		t.Fatalf("expected 5 query hook invocations, got %d", hooked)
	}
}
