package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// BlastJobRow is a blast_jobs row with timestamps rendered as UTC text
// "YYYY-MM-DD HH:MM:SS" on every backend.
type BlastJobRow struct {
	ID              string
	SessionID       string
	Endpoint        string
	Body            string
	Options         string
	Status          string
	Total           int64
	SentCount       int64
	FailedCount     int64
	DLQCount        int64
	SkippedDupCount int64
	SendAt          *string
	CreatedAt       string
	StartedAt       *string
	FinishedAt      *string
}

// BlastRecipientRow is a blast_recipients row.
type BlastRecipientRow struct {
	ID        int64
	JobID     string
	SessionID string
	Recipient string
	Status    string
	Attempts  int64
	LastError *string
	MessageID *string
	UpdatedAt string
}

// BlastRecipientInsert is one recipient row to create with a job.
type BlastRecipientInsert struct {
	Recipient string
	Status    string
}

// tsArg converts a time into the bind value expected by the active backend.
func (d *DB) tsArg(t time.Time) any {
	if d.Dialect == DialectPostgres {
		return t.UTC()
	}
	return t.UTC().Format(tsLayout)
}

// tsCol selects a timestamp column as UTC text under its own name.
func (d *DB) tsCol(col string) string {
	if d.Dialect == DialectPostgres {
		return fmt.Sprintf(`to_char(%s AT TIME ZONE 'UTC','YYYY-MM-DD HH24:MI:SS') AS %s`, col, col)
	}
	return col
}

func (d *DB) blastJobCols() string {
	return strings.Join([]string{
		"id", "session_id", "endpoint", "body", "options", "status", "total",
		"sent_count", "failed_count", "dlq_count", "skipped_dup_count",
		d.tsCol("send_at"), d.tsCol("created_at"), d.tsCol("started_at"), d.tsCol("finished_at"),
	}, ", ")
}

func (d *DB) blastRecipientCols() string {
	return strings.Join([]string{
		"id", "job_id", "session_id", "recipient", "status", "attempts",
		"last_error", "message_id", d.tsCol("updated_at"),
	}, ", ")
}

type blastJobScan struct {
	ID              string         `db:"id"`
	SessionID       string         `db:"session_id"`
	Endpoint        string         `db:"endpoint"`
	Body            string         `db:"body"`
	Options         string         `db:"options"`
	Status          string         `db:"status"`
	Total           int64          `db:"total"`
	SentCount       int64          `db:"sent_count"`
	FailedCount     int64          `db:"failed_count"`
	DLQCount        int64          `db:"dlq_count"`
	SkippedDupCount int64          `db:"skipped_dup_count"`
	SendAt          sql.NullString `db:"send_at"`
	CreatedAt       sql.NullString `db:"created_at"`
	StartedAt       sql.NullString `db:"started_at"`
	FinishedAt      sql.NullString `db:"finished_at"`
}

func nullStr(n sql.NullString) *string {
	if !n.Valid {
		return nil
	}
	s := n.String
	return &s
}

func (s blastJobScan) row() BlastJobRow {
	return BlastJobRow{
		ID: s.ID, SessionID: s.SessionID, Endpoint: s.Endpoint, Body: s.Body,
		Options: s.Options, Status: s.Status, Total: s.Total, SentCount: s.SentCount,
		FailedCount: s.FailedCount, DLQCount: s.DLQCount, SkippedDupCount: s.SkippedDupCount,
		SendAt: nullStr(s.SendAt), CreatedAt: s.CreatedAt.String,
		StartedAt: nullStr(s.StartedAt), FinishedAt: nullStr(s.FinishedAt),
	}
}

type blastRecipientScan struct {
	ID        int64          `db:"id"`
	JobID     string         `db:"job_id"`
	SessionID string         `db:"session_id"`
	Recipient string         `db:"recipient"`
	Status    string         `db:"status"`
	Attempts  int64          `db:"attempts"`
	LastError sql.NullString `db:"last_error"`
	MessageID sql.NullString `db:"message_id"`
	UpdatedAt sql.NullString `db:"updated_at"`
}

