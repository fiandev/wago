package store

import (
	"context"
	"database/sql"
	"fmt"
)

// DeleteWebhook deletes a webhook by ID and returns whether a row was removed.
func (d *DB) DeleteWebhook(ctx context.Context, id string) (bool, error) {
	res, err := d.ExecContext(ctx, d.Rebind(`DELETE FROM webhooks WHERE id = ?`), id)
	if err != nil {
		return false, fmt.Errorf("delete webhook: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// EnableWebhook flips a webhook back to enabled=true and clears disabled_at/disabled_reason.
func (d *DB) EnableWebhook(ctx context.Context, id string) (bool, error) {
	var res sql.Result
	var err error
	if d.Dialect == DialectPostgres {
		res, err = d.ExecContext(ctx,
			`UPDATE webhooks SET enabled = true, disabled_at = NULL, disabled_reason = NULL WHERE id = $1`,
			id,
		)
	} else {
		res, err = d.ExecContext(ctx,
			`UPDATE webhooks SET enabled = 1, disabled_at = NULL, disabled_reason = NULL WHERE id = ?`,
			id,
		)
	}
	if err != nil {
		return false, fmt.Errorf("enable webhook: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// RecordWebhookDLQ persists a dead-lettered webhook delivery into webhook_dlq.
func (d *DB) RecordWebhookDLQ(ctx context.Context, sessionID, webhookURL, eventType, payload, lastError string, attempts int) error {
	if len(lastError) > 1000 {
		lastError = lastError[:1000]
	}
	now := nowUTC()
	if d.Dialect == DialectPostgres {
		_, err := d.ExecContext(ctx,
			`INSERT INTO webhook_dlq (session_id, webhook_url, event_type, payload, last_error, attempts, last_attempt_at) VALUES ($1, $2, $3, $4, $5, $6, NOW())`,
			sessionID, webhookURL, eventType, payload, lastError, attempts,
		)
		return err
	}
	_, err := d.ExecContext(ctx,
		`INSERT INTO webhook_dlq (session_id, webhook_url, event_type, payload, last_error, attempts, created_at, last_attempt_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sessionID, webhookURL, eventType, payload, lastError, attempts, now, now,
	)
	return err
}
