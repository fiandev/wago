package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/fiandev/wago/internal/config"
)

func TestSQLiteOpenAndFTS5Spike(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "spike.db")

	db, err := Open(ctx, &config.Config{SQLitePath: dbPath})
	if err != nil {
		t.Fatalf("Open() error: %v", err)
	}
	defer db.Close()

	if err := db.Ping(ctx); err != nil {
		t.Fatalf("Ping() error: %v", err)
	}

	_, err = db.ExecContext(ctx, `
		CREATE VIRTUAL TABLE messages_fts USING fts5(
			message_id UNINDEXED,
			body,
			tokenize = 'unicode61'
		);
	`)
	if err != nil {
		t.Fatalf("create fts5 virtual table failed: %v", err)
	}

	_, err = db.ExecContext(ctx,
		`INSERT INTO messages_fts (message_id, body) VALUES (?, ?)`,
		"msg-1", "hello waxum gateway from go",
	)
	if err != nil {
		t.Fatalf("insert into fts5 failed: %v", err)
	}

	var id, snip string
	err = db.QueryRowContext(ctx, `
		SELECT message_id, snippet(messages_fts, 1, '[', ']', '...', 8)
		FROM messages_fts
		WHERE messages_fts MATCH ?
	`, "waxum").Scan(&id, &snip)
	if err != nil {
		t.Fatalf("fts5 MATCH + snippet() failed: %v", err)
	}
	if id != "msg-1" {
		t.Errorf("got id %q, want msg-1", id)
	}
	if snip != "hello [waxum] gateway from go" {
		t.Errorf("got snippet %q, want %q", snip, "hello [waxum] gateway from go")
	}
}