func (s blastRecipientScan) row() BlastRecipientRow {
	return BlastRecipientRow{
		ID: s.ID, JobID: s.JobID, SessionID: s.SessionID, Recipient: s.Recipient,
		Status: s.Status, Attempts: s.Attempts, LastError: nullStr(s.LastError),
		MessageID: nullStr(s.MessageID), UpdatedAt: s.UpdatedAt.String,
	}
}

// InsertBlastJob persists a new pending job.
func (d *DB) InsertBlastJob(ctx context.Context, id, sessionID, endpoint, body, options string, total, skippedDup int64, sendAt *time.Time) error {
	var sendAtArg any
	if sendAt != nil {
		sendAtArg = d.tsArg(*sendAt)
	}
	_, err := d.ExecContext(ctx, d.Rebind(
		`INSERT INTO blast_jobs (id, session_id, endpoint, body, options, status, total, skipped_dup_count, send_at, created_at)
		 VALUES (?, ?, ?, ?, ?, 'pending', ?, ?, ?, ?)`),
		id, sessionID, endpoint, body, options, total, skippedDup, sendAtArg, d.tsArg(time.Now()))
	if err != nil {
		return fmt.Errorf("insert blast job: %w", err)
	}
	return nil
}

// InsertBlastRecipients inserts recipient rows in one transaction, ignoring (job, recipient) conflicts.
func (d *DB) InsertBlastRecipients(ctx context.Context, jobID, sessionID string, rows []BlastRecipientInsert) error {
	if len(rows) == 0 {
		return nil
	}
	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	q := d.Rebind(`INSERT INTO blast_recipients (job_id, session_id, recipient, status, updated_at) VALUES (?, ?, ?, ?, ?) ON CONFLICT (job_id, recipient) DO NOTHING`)
	now := d.tsArg(time.Now())
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, q, jobID, sessionID, r.Recipient, r.Status, now); err != nil {
			return fmt.Errorf("insert blast recipient: %w", err)
		}
	}
	return tx.Commit()
}

// BlastAlreadySent returns the subset of recipients that this session has already received a sent blast message for.
func (d *DB) BlastAlreadySent(ctx context.Context, sessionID string, recipients []string) (map[string]struct{}, error) {
	out := make(map[string]struct{})
	const chunk = 500
	for i := 0; i < len(recipients); i += chunk {
		end := min(i+chunk, len(recipients))
		q, args, err := sqlx.In(`SELECT recipient FROM blast_recipients WHERE session_id = ? AND status = 'sent' AND recipient IN (?)`, sessionID, recipients[i:end])
		if err != nil {
			return nil, err
		}
		var got []string
		if err := d.SelectContext(ctx, &got, d.Rebind(q), args...); err != nil {
			return nil, fmt.Errorf("blast already sent: %w", err)
		}
		for _, r := range got {
			out[r] = struct{}{}
		}
	}
	return out, nil
}

// ClaimNextDueBlast moves the oldest due pending job to running and returns it, or nil.
func (d *DB) ClaimNextDueBlast(ctx context.Context) (*BlastJobRow, error) {
	var s blastJobScan
	err := d.GetContext(ctx, &s, d.Rebind(
		`SELECT `+d.blastJobCols()+` FROM blast_jobs WHERE status = 'pending' AND (send_at IS NULL OR send_at <= ?) ORDER BY created_at ASC, id ASC LIMIT 1`),
		d.tsArg(time.Now()))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select due blast: %w", err)
	}
	res, err := d.ExecContext(ctx, d.Rebind(`UPDATE blast_jobs SET status = 'running', started_at = ? WHERE id = ? AND status = 'pending'`),
		d.tsArg(time.Now()), s.ID)
	if err != nil {
		return nil, fmt.Errorf("claim blast: %w", err)
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return nil, nil
	}
	s.Status = "running"
	row := s.row()
	return &row, nil
}

