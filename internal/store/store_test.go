package store

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/config"
	"github.com/fiandev/wago/internal/model"
)

func openTestDB(t *testing.T) *DB {
	t.Helper()
	cfg := &config.Config{
		SQLitePath: filepath.Join(t.TempDir(), "test.db"),
	}
	db, err := Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatalf("Migrate: %v", err)
	}
	return db
}

func TestLegacySQLiteUpgradeAndIdempotency(t *testing.T) {
	cfg := &config.Config{
		SQLitePath: filepath.Join(t.TempDir(), "legacy.db"),
	}
	db, err := Open(t.Context(), cfg)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = db.Close() }()

	// Simulate an older Rust SQLite DB missing newer columns.
	if _, err := db.ExecContext(t.Context(), `
		CREATE TABLE sessions (
			id TEXT PRIMARY KEY,
			name TEXT,
			storage_path TEXT NOT NULL,
			phone_number TEXT,
			push_name TEXT,
			status TEXT NOT NULL DEFAULT 'disconnected',
			is_logged_in INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			last_connected_at TEXT
		);
		CREATE TABLE messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			message_id TEXT NOT NULL,
			session_id TEXT NOT NULL,
			chat_jid TEXT NOT NULL,
			sender_jid TEXT NOT NULL,
			direction TEXT NOT NULL,
			msg_type TEXT NOT NULL,
			body TEXT,
			msg_timestamp TEXT NOT NULL,
			created_at TEXT NOT NULL,
			UNIQUE (session_id, message_id)
		);
	`); err != nil {
		t.Fatalf("create legacy tables: %v", err)
	}

	if err := db.Migrate(t.Context()); err != nil {
		t.Fatalf("first Migrate: %v", err)
	}
	if err := db.Migrate(t.Context()); err != nil {
		t.Fatalf("second Migrate (idempotency): %v", err)
	}

	if _, err := db.CreateSession(t.Context(), "s-legacy", nil, "/tmp/s-legacy"); err != nil {
		t.Fatalf("CreateSession after legacy upgrade: %v", err)
	}
}

func TestSessionsAndTokensStore(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()

	name := "Primary"
	sess, err := db.CreateSession(ctx, "s1", &name, "/tmp/s1")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if sess.ID != "s1" || sess.Provider != model.ProviderWeb || sess.Status != model.StatusDisconnected {
		t.Fatalf("unexpected session: %+v", sess)
	}

	if err := db.UpdateSessionStatus(ctx, "s1", model.StatusLoggedIn, true); err != nil {
		t.Fatalf("UpdateSessionStatus: %v", err)
	}
	phone := "628111111111"
	push := "Alice"
	if err := db.UpdateSessionIdentity(ctx, "s1", &phone, &push, nil, nil); err != nil {
		t.Fatalf("UpdateSessionIdentity: %v", err)
	}
	got, err := db.GetSession(ctx, "s1")
	if err != nil || got == nil || !got.IsLoggedIn || *got.PhoneNumber != phone {
		t.Fatalf("GetSession = %+v, err=%v", got, err)
	}

	exp := time.Now().UTC().Add(24 * time.Hour)
	tokName := "mobile"
	if err := db.CreateToken(ctx, "tok-1", &tokName, &exp, []string{"s1"}, []string{"mkt-"}); err != nil {
		t.Fatalf("CreateToken: %v", err)
	}
	st, err := db.GetTokenStatus(ctx, "tok-1")
	if err != nil || st == nil || st.Revoked || !st.Covers("s1") || !st.Covers("mkt-99") || st.Covers("other") {
		t.Fatalf("GetTokenStatus = %+v, err=%v", st, err)
	}

	revoked, err := db.RevokeToken(ctx, "tok-1")
	if err != nil || !revoked {
		t.Fatalf("RevokeToken = %v, err=%v", revoked, err)
	}
	revokedAgain, err := db.RevokeToken(ctx, "tok-1")
	if err != nil || revokedAgain {
		t.Fatalf("second RevokeToken = %v, err=%v", revokedAgain, err)
	}
	st2, err := db.GetTokenStatus(ctx, "tok-1")
	if err != nil || st2 == nil || !st2.Revoked {
		t.Fatalf("GetTokenStatus after revoke = %+v, err=%v", st2, err)
	}

	deleted, err := db.DeleteSession(ctx, "s1")
	if err != nil || !deleted {
		t.Fatalf("DeleteSession = %v, err=%v", deleted, err)
	}
}

func TestWebhooksMessagesAndScheduledStore(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()

	if _, err := db.CreateSession(ctx, "s-msg", nil, "/tmp/s-msg"); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	wh := model.WebhookConfig{
		URL:     "https://example.com/hook",
		Events:  []model.WebhookEvent{model.EventMessage},
		Enabled: true,
	}
	if err := db.CreateWebhook(ctx, "wh-1", "s-msg", wh); err != nil {
		t.Fatalf("CreateWebhook: %v", err)
	}
	if ok, err := db.EnableWebhook(ctx, "wh-1"); err != nil || !ok {
		t.Fatalf("EnableWebhook = %v, %v", ok, err)
	}
	if err := db.RecordWebhookDLQ(ctx, "s-msg", wh.URL, "message", "{}", "HTTP 500", 3); err != nil {
		t.Fatalf("RecordWebhookDLQ: %v", err)
	}
	if ok, err := db.DeleteWebhook(ctx, "wh-1"); err != nil || !ok {
		t.Fatalf("DeleteWebhook = %v, %v", ok, err)
	}

	body := "hello world fts"
	if err := db.InsertMessage(ctx, MessageRecord{
		MessageID:    "m-1",
		SessionID:    "s-msg",
		ChatJID:      "628111@s.whatsapp.net",
		SenderJID:    "628111@s.whatsapp.net",
		Direction:    "in",
		MsgType:      "text",
		Body:         &body,
		MsgTimestamp: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("InsertMessage: %v", err)
	}
	// Duplicate insert should be ignored cleanly.
	if err := db.InsertMessage(ctx, MessageRecord{
		MessageID:    "m-1",
		SessionID:    "s-msg",
		ChatJID:      "628111@s.whatsapp.net",
		SenderJID:    "628111@s.whatsapp.net",
		Direction:    "in",
		MsgType:      "text",
		Body:         &body,
		MsgTimestamp: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("duplicate InsertMessage: %v", err)
	}

	var matched int
	if err := db.GetContext(ctx, &matched, `SELECT COUNT(1) FROM messages_fts WHERE messages_fts MATCH 'hello'`); err != nil || matched != 1 {
		t.Fatalf("FTS5 match count = %d, err=%v", matched, err)
	}

	if err := db.InsertScheduledMessage(ctx, "sched-1", "s-msg", "text", `{"to":"123","text":"hi"}`, time.Now().UTC().Add(time.Minute)); err != nil {
		t.Fatalf("InsertScheduledMessage: %v", err)
	}
}
