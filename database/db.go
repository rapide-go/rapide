package database

import (
	"context"
	"database/sql"
	"fmt"
	"iter"
	"strings"
	"time"
)

// Config holds SQL database connection and pool settings.
type Config struct {
	Driver          string        `env:"DB_DRIVER" default:"sqlite"`
	DSN             string        `env:"DB_DSN" default:"storage/database.sqlite"`
	MaxOpenConns    int           `env:"DB_MAX_OPEN_CONNS" default:"25"`
	MaxIdleConns    int           `env:"DB_MAX_IDLE_CONNS" default:"5"`
	ConnMaxLifetime time.Duration `env:"DB_CONN_MAX_LIFETIME" default:"30m"`
}

// QueryHook is invoked after every query or exec executed through DB or Tx.
type QueryHook func(ctx context.Context, query string, duration time.Duration, err error)

// Option configures a DB instance.
type Option func(*DB)

// WithQueryHook attaches an observability hook (e.g. Watch or OpenTelemetry) to all DB/Tx operations.
func WithQueryHook(fn QueryHook) Option {
	return func(db *DB) {
		if fn != nil {
			db.hooks = append(db.hooks, fn)
		}
	}
}

// executor is satisfied by *sql.DB and *sql.Tx.
type executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// DB is a context-first, zero-global wrapper around *sql.DB with Go 1.27 generic query methods.
type DB struct {
	sqlDB  *sql.DB
	driver string
	hooks  []QueryHook
}

// Open opens a *sql.DB using cfg, configures connection pooling, applies SQLite pragmas when appropriate,
// and verifies connectivity with ctx.
func Open(ctx context.Context, cfg Config, opts ...Option) (*DB, error) {
	driver := strings.ToLower(strings.TrimSpace(cfg.Driver))
	if driver == "" {
		driver = "sqlite"
	}
	sqlDB, err := sql.Open(driver, cfg.DSN)
	if err != nil {
		return nil, fmt.Errorf("database: open %s: %w", driver, err)
	}

	if cfg.MaxOpenConns > 0 {
		sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	}
	if cfg.MaxIdleConns > 0 {
		sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	}
	if cfg.ConnMaxLifetime > 0 {
		sqlDB.SetConnMaxLifetime(cfg.ConnMaxLifetime)
	}

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("database: ping %s: %w", driver, err)
	}

	if driver == "sqlite" || driver == "sqlite3" {
		_, _ = sqlDB.ExecContext(ctx, "PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000;")
	}

	db := Wrap(sqlDB, driver, opts...)
	return db, nil
}

// Wrap wraps an existing *sql.DB into a *database.DB.
func Wrap(sqlDB *sql.DB, driver string, opts ...Option) *DB {
	db := &DB{
		sqlDB:  sqlDB,
		driver: driver,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(db)
		}
	}
	return db
}

// SQL returns the underlying *sql.DB (e.g. for sqlc or schema.NewMigrator).
func (db *DB) SQL() *sql.DB { return db.sqlDB }

// Close closes the underlying *sql.DB.
func (db *DB) Close() error { return db.sqlDB.Close() }

func (db *DB) record(ctx context.Context, query string, start time.Time, err error) {
	if len(db.hooks) == 0 {
		return
	}
	dur := time.Since(start)
	for _, h := range db.hooks {
		h(ctx, query, dur, err)
	}
}

// Exec executes a SQL statement that does not return rows.
func (db *DB) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return execQuery(ctx, db.sqlDB, db.record, query, args...)
}

// ExecContext implements sqlc's DBTX interface and triggers registered QueryHooks.
func (db *DB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return execQuery(ctx, db.sqlDB, db.record, query, args...)
}

// PrepareContext implements sqlc's DBTX interface.
func (db *DB) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return db.sqlDB.PrepareContext(ctx, query)
}

// QueryContext implements sqlc's DBTX interface and triggers registered QueryHooks.
func (db *DB) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := db.sqlDB.QueryContext(ctx, query, args...)
	db.record(ctx, query, start, err)
	return rows, err
}

// QueryRowContext implements sqlc's DBTX interface and triggers registered QueryHooks.
func (db *DB) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	start := time.Now()
	row := db.sqlDB.QueryRowContext(ctx, query, args...)
	db.record(ctx, query, start, row.Err())
	return row
}

// All queries and scans all matching rows into []T.
func (db *DB) All[T any](ctx context.Context, query string, args ...any) ([]T, error) {
	return queryAll[T](ctx, db.sqlDB, db.record, query, args...)
}

// One queries and scans a single row into T, returning sql.ErrNoRows if no row matches.
func (db *DB) One[T any](ctx context.Context, query string, args ...any) (T, error) {
	return queryOne[T](ctx, db.sqlDB, db.record, query, args...)
}

// Iter streams rows lazily as a Go 1.23+ iter.Seq2[T, error].
func (db *DB) Iter[T any](ctx context.Context, query string, args ...any) iter.Seq2[T, error] {
	return queryIter[T](ctx, db.sqlDB, db.record, query, args...)
}