// RunningBlast returns the oldest running job, or nil.
func (d *DB) RunningBlast(ctx context.Context) (*BlastJobRow, error) {
	var s blastJobScan
	err := d.GetContext(ctx, &s, `SELECT `+d.blastJobCols()+` FROM blast_jobs WHERE status = 'running' ORDER BY started_at ASC LIMIT 1`)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("select running blast: %w", err)
	}
	row := s.row()
	return &row, nil
}

// ResetSendingBlastRecipients returns interrupted `sending` recipients to `pending`.
func (d *DB) ResetSendingBlastRecipients(ctx context.Context, jobID string) error {
	_, err := d.ExecContext(ctx, d.Rebind(`UPDATE blast_recipients SET status = 'pending', updated_at = ? WHERE job_id = ? AND status = 'sending'`),
		d.tsArg(time.Now()), jobID)
	return err
}

// PendingBlastRecipients returns up to limit pending recipients in insertion order.
func (d *DB) PendingBlastRecipients(ctx context.Context, jobID string, limit int) ([]BlastRecipientRow, error) {
	return d.listBlastRecipients(ctx, jobID, "pending", limit, 0)
}

// ListBlastRecipients pages recipients for a job, optionally filtered by status.
func (d *DB) ListBlastRecipients(ctx context.Context, jobID, status string, limit, offset int) ([]BlastRecipientRow, error) {
	return d.listBlastRecipients(ctx, jobID, status, limit, offset)
}

