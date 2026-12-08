package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

const tsLayout = "2006-01-02 15:04:05"

func nowUTC() string {
	return time.Now().UTC().Format(tsLayout)
}

func parseTimestamp(v any) (int64, bool) {
	switch t := v.(type) {
	case nil:
		return 0, false
	case time.Time:
		if t.IsZero() {
			return 0, false
		}
		return t.UTC().Unix(), true
	case []byte:
		return parseTimestampStr(string(t))
	case string:
		return parseTimestampStr(t)
	default:
		return 0, false
	}
}

func parseTimestampStr(s string) (int64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	for _, layout := range []string{
		tsLayout,
		"2006-01-02 15:04:05.999999999",
		time.RFC3339,
		time.RFC3339Nano,
		"2006-01-02T15:04:05",
	} {
		if parsed, err := time.Parse(layout, s); err == nil {
			return parsed.UTC().Unix(), true
		}
	}
	return 0, false
}

// Migrate ensures schema_migrations and all baseline gateway tables exist and upgrades legacy columns.
func (d *DB) Migrate(ctx context.Context) error {
	if _, err := d.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			applied_at TEXT NOT NULL
		)
	`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var applied int
	if err := d.GetContext(ctx, &applied, d.Rebind("SELECT COUNT(1) FROM schema_migrations WHERE version = ?"), 1); err != nil {
		return fmt.Errorf("check migration 1: %w", err)
	}

	if d.Dialect == DialectPostgres {
		if err := d.migratePostgres(ctx); err != nil {
			return err
		}
	} else {
		if err := d.migrateSQLite(ctx); err != nil {
			return err
		}
	}

	if err := d.migrateChatTables(ctx); err != nil {
		return err
	}
	if err := d.migrateFeatureTables(ctx); err != nil {
		return err
	}

	if applied == 0 {
		if _, err := d.ExecContext(ctx,
			d.Rebind("INSERT INTO schema_migrations (version, name, applied_at) VALUES (?, ?, ?)"),
			1, "001_baseline", nowUTC(),
		); err != nil {
			return fmt.Errorf("record migration 1: %w", err)
		}
	}
	return nil
}

func (d *DB) migrateSQLite(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS sessions (
			id TEXT PRIMARY KEY,
			name TEXT,
			storage_path TEXT NOT NULL,
			phone_number TEXT,
			push_name TEXT,
			status TEXT NOT NULL DEFAULT 'disconnected',
			is_logged_in INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			last_connected_at TEXT,
			provider TEXT NOT NULL DEFAULT 'whatsapp_web',
			cloud_waba_id TEXT,
			cloud_phone_number_id TEXT,
			cloud_business_id TEXT,
			cloud_access_token TEXT,
			cloud_app_id TEXT,
			cloud_app_secret TEXT,
			cloud_webhook_verify_token TEXT,
			cloud_flow_private_key TEXT,
			cloud_flow_forward_url TEXT,
			wa_device_jid TEXT,
			wa_lid TEXT,
			engine TEXT DEFAULT 'whatsmeow',
			last_error TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS webhooks (
			id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			url TEXT NOT NULL,
			events TEXT NOT NULL DEFAULT '',
			secret TEXT,
			enabled INTEGER NOT NULL DEFAULT 1,
			disabled_at TEXT,
			disabled_reason TEXT,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_webhooks_session_id ON webhooks(session_id)`,
		`CREATE TABLE IF NOT EXISTS contacts (
			session_id TEXT NOT NULL,
			jid TEXT NOT NULL,
			phone TEXT,
			lid_jid TEXT,
			full_name TEXT,
			first_name TEXT,
			push_name TEXT,
			business_name TEXT,
			source TEXT NOT NULL DEFAULT 'unknown',
			updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			PRIMARY KEY (session_id, jid),
			FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_phone ON contacts(session_id, phone)`,
		`CREATE TABLE IF NOT EXISTS webhook_dlq (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			session_id TEXT NOT NULL,
			webhook_url TEXT NOT NULL,
			event_type TEXT NOT NULL,
			payload TEXT NOT NULL,
			last_error TEXT,
			attempts INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			last_attempt_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_webhook_dlq_session ON webhook_dlq(session_id)`,
		`CREATE TABLE IF NOT EXISTS scheduled_messages (
			id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			endpoint TEXT NOT NULL,
			body TEXT NOT NULL,
			send_at TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			error TEXT,
			message_id TEXT,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now'))
		)`,
		`CREATE INDEX IF NOT EXISTS idx_scheduled_messages_due ON scheduled_messages(status, send_at)`,
		`CREATE INDEX IF NOT EXISTS idx_scheduled_messages_session ON scheduled_messages(session_id)`,
		`CREATE TABLE IF NOT EXISTS blast_jobs (
			id TEXT PRIMARY KEY,
			session_id TEXT NOT NULL,
			endpoint TEXT NOT NULL,
			body TEXT NOT NULL,
			options TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			total INTEGER NOT NULL DEFAULT 0,
			sent_count INTEGER NOT NULL DEFAULT 0,
			failed_count INTEGER NOT NULL DEFAULT 0,
			dlq_count INTEGER NOT NULL DEFAULT 0,
			skipped_dup_count INTEGER NOT NULL DEFAULT 0,
			send_at TEXT,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			started_at TEXT,
			finished_at TEXT
		)`,
		`CREATE INDEX IF NOT EXISTS idx_blast_jobs_runnable ON blast_jobs(status, send_at)`,
		`CREATE INDEX IF NOT EXISTS idx_blast_jobs_session ON blast_jobs(session_id)`,
		`CREATE TABLE IF NOT EXISTS blast_recipients (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			job_id TEXT NOT NULL,
			session_id TEXT NOT NULL,
			recipient TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			attempts INTEGER NOT NULL DEFAULT 0,
			last_error TEXT,
			message_id TEXT,
			updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			UNIQUE (job_id, recipient)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_blast_recipients_dedup ON blast_recipients(session_id, recipient, status)`,
		`CREATE INDEX IF NOT EXISTS idx_blast_recipients_job ON blast_recipients(job_id, status)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			message_id TEXT NOT NULL,
			session_id TEXT NOT NULL,
			chat_jid TEXT NOT NULL,
			sender_jid TEXT NOT NULL,
			direction TEXT NOT NULL,
			msg_type TEXT NOT NULL,
			body TEXT,
			msg_timestamp TEXT NOT NULL,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			media_key TEXT,
			file_sha256 TEXT,
			file_enc_sha256 TEXT,
			direct_path TEXT,
			file_length INTEGER,
			media_type TEXT,
			mimetype TEXT,
			quoted_message_id TEXT,
			quoted_sender_jid TEXT,
			UNIQUE (session_id, message_id)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_session_ts ON messages(session_id, msg_timestamp)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_chat ON messages(session_id, chat_jid)`,
		`CREATE TABLE IF NOT EXISTS tokens (
			id TEXT PRIMARY KEY,
			name TEXT,
			created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%S','now')),
			expires_at TEXT,
			revoked_at TEXT
		)`,
		`CREATE TABLE IF NOT EXISTS token_sessions (
			token_id TEXT NOT NULL,
			session_id TEXT NOT NULL,
			PRIMARY KEY (token_id, session_id),
			FOREIGN KEY (token_id) REFERENCES tokens(id) ON DELETE CASCADE,
			FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
		)`,
		`CREATE INDEX IF NOT EXISTS idx_token_sessions_session ON token_sessions(session_id)`,
		`CREATE TABLE IF NOT EXISTS token_session_prefixes (
			token_id TEXT NOT NULL,
			prefix TEXT NOT NULL,
			PRIMARY KEY (token_id, prefix),
			FOREIGN KEY (token_id) REFERENCES tokens(id) ON DELETE CASCADE
		)`,
		`CREATE TABLE IF NOT EXISTS new_chats (
			session_id VARCHAR(191) NOT NULL,
			chat_jid VARCHAR(191) NOT NULL,
			created_at BIGINT NOT NULL,
			PRIMARY KEY (session_id, chat_jid)
		)`,
		`CREATE TABLE IF NOT EXISTS new_chat_limits (
			session_id VARCHAR(191) NOT NULL PRIMARY KEY,
			max_new_chats BIGINT NOT NULL,
			window_hours BIGINT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS new_chat_incidents (
			session_id VARCHAR(191) NOT NULL,
			occurred_at BIGINT NOT NULL,
			reason VARCHAR(191) NOT NULL,
			last_3h BIGINT NOT NULL,
			last_6h BIGINT NOT NULL,
			last_12h BIGINT NOT NULL,
			last_24h BIGINT NOT NULL,
			PRIMARY KEY (session_id, occurred_at)
		)`,
	}

	for _, s := range stmts {
		if _, err := d.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("sqlite baseline ddl: %w", err)
		}
	}

	if err := d.ensureSQLiteColumns(ctx, "sessions", [][2]string{
		{"provider", "TEXT NOT NULL DEFAULT 'whatsapp_web'"},
		{"cloud_waba_id", "TEXT"},
		{"cloud_phone_number_id", "TEXT"},
		{"cloud_business_id", "TEXT"},
		{"cloud_access_token", "TEXT"},
		{"cloud_app_id", "TEXT"},
		{"cloud_app_secret", "TEXT"},
		{"cloud_webhook_verify_token", "TEXT"},
		{"cloud_flow_private_key", "TEXT"},
		{"cloud_flow_forward_url", "TEXT"},
		{"wa_device_jid", "TEXT"},
		{"wa_lid", "TEXT"},
		{"engine", "TEXT DEFAULT 'whatsmeow'"},
		{"last_error", "TEXT"},
	}); err != nil {
		return err
	}

	if err := d.ensureSQLiteColumns(ctx, "webhooks", [][2]string{
		{"disabled_at", "TEXT"},
		{"disabled_reason", "TEXT"},
	}); err != nil {
		return err
	}

	if err := d.ensureSQLiteColumns(ctx, "messages", [][2]string{
		{"media_key", "TEXT"},
		{"file_sha256", "TEXT"},
		{"file_enc_sha256", "TEXT"},
		{"direct_path", "TEXT"},
		{"file_length", "INTEGER"},
		{"media_type", "TEXT"},
		{"mimetype", "TEXT"},
		{"quoted_message_id", "TEXT"},
		{"quoted_sender_jid", "TEXT"},
	}); err != nil {
		return err
	}

	if _, err := d.ExecContext(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS messages_fts USING fts5(body, session_id UNINDEXED, message_id UNINDEXED)`); err != nil {
		return fmt.Errorf("create messages_fts: %w", err)
	}
	return nil
}

func (d *DB) ensureSQLiteColumns(ctx context.Context, table string, cols [][2]string) error {
	rows, err := d.QueryxContext(ctx, fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return fmt.Errorf("table_info(%s): %w", table, err)
	}
	existing := make(map[string]bool)
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull int
		var dflt any
		var pk int
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
			existing[name] = true
		}
	}
	_ = rows.Close()

	for _, c := range cols {
		if !existing[c[0]] {
			if _, err := d.ExecContext(ctx, fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, c[0], c[1])); err != nil {
				return fmt.Errorf("alter %s add %s: %w", table, c[0], err)
			}
		}
	}
	return nil
}

func (d *DB) migratePostgres(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS sessions (
			id VARCHAR(255) PRIMARY KEY,
			name VARCHAR(255),
			storage_path TEXT NOT NULL,
			phone_number VARCHAR(50),
			push_name VARCHAR(255),
			status VARCHAR(50) NOT NULL DEFAULT 'disconnected',
			is_logged_in BOOLEAN NOT NULL DEFAULT FALSE,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			last_connected_at TIMESTAMPTZ
		)`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS provider VARCHAR(32) NOT NULL DEFAULT 'whatsapp_web'`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_waba_id VARCHAR(255)`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_phone_number_id VARCHAR(255)`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_business_id VARCHAR(255)`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_access_token TEXT`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_app_id VARCHAR(255)`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_app_secret TEXT`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_webhook_verify_token TEXT`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_flow_private_key TEXT`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS cloud_flow_forward_url TEXT`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS wa_device_jid TEXT`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS wa_lid TEXT`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS engine TEXT DEFAULT 'whatsmeow'`,
		`ALTER TABLE sessions ADD COLUMN IF NOT EXISTS last_error TEXT`,
		`CREATE TABLE IF NOT EXISTS webhooks (
			id VARCHAR(255) PRIMARY KEY,
			session_id VARCHAR(255) NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
			url TEXT NOT NULL,
			events TEXT NOT NULL DEFAULT '',
			secret VARCHAR(255),
			enabled BOOLEAN NOT NULL DEFAULT TRUE,
			disabled_at TIMESTAMPTZ,
			disabled_reason TEXT,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`ALTER TABLE webhooks ADD COLUMN IF NOT EXISTS disabled_at TIMESTAMPTZ`,
		`ALTER TABLE webhooks ADD COLUMN IF NOT EXISTS disabled_reason TEXT`,
		`CREATE INDEX IF NOT EXISTS idx_webhooks_session_id ON webhooks(session_id)`,
		`CREATE TABLE IF NOT EXISTS contacts (
			session_id VARCHAR(255) NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
			jid VARCHAR(255) NOT NULL,
			phone VARCHAR(50),
			lid_jid VARCHAR(255),
			full_name VARCHAR(255),
			first_name VARCHAR(255),
			push_name VARCHAR(255),
			business_name VARCHAR(255),
			source VARCHAR(40) NOT NULL DEFAULT 'unknown',
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			PRIMARY KEY (session_id, jid)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_contacts_phone ON contacts(session_id, phone)`,
		`CREATE TABLE IF NOT EXISTS webhook_dlq (
			id BIGSERIAL PRIMARY KEY,
			session_id VARCHAR(255) NOT NULL,
			webhook_url TEXT NOT NULL,
			event_type VARCHAR(64) NOT NULL,
			payload TEXT NOT NULL,
			last_error TEXT,
			attempts INT NOT NULL DEFAULT 0,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			last_attempt_at TIMESTAMPTZ
		)`,
		`CREATE INDEX IF NOT EXISTS idx_webhook_dlq_session ON webhook_dlq(session_id)`,
		`CREATE TABLE IF NOT EXISTS scheduled_messages (
			id VARCHAR(64) PRIMARY KEY,
			session_id VARCHAR(255) NOT NULL,
			endpoint VARCHAR(64) NOT NULL,
			body TEXT NOT NULL,
			send_at TIMESTAMPTZ NOT NULL,
			status VARCHAR(16) NOT NULL DEFAULT 'pending',
			error TEXT,
			message_id VARCHAR(255),
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)`,
		`CREATE INDEX IF NOT EXISTS idx_scheduled_messages_due ON scheduled_messages(status, send_at)`,
		`CREATE INDEX IF NOT EXISTS idx_scheduled_messages_session ON scheduled_messages(session_id)`,
		`CREATE TABLE IF NOT EXISTS blast_jobs (
			id VARCHAR(64) PRIMARY KEY,
			session_id VARCHAR(255) NOT NULL,
			endpoint VARCHAR(64) NOT NULL,
			body TEXT NOT NULL,
			options TEXT NOT NULL,
			status VARCHAR(32) NOT NULL DEFAULT 'pending',
			total BIGINT NOT NULL DEFAULT 0,
			sent_count BIGINT NOT NULL DEFAULT 0,
			failed_count BIGINT NOT NULL DEFAULT 0,
			dlq_count BIGINT NOT NULL DEFAULT 0,
			skipped_dup_count BIGINT NOT NULL DEFAULT 0,
			send_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			started_at TIMESTAMPTZ,
			finished_at TIMESTAMPTZ
		)`,
		`CREATE INDEX IF NOT EXISTS idx_blast_jobs_runnable ON blast_jobs(status, send_at)`,
		`CREATE INDEX IF NOT EXISTS idx_blast_jobs_session ON blast_jobs(session_id)`,
		`CREATE TABLE IF NOT EXISTS blast_recipients (
			id BIGSERIAL PRIMARY KEY,
			job_id VARCHAR(64) NOT NULL,
			session_id VARCHAR(255) NOT NULL,
			recipient VARCHAR(255) NOT NULL,
			status VARCHAR(16) NOT NULL DEFAULT 'pending',
			attempts BIGINT NOT NULL DEFAULT 0,
			last_error TEXT,
			message_id VARCHAR(255),
			updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			UNIQUE (job_id, recipient)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_blast_recipients_dedup ON blast_recipients(session_id, recipient, status)`,
		`CREATE INDEX IF NOT EXISTS idx_blast_recipients_job ON blast_recipients(job_id, status)`,
		`CREATE TABLE IF NOT EXISTS messages (
			id BIGSERIAL PRIMARY KEY,
			message_id VARCHAR(255) NOT NULL,
			session_id VARCHAR(255) NOT NULL,
			chat_jid VARCHAR(255) NOT NULL,
			sender_jid VARCHAR(255) NOT NULL,
			direction VARCHAR(8) NOT NULL,
			msg_type VARCHAR(32) NOT NULL,
			body TEXT,
			msg_timestamp TIMESTAMPTZ NOT NULL,
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			body_tsv TSVECTOR GENERATED ALWAYS AS (to_tsvector('simple', coalesce(body, ''))) STORED,
			UNIQUE (session_id, message_id)
		)`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS media_key TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS file_sha256 TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS file_enc_sha256 TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS direct_path TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS file_length BIGINT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS media_type TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS mimetype TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS quoted_message_id TEXT`,
		`ALTER TABLE messages ADD COLUMN IF NOT EXISTS quoted_sender_jid TEXT`,
		`CREATE INDEX IF NOT EXISTS idx_messages_session_ts ON messages(session_id, msg_timestamp)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_chat ON messages(session_id, chat_jid)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_fts ON messages USING GIN (body_tsv)`,
		`CREATE TABLE IF NOT EXISTS tokens (
			id VARCHAR(255) PRIMARY KEY,
			name VARCHAR(255),
			created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
			expires_at TIMESTAMPTZ,
			revoked_at TIMESTAMPTZ
		)`,
		`CREATE TABLE IF NOT EXISTS token_sessions (
			token_id VARCHAR(255) NOT NULL REFERENCES tokens(id) ON DELETE CASCADE,
			session_id VARCHAR(255) NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
			PRIMARY KEY (token_id, session_id)
		)`,
		`CREATE TABLE IF NOT EXISTS token_session_prefixes (
			token_id VARCHAR(255) NOT NULL REFERENCES tokens(id) ON DELETE CASCADE,
			prefix VARCHAR(255) NOT NULL,
			PRIMARY KEY (token_id, prefix)
		)`,
		`CREATE INDEX IF NOT EXISTS idx_token_sessions_session ON token_sessions(session_id)`,
		`CREATE TABLE IF NOT EXISTS new_chats (
			session_id VARCHAR(191) NOT NULL,
			chat_jid VARCHAR(191) NOT NULL,
			created_at BIGINT NOT NULL,
			PRIMARY KEY (session_id, chat_jid)
		)`,
		`CREATE TABLE IF NOT EXISTS new_chat_limits (
			session_id VARCHAR(191) NOT NULL PRIMARY KEY,
			max_new_chats BIGINT NOT NULL,
			window_hours BIGINT NOT NULL
		)`,
		`CREATE TABLE IF NOT EXISTS new_chat_incidents (
			session_id VARCHAR(191) NOT NULL,
			occurred_at BIGINT NOT NULL,
			reason VARCHAR(191) NOT NULL,
			last_3h BIGINT NOT NULL,
			last_6h BIGINT NOT NULL,
			last_12h BIGINT NOT NULL,
			last_24h BIGINT NOT NULL,
			PRIMARY KEY (session_id, occurred_at)
		)`,
	}

	for _, s := range stmts {
		if _, err := d.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("postgres baseline ddl: %w", err)
		}
	}
	return nil
}