// Tx executes fn inside a database transaction, rolling back automatically on error or panic.
func (db *DB) Tx(ctx context.Context, fn func(*Tx) error) (err error) {
	sqlTx, err := db.sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if r := recover(); r != nil {
			_ = sqlTx.Rollback()
			panic(r)
		}
		if err != nil {
			_ = sqlTx.Rollback()
		}
	}()

	tx := &Tx{sqlTx: sqlTx, record: db.record}
	if err = fn(tx); err != nil {
		return err
	}
	return sqlTx.Commit()
}

// Tx represents an active database transaction with the same generic query methods as DB.
type Tx struct {
	sqlTx  *sql.Tx
	record func(context.Context, string, time.Time, error)
}

// SQL returns the underlying *sql.Tx.
func (tx *Tx) SQL() *sql.Tx { return tx.sqlTx }

func (tx *Tx) Exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return execQuery(ctx, tx.sqlTx, tx.record, query, args...)
}

// ExecContext implements sqlc's DBTX interface inside a transaction.
func (tx *Tx) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return execQuery(ctx, tx.sqlTx, tx.record, query, args...)
}

// PrepareContext implements sqlc's DBTX interface inside a transaction.
func (tx *Tx) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return tx.sqlTx.PrepareContext(ctx, query)
}

// QueryContext implements sqlc's DBTX interface inside a transaction.
func (tx *Tx) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	start := time.Now()
	rows, err := tx.sqlTx.QueryContext(ctx, query, args...)
	tx.record(ctx, query, start, err)
	return rows, err
}

// QueryRowContext implements sqlc's DBTX interface inside a transaction.
func (tx *Tx) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	start := time.Now()
	row := tx.sqlTx.QueryRowContext(ctx, query, args...)
	tx.record(ctx, query, start, row.Err())
	return row
}

func (tx *Tx) All[T any](ctx context.Context, query string, args ...any) ([]T, error) {
	return queryAll[T](ctx, tx.sqlTx, tx.record, query, args...)
}

func (tx *Tx) One[T any](ctx context.Context, query string, args ...any) (T, error) {
	return queryOne[T](ctx, tx.sqlTx, tx.record, query, args...)
}

func (tx *Tx) Iter[T any](ctx context.Context, query string, args ...any) iter.Seq2[T, error] {
	return queryIter[T](ctx, tx.sqlTx, tx.record, query, args...)
}

func execQuery(
	ctx context.Context,
	ex executor,
	record func(context.Context, string, time.Time, error),
	query string,
	args ...any,
) (sql.Result, error) {
	start := time.Now()
	res, err := ex.ExecContext(ctx, query, args...)
	record(ctx, query, start, err)
	return res, err
}

func queryAll[T any](
	ctx context.Context,
	ex executor,
	record func(context.Context, string, time.Time, error),
	query string,
	args ...any,
) ([]T, error) {
	start := time.Now()
	rows, err := ex.QueryContext(ctx, query, args...)
	if err != nil {
		record(ctx, query, start, err)
		return nil, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		record(ctx, query, start, err)
		return nil, err
	}

	var out []T
	for rows.Next() {
		item, err := scanRow[T](rows, cols)
		if err != nil {
			record(ctx, query, start, err)
			return nil, err
		}
		out = append(out, item)
	}
	err = rows.Err()
	record(ctx, query, start, err)
	if err != nil {
		return nil, err
	}
	return out, nil
}

func queryOne[T any](
	ctx context.Context,
	ex executor,
	record func(context.Context, string, time.Time, error),
	query string,
	args ...any,
) (T, error) {
	var zero T
	start := time.Now()
	rows, err := ex.QueryContext(ctx, query, args...)
	if err != nil {
		record(ctx, query, start, err)
		return zero, err
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		record(ctx, query, start, err)
		return zero, err
	}
	if !rows.Next() {
		err := rows.Err()
		if err == nil {
			err = sql.ErrNoRows
		}
		record(ctx, query, start, err)
		return zero, err
	}
	item, err := scanRow[T](rows, cols)
	record(ctx, query, start, err)
	return item, err
}

func queryIter[T any](
	ctx context.Context,
	ex executor,
	record func(context.Context, string, time.Time, error),
	query string,
	args ...any,
) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		start := time.Now()
		rows, err := ex.QueryContext(ctx, query, args...)
		if err != nil {
			record(ctx, query, start, err)
			yield(zero, err)
			return
		}
		defer rows.Close()

		cols, err := rows.Columns()
		if err != nil {
			record(ctx, query, start, err)
			yield(zero, err)
			return
		}

		for rows.Next() {
			item, err := scanRow[T](rows, cols)
			if err != nil {
				record(ctx, query, start, err)
				yield(zero, err)
				return
			}
			if !yield(item, nil) {
				record(ctx, query, start, nil)
				return
			}
		}
		err = rows.Err()
		record(ctx, query, start, err)
		if err != nil {
			yield(zero, err)
		}
	}
}