func (d *DB) listBlastRecipients(ctx context.Context, jobID, status string, limit, offset int) ([]BlastRecipientRow, error) {
	q := `SELECT ` + d.blastRecipientCols() + ` FROM blast_recipients WHERE job_id = ?`
	args := []any{jobID}
	if status != "" {
		q += ` AND status = ?`
		args = append(args, status)
	}
	q += ` ORDER BY id ASC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	var scans []blastRecipientScan
	if err := d.SelectContext(ctx, &scans, d.Rebind(q), args...); err != nil {
		return nil, fmt.Errorf("list blast recipients: %w", err)
	}
	out := make([]BlastRecipientRow, len(scans))
	for i, s := range scans {
		out[i] = s.row()
	}
	return out, nil
}

func (d *DB) updateBlastRecipient(ctx context.Context, jobID, recipient, set string, messageID, lastErr *string) error {
	_, err := d.ExecContext(ctx, d.Rebind(
		`UPDATE blast_recipients SET `+set+`, message_id = COALESCE(?, message_id), last_error = ?, updated_at = ? WHERE job_id = ? AND recipient = ?`),
		messageID, lastErr, d.tsArg(time.Now()), jobID, recipient)
	return err
}

// MarkBlastRecipientSending flags a recipient as in flight.
func (d *DB) MarkBlastRecipientSending(ctx context.Context, jobID, recipient string) error {
	return d.updateBlastRecipient(ctx, jobID, recipient, "status = 'sending'", nil, nil)
}

// MarkBlastRecipientSent settles a recipient as delivered.
func (d *DB) MarkBlastRecipientSent(ctx context.Context, jobID, recipient, messageID string) error {
	return d.updateBlastRecipient(ctx, jobID, recipient, "status = 'sent'", &messageID, nil)
}

// MarkBlastRecipientRetry records a failed attempt and returns the recipient to pending.
func (d *DB) MarkBlastRecipientRetry(ctx context.Context, jobID, recipient, errMsg string) error {
	return d.updateBlastRecipient(ctx, jobID, recipient, "status = 'pending', attempts = attempts + 1", nil, &errMsg)
}

// MarkBlastRecipientDLQ records a failed attempt and parks the recipient in the dead-letter state.
func (d *DB) MarkBlastRecipientDLQ(ctx context.Context, jobID, recipient, errMsg string) error {
	return d.updateBlastRecipient(ctx, jobID, recipient, "status = 'dlq', attempts = attempts + 1", nil, &errMsg)
}

// BumpBlastCounter increments one of sent_count, failed_count, dlq_count.
func (d *DB) BumpBlastCounter(ctx context.Context, jobID, counter string) error {
	switch counter {
	case "sent_count", "failed_count", "dlq_count":
	default:
		return fmt.Errorf("unknown blast counter %q", counter)
	}
	_, err := d.ExecContext(ctx, d.Rebind(`UPDATE blast_jobs SET `+counter+` = `+counter+` + 1 WHERE id = ?`), jobID)
	return err
}

// GetBlastJob returns a job by id, or nil.
func (d *DB) GetBlastJob(ctx context.Context, id string) (*BlastJobRow, error) {
	return d.getBlastJob(ctx, `id = ?`, id)
}

// GetBlastJobScoped returns a job only if it belongs to sessionID, or nil.
func (d *DB) GetBlastJobScoped(ctx context.Context, sessionID, id string) (*BlastJobRow, error) {
	return d.getBlastJob(ctx, `session_id = ? AND id = ?`, sessionID, id)
}

func (d *DB) getBlastJob(ctx context.Context, where string, args ...any) (*BlastJobRow, error) {
	var s blastJobScan
	err := d.GetContext(ctx, &s, d.Rebind(`SELECT `+d.blastJobCols()+` FROM blast_jobs WHERE `+where), args...)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get blast job: %w", err)
	}
	row := s.row()
	return &row, nil
}

// BlastJobStatus returns a job's status, or "" when it does not exist.
func (d *DB) BlastJobStatus(ctx context.Context, id string) (string, error) {
	var st string
	err := d.GetContext(ctx, &st, d.Rebind(`SELECT status FROM blast_jobs WHERE id = ?`), id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return st, err
}

// FinishBlastJob sets a terminal status and finished_at.
func (d *DB) FinishBlastJob(ctx context.Context, id, status string) error {
	_, err := d.ExecContext(ctx, d.Rebind(`UPDATE blast_jobs SET status = ?, finished_at = ? WHERE id = ?`), status, d.tsArg(time.Now()), id)
	return err
}

// CancelBlastJob cancels a pending or running job; false means the state changed concurrently.
func (d *DB) CancelBlastJob(ctx context.Context, sessionID, id string) (bool, error) {
	res, err := d.ExecContext(ctx, d.Rebind(
		`UPDATE blast_jobs SET status = 'cancelled', finished_at = ? WHERE session_id = ? AND id = ? AND status IN ('pending','running')`),
		d.tsArg(time.Now()), sessionID, id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// RequeueFailedBlastRecipients returns dlq/failed recipients to pending with attempts reset.
func (d *DB) RequeueFailedBlastRecipients(ctx context.Context, jobID string) (int64, error) {
	res, err := d.ExecContext(ctx, d.Rebind(
		`UPDATE blast_recipients SET status = 'pending', attempts = 0, last_error = NULL, updated_at = ? WHERE job_id = ? AND status IN ('dlq','failed')`),
		d.tsArg(time.Now()), jobID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ReopenBlastJob returns a non-running job to pending so the worker claims it again.
func (d *DB) ReopenBlastJob(ctx context.Context, jobID string) error {
	_, err := d.ExecContext(ctx, d.Rebind(`UPDATE blast_jobs SET status = 'pending', finished_at = NULL WHERE id = ? AND status != 'running'`), jobID)
	return err
}

// ListBlastJobs lists jobs newest first with optional session and status filters.
func (d *DB) ListBlastJobs(ctx context.Context, sessionID, status string) ([]BlastJobRow, error) {
	q := `SELECT ` + d.blastJobCols() + ` FROM blast_jobs`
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
	if len(clauses) > 0 {
		q += ` WHERE ` + strings.Join(clauses, " AND ")
	}
	q += ` ORDER BY created_at DESC, id DESC`
	var scans []blastJobScan
	if err := d.SelectContext(ctx, &scans, d.Rebind(q), args...); err != nil {
		return nil, fmt.Errorf("list blast jobs: %w", err)
	}
	out := make([]BlastJobRow, len(scans))
	for i, s := range scans {
		out[i] = s.row()
	}
	return out, nil
}
