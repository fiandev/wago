package store

import (
	"context"
	"time"
)

// InsertScheduledMessage parks a future send request in scheduled_messages.
func (d *DB) InsertScheduledMessage(ctx context.Context, id, sessionID, endpoint, bodyJSON string, sendAt time.Time) error {
	if d.Dialect == DialectPostgres {
		_, err := d.ExecContext(ctx,
			`INSERT INTO scheduled_messages (id, session_id, endpoint, body, send_at, status) VALUES ($1, $2, $3, $4, $5, 'pending')`,
			id, sessionID, endpoint, bodyJSON, sendAt.UTC(),
		)
		return err
	}
	now := nowUTC()
	_, err := d.ExecContext(ctx,
		`INSERT INTO scheduled_messages (id, session_id, endpoint, body, send_at, status, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'pending', ?, ?)`,
		id, sessionID, endpoint, bodyJSON, sendAt.UTC().Format(tsLayout), now, now,
	)
	return err
}
