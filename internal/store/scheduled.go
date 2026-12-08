package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ScheduledRow is a scheduled_messages row with timestamps rendered as UTC text
// "YYYY-MM-DD HH:MM:SS" on every backend.
type ScheduledRow struct {
	ID        string
	SessionID string
	Endpoint  string
	Body      string
	SendAt    string
	Status    string
	Error     *string
	MessageID *string
	CreatedAt string
	UpdatedAt string
}

type scheduledScan struct {
	ID        string         `db:"id"`
	SessionID string         `db:"session_id"`
	Endpoint  string         `db:"endpoint"`
	Body      string         `db:"body"`
	SendAt    sql.NullString `db:"send_at"`
	Status    string         `db:"status"`
	Error     sql.NullString `db:"error"`
	MessageID sql.NullString `db:"message_id"`
	CreatedAt sql.NullString `db:"created_at"`
	UpdatedAt sql.NullString `db:"updated_at"`
}

func (s scheduledScan) row() ScheduledRow {
	return ScheduledRow{
		ID:        s.ID,
		SessionID: s.SessionID,
		Endpoint:  s.Endpoint,
		Body:      s.Body,
		SendAt:    s.SendAt.String,
		Status:    s.Status,
		Error:     nullStr(s.Error),
		MessageID: nullStr(s.MessageID),
		CreatedAt: s.CreatedAt.String,
		UpdatedAt: s.UpdatedAt.String,
	}
}

func (d *DB) scheduledCols() string {
	return strings.Join([]string{
		"id", "session_id", "endpoint", "body",
		d.tsCol("send_at"), "status", "error", "message_id",
		d.tsCol("created_at"), d.tsCol("updated_at"),
	}, ", ")
}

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

// DuePendingScheduled returns up to limit pending rows whose send_at is at or before now, oldest first.
func (d *DB) DuePendingScheduled(ctx context.Context, limit int) ([]ScheduledRow, error) {
	if limit <= 0 {
		limit = 50
	}
	q := `SELECT ` + d.scheduledCols() + ` FROM scheduled_messages WHERE status = 'pending' AND send_at <= ? ORDER BY send_at ASC LIMIT ?`
	var scans []scheduledScan
	if err := d.SelectContext(ctx, &scans, d.Rebind(q), d.tsArg(time.Now()), limit); err != nil {
		return nil, fmt.Errorf("due pending scheduled: %w", err)
	}
	out := make([]ScheduledRow, len(scans))
	for i, s := range scans {
		out[i] = s.row()
	}
	return out, nil
}

// ClaimScheduled atomically moves a row from pending to sending.
// Returns false when concurrently claimed or cancelled.
func (d *DB) ClaimScheduled(ctx context.Context, id string) (bool, error) {
	res, err := d.ExecContext(ctx,
		d.Rebind(`UPDATE scheduled_messages SET status = 'sending', updated_at = ? WHERE id = ? AND status = 'pending'`),
		d.tsArg(time.Now()), id,
	)
	if err != nil {
		return false, fmt.Errorf("claim scheduled: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// MarkScheduledSent settles a claimed row as sent with the resulting WhatsApp message ID.
func (d *DB) MarkScheduledSent(ctx context.Context, id, messageID string) error {
	_, err := d.ExecContext(ctx,
		d.Rebind(`UPDATE scheduled_messages SET status = 'sent', message_id = ?, error = NULL, updated_at = ? WHERE id = ?`),
		messageID, d.tsArg(time.Now()), id,
	)
	if err != nil {
		return fmt.Errorf("mark scheduled sent: %w", err)
	}
	return nil
}

// MarkScheduledFailed settles a claimed row as failed with the dispatch error message.
func (d *DB) MarkScheduledFailed(ctx context.Context, id, errMsg string) error {
	_, err := d.ExecContext(ctx,
		d.Rebind(`UPDATE scheduled_messages SET status = 'failed', error = ?, updated_at = ? WHERE id = ?`),
		errMsg, d.tsArg(time.Now()), id,
	)
	if err != nil {
		return fmt.Errorf("mark scheduled failed: %w", err)
	}
	return nil
}

// ResetSendingScheduled returns any stale or in-flight sending rows back to pending.
func (d *DB) ResetSendingScheduled(ctx context.Context) (int64, error) {
	res, err := d.ExecContext(ctx,
		d.Rebind(`UPDATE scheduled_messages SET status = 'pending', updated_at = ? WHERE status = 'sending'`),
		d.tsArg(time.Now()),
	)
	if err != nil {
		return 0, fmt.Errorf("reset sending scheduled: %w", err)
	}
	n, _ := res.RowsAffected()
	return n, nil
}

// GetScheduled fetches one scheduled row scoped to sessionID, or nil if not found.
func (d *DB) GetScheduled(ctx context.Context, sessionID, id string) (*ScheduledRow, error) {
	var s scheduledScan
	q := `SELECT ` + d.scheduledCols() + ` FROM scheduled_messages WHERE session_id = ? AND id = ?`
	err := d.GetContext(ctx, &s, d.Rebind(q), sessionID, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get scheduled: %w", err)
	}
	r := s.row()
	return &r, nil
}

// CancelPendingScheduled atomically cancels a pending row scoped to sessionID.
// Returns false if the row does not exist or is no longer pending.
func (d *DB) CancelPendingScheduled(ctx context.Context, sessionID, id string) (bool, error) {
	res, err := d.ExecContext(ctx,
		d.Rebind(`UPDATE scheduled_messages SET status = 'cancelled', updated_at = ? WHERE session_id = ? AND id = ? AND status = 'pending'`),
		d.tsArg(time.Now()), sessionID, id,
	)
	if err != nil {
		return false, fmt.Errorf("cancel pending scheduled: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// ListScheduled returns scheduled rows ordered by send_at ASC with optional sessionID and status filters.
func (d *DB) ListScheduled(ctx context.Context, sessionID, status string) ([]ScheduledRow, error) {
	var clauses []string
	var args []any
	if sessionID != "" {
		clauses = append(clauses, "session_id = ?")
		args = append(args, sessionID)
	}
	if status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	q := `SELECT ` + d.scheduledCols() + ` FROM scheduled_messages`
	if len(clauses) > 0 {
		q += " WHERE " + strings.Join(clauses, " AND ")
	}
	q += " ORDER BY send_at ASC"

	var scans []scheduledScan
	if err := d.SelectContext(ctx, &scans, d.Rebind(q), args...); err != nil {
		return nil, fmt.Errorf("list scheduled: %w", err)
	}
	out := make([]ScheduledRow, len(scans))
	for i, s := range scans {
		out[i] = s.row()
	}
	return out, nil
}
