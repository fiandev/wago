package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
	_ "modernc.org/sqlite"

	"github.com/fiandev/wago/internal/config"
)

// Dialect identifies the active SQL backend.
type Dialect string

const (
	DialectSQLite   Dialect = "sqlite"
	DialectPostgres Dialect = "postgres"
)

// DB wraps the gateway sqlx.DB and its dialect.
type DB struct {
	*sqlx.DB
	Dialect Dialect
}

// Open connects to Postgres or SQLite based on cfg.DatabaseURL / cfg.SQLitePath.
func Open(ctx context.Context, cfg *config.Config) (*DB, error) {
	dbURL := strings.TrimSpace(cfg.DatabaseURL)
	if strings.HasPrefix(strings.ToLower(dbURL), "postgres://") ||
		strings.HasPrefix(strings.ToLower(dbURL), "postgresql://") {
		db, err := sqlx.ConnectContext(ctx, "pgx", dbURL)
		if err != nil {
			return nil, fmt.Errorf("connect postgres: %w", err)
		}
		return &DB{DB: db, Dialect: DialectPostgres}, nil
	}

	dsn := sqliteDSN(dbURL, cfg.SQLitePath)
	db, err := sqlx.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite: %w", err)
	}
	if _, err := db.ExecContext(ctx, `
		PRAGMA journal_mode = WAL;
		PRAGMA foreign_keys = ON;
		PRAGMA busy_timeout = 5000;
	`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}
	// SQLite allows one writer at a time; a single pooled connection avoids SQLITE_BUSY under WAL.
	db.SetMaxOpenConns(1)

	return &DB{DB: db, Dialect: DialectSQLite}, nil
}

// Ping verifies database connectivity with a trivial query.
func (d *DB) Ping(ctx context.Context) error {
	var one int
	return d.GetContext(ctx, &one, "SELECT 1")
}

func sqliteDSN(dbURL, fallbackPath string) string {
	path := fallbackPath
	if dbURL != "" {
		switch {
		case strings.HasPrefix(dbURL, "sqlite://"):
			path = strings.TrimPrefix(dbURL, "sqlite://")
		case strings.HasPrefix(dbURL, "file:"):
			return dbURL
		default:
			path = dbURL
		}
	}
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if dir := filepath.Dir(path); dir != "" && dir != "." {
			_ = os.MkdirAll(dir, 0o750)
		}
	}
	return path
}
