package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// NewChatIncidentRow mirrors a row in new_chat_incidents.
type NewChatIncidentRow struct {
	OccurredAt int64
	Reason     string
	Last3h     int64
	Last6h     int64
	Last12h    int64
	Last24h    int64
}

// ChatKnown reports whether sessionID has already started a chat with any of jids
// or has any stored message in either direction.
func (d *DB) ChatKnown(ctx context.Context, sessionID string, jids []string) (bool, error) {
	for _, jid := range jids {
		var dummy int64
		err := d.GetContext(ctx, &dummy,
			d.Rebind(`SELECT created_at FROM new_chats WHERE session_id = ? AND chat_jid = ? LIMIT 1`),
			sessionID, jid,
		)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("check new_chats: %w", err)
		}

		err = d.GetContext(ctx, &dummy,
			d.Rebind(`SELECT id FROM messages WHERE session_id = ? AND chat_jid = ? LIMIT 1`),
			sessionID, jid,
		)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return false, fmt.Errorf("check messages: %w", err)
		}
	}
	return false, nil
}

// RecordNewChat records the first send from sessionID to jid at nowUnix.
func (d *DB) RecordNewChat(ctx context.Context, sessionID, jid string, nowUnix int64) error {
	query := `INSERT OR IGNORE INTO new_chats (session_id, chat_jid, created_at) VALUES (?, ?, ?)`
	if d.Dialect == DialectPostgres {
		query = `INSERT INTO new_chats (session_id, chat_jid, created_at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`
	}
	_, err := d.ExecContext(ctx, query, sessionID, jid, nowUnix)
	return err
}

// ForgetNewChat removes a new_chats entry when a send failed.
func (d *DB) ForgetNewChat(ctx context.Context, sessionID, jid string) error {
	_, err := d.ExecContext(ctx,
		d.Rebind(`DELETE FROM new_chats WHERE session_id = ? AND chat_jid = ?`),
		sessionID, jid,
	)
	return err
}

// NewChatsStartedSince returns sorted unix timestamps of new chats started strictly after sinceUnix.
func (d *DB) NewChatsStartedSince(ctx context.Context, sessionID string, sinceUnix int64) ([]int64, error) {
	var out []int64
	err := d.SelectContext(ctx, &out,
		d.Rebind(`SELECT created_at FROM new_chats WHERE session_id = ? AND created_at > ? ORDER BY created_at ASC`),
		sessionID, sinceUnix,
	)
	return out, err
}

// GetNewChatLimit returns the per-session (max_new_chats, window_hours) limit if configured.
func (d *DB) GetNewChatLimit(ctx context.Context, sessionID string) (int64, int64, bool, error) {
	var row struct {
		MaxNewChats int64 `db:"max_new_chats"`
		WindowHours int64 `db:"window_hours"`
	}
	err := d.GetContext(ctx, &row,
		d.Rebind(`SELECT max_new_chats, window_hours FROM new_chat_limits WHERE session_id = ?`),
		sessionID,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	return row.MaxNewChats, row.WindowHours, true, nil
}

// SetNewChatLimit sets or removes (when limit is nil) the session's new-chat limit.
func (d *DB) SetNewChatLimit(ctx context.Context, sessionID string, limit *[2]int64) error {
	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, d.Rebind(`DELETE FROM new_chat_limits WHERE session_id = ?`), sessionID); err != nil {
		return err
	}
	if limit != nil {
		if _, err := tx.ExecContext(ctx,
			d.Rebind(`INSERT INTO new_chat_limits (session_id, max_new_chats, window_hours) VALUES (?, ?, ?)`),
			sessionID, limit[0], limit[1],
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RecordNewChatIncident stores a logout snapshot in new_chat_incidents.
func (d *DB) RecordNewChatIncident(ctx context.Context, sessionID string, inc NewChatIncidentRow) error {
	reason := inc.Reason
	if len(reason) > 180 {
		reason = reason[:180]
	}
	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx,
		d.Rebind(`DELETE FROM new_chat_incidents WHERE session_id = ? AND occurred_at = ?`),
		sessionID, inc.OccurredAt,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		d.Rebind(`INSERT INTO new_chat_incidents (session_id, occurred_at, reason, last_3h, last_6h, last_12h, last_24h) VALUES (?, ?, ?, ?, ?, ?, ?)`),
		sessionID, inc.OccurredAt, reason, inc.Last3h, inc.Last6h, inc.Last12h, inc.Last24h,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// ListNewChatIncidents returns up to 50 recent incidents for sessionID, newest first.
func (d *DB) ListNewChatIncidents(ctx context.Context, sessionID string) ([]NewChatIncidentRow, error) {
	rows, err := d.QueryContext(ctx,
		d.Rebind(`SELECT occurred_at, reason, last_3h, last_6h, last_12h, last_24h FROM new_chat_incidents WHERE session_id = ? ORDER BY occurred_at DESC LIMIT 50`),
		sessionID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []NewChatIncidentRow
	for rows.Next() {
		var r NewChatIncidentRow
		if err := rows.Scan(&r.OccurredAt, &r.Reason, &r.Last3h, &r.Last6h, &r.Last12h, &r.Last24h); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// PurgeNewChats removes all new_chats, new_chat_limits, and new_chat_incidents rows for sessionID.
func (d *DB) PurgeNewChats(ctx context.Context, sessionID string) error {
	for _, table := range []string{"new_chats", "new_chat_limits", "new_chat_incidents"} {
		if _, err := d.ExecContext(ctx, d.Rebind(fmt.Sprintf("DELETE FROM %s WHERE session_id = ?", table)), sessionID); err != nil {
			return err
		}
	}
	return nil
}
