package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/fiandev/wago/internal/model"
)

// MessageRecord represents a row in the gateway messages search index.
type MessageRecord struct {
	MessageID       string
	SessionID       string
	ChatJID         string
	SenderJID       string
	Direction       string // "in" | "out"
	MsgType         string
	Body            *string
	MsgTimestamp    time.Time
	MediaKey        *string
	FileSHA256      *string
	FileEncSHA256   *string
	DirectPath      *string
	FileLength      *int64
	MediaType       *string
	Mimetype        *string
	QuotedMessageID *string
	QuotedSenderJID *string
}

// InsertMessage inserts a message into the gateway search index (idempotent on (session_id, message_id)).
func (d *DB) InsertMessage(ctx context.Context, m MessageRecord) error {
	if d.Dialect == DialectPostgres {
		_, err := d.ExecContext(ctx,
			`INSERT INTO messages (
				message_id, session_id, chat_jid, sender_jid, direction, msg_type, body, msg_timestamp,
				media_key, file_sha256, file_enc_sha256, direct_path, file_length, media_type, mimetype,
				quoted_message_id, quoted_sender_jid
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
			ON CONFLICT (session_id, message_id) DO NOTHING`,
			m.MessageID, m.SessionID, m.ChatJID, m.SenderJID, m.Direction, m.MsgType, m.Body, m.MsgTimestamp.UTC(),
			m.MediaKey, m.FileSHA256, m.FileEncSHA256, m.DirectPath, m.FileLength, m.MediaType, m.Mimetype,
			m.QuotedMessageID, m.QuotedSenderJID,
		)
		return err
	}

	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	res, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO messages (
			message_id, session_id, chat_jid, sender_jid, direction, msg_type, body, msg_timestamp, created_at,
			media_key, file_sha256, file_enc_sha256, direct_path, file_length, media_type, mimetype,
			quoted_message_id, quoted_sender_jid
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		m.MessageID, m.SessionID, m.ChatJID, m.SenderJID, m.Direction, m.MsgType, m.Body,
		m.MsgTimestamp.UTC().Format(tsLayout), nowUTC(),
		m.MediaKey, m.FileSHA256, m.FileEncSHA256, m.DirectPath, m.FileLength, m.MediaType, m.Mimetype,
		m.QuotedMessageID, m.QuotedSenderJID,
	)
	if err != nil {
		return fmt.Errorf("insert message: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected > 0 && m.Body != nil && *m.Body != "" {
		_, _ = tx.ExecContext(ctx,
			`INSERT INTO messages_fts (body, session_id, message_id) VALUES (?, ?, ?)`,
			*m.Body, m.SessionID, m.MessageID,
		)
	}
	return tx.Commit()
}

func clampLimit(limit int) int {
	if limit <= 0 {
		return 20
	}
	if limit > 100 {
		return 100
	}
	return limit
}

func sanitizeFTSQuery(q string) string {
	terms := strings.Fields(q)
	if len(terms) == 0 {
		return ""
	}
	quoted := make([]string, 0, len(terms))
	for _, t := range terms {
		t = strings.ReplaceAll(t, `"`, `""`)
		quoted = append(quoted, `"`+t+`"`)
	}
	return strings.Join(quoted, " ")
}

// SearchMessages searches the messages FTS index (all sessions or a single session).
func (d *DB) SearchMessages(ctx context.Context, query string, sessionID *string, limit, offset int) ([]model.MessageHit, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, &model.BadRequestError{Message: "Search query 'q' must not be empty"}
	}
	limit = clampLimit(limit)
	if offset < 0 {
		offset = 0
	}

	var rows *sql.Rows
	var err error
	if d.Dialect == DialectPostgres {
		if sessionID != nil && *sessionID != "" {
			rows, err = d.QueryContext(ctx,
				`SELECT id, message_id, session_id, chat_jid, sender_jid, direction, msg_type, body,
					to_char(msg_timestamp AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS'),
					quoted_message_id, quoted_sender_jid,
					ts_headline('simple', coalesce(body,''), plainto_tsquery('simple', $1), 'StartSel=<b>, StopSel=</b>, MaxFragments=1')
				FROM messages
				WHERE session_id = $2 AND body_tsv @@ plainto_tsquery('simple', $1)
				ORDER BY msg_timestamp DESC, id DESC
				LIMIT $3 OFFSET $4`,
				q, *sessionID, limit, offset,
			)
		} else {
			rows, err = d.QueryContext(ctx,
				`SELECT id, message_id, session_id, chat_jid, sender_jid, direction, msg_type, body,
					to_char(msg_timestamp AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS'),
					quoted_message_id, quoted_sender_jid,
					ts_headline('simple', coalesce(body,''), plainto_tsquery('simple', $1), 'StartSel=<b>, StopSel=</b>, MaxFragments=1')
				FROM messages
				WHERE body_tsv @@ plainto_tsquery('simple', $1)
				ORDER BY msg_timestamp DESC, id DESC
				LIMIT $2 OFFSET $3`,
				q, limit, offset,
			)
		}
	} else {
		ftsQuery := sanitizeFTSQuery(q)
		if sessionID != nil && *sessionID != "" {
			rows, err = d.QueryContext(ctx,
				`SELECT m.id, m.message_id, m.session_id, m.chat_jid, m.sender_jid, m.direction, m.msg_type, m.body,
					m.msg_timestamp, m.quoted_message_id, m.quoted_sender_jid,
					snippet(messages_fts, 0, '<b>', '</b>', '...', 16)
				FROM messages_fts
				JOIN messages m ON m.session_id = messages_fts.session_id AND m.message_id = messages_fts.message_id
				WHERE messages_fts MATCH ? AND m.session_id = ?
				ORDER BY m.msg_timestamp DESC, m.id DESC
				LIMIT ? OFFSET ?`,
				ftsQuery, *sessionID, limit, offset,
			)
		} else {
			rows, err = d.QueryContext(ctx,
				`SELECT m.id, m.message_id, m.session_id, m.chat_jid, m.sender_jid, m.direction, m.msg_type, m.body,
					m.msg_timestamp, m.quoted_message_id, m.quoted_sender_jid,
					snippet(messages_fts, 0, '<b>', '</b>', '...', 16)
				FROM messages_fts
				JOIN messages m ON m.session_id = messages_fts.session_id AND m.message_id = messages_fts.message_id
				WHERE messages_fts MATCH ?
				ORDER BY m.msg_timestamp DESC, m.id DESC
				LIMIT ? OFFSET ?`,
				ftsQuery, limit, offset,
			)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("search messages: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.MessageHit, 0)
	for rows.Next() {
		var h model.MessageHit
		if err := rows.Scan(
			&h.ID, &h.MessageID, &h.SessionID, &h.ChatJID, &h.SenderJID,
			&h.Direction, &h.MsgType, &h.Body, &h.MsgTimestamp,
			&h.QuotedMessageID, &h.QuotedSenderJID, &h.Snippet,
		); err != nil {
			return nil, fmt.Errorf("scan search hit: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// ListSessionMessages returns cursor-paginated stored messages for a session, newest first.
func (d *DB) ListSessionMessages(ctx context.Context, sessionID string, after *int64, limit int) ([]model.MessageHit, *int64, error) {
	limit = clampLimit(limit)
	tsExpr := "msg_timestamp"
	if d.Dialect == DialectPostgres {
		tsExpr = "to_char(msg_timestamp AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS')"
	}

	var query string
	var args []any
	if after != nil && *after > 0 {
		query = d.Rebind(fmt.Sprintf(
			`SELECT id, message_id, session_id, chat_jid, sender_jid, direction, msg_type, body, %s, quoted_message_id, quoted_sender_jid
			FROM messages WHERE session_id = ? AND id < ? ORDER BY id DESC LIMIT ?`, tsExpr))
		args = []any{sessionID, *after, limit}
	} else {
		query = d.Rebind(fmt.Sprintf(
			`SELECT id, message_id, session_id, chat_jid, sender_jid, direction, msg_type, body, %s, quoted_message_id, quoted_sender_jid
			FROM messages WHERE session_id = ? ORDER BY id DESC LIMIT ?`, tsExpr))
		args = []any{sessionID, limit}
	}

	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, fmt.Errorf("list session messages: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.MessageHit, 0)
	for rows.Next() {
		var h model.MessageHit
		if err := rows.Scan(
			&h.ID, &h.MessageID, &h.SessionID, &h.ChatJID, &h.SenderJID,
			&h.Direction, &h.MsgType, &h.Body, &h.MsgTimestamp,
			&h.QuotedMessageID, &h.QuotedSenderJID,
		); err != nil {
			return nil, nil, fmt.Errorf("scan session message: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	var nextCursor *int64
	if len(out) == limit {
		c := out[len(out)-1].ID
		nextCursor = &c
	}
	return out, nextCursor, nil
}

// ListChatMessages returns messages for a specific chat in a session, including contact push_name and media pointers.
func (d *DB) ListChatMessages(ctx context.Context, sessionID, chatJID string, limit, offset int) ([]model.MessageHit, error) {
	limit = clampLimit(limit)
	if offset < 0 {
		offset = 0
	}
	tsExpr := "m.msg_timestamp"
	if d.Dialect == DialectPostgres {
		tsExpr = "to_char(m.msg_timestamp AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS')"
	}

	query := d.Rebind(fmt.Sprintf(
		`SELECT m.id, m.message_id, m.session_id, m.chat_jid, m.sender_jid, m.direction, m.msg_type, m.body, %s,
			m.quoted_message_id, m.quoted_sender_jid, c.push_name,
			m.direct_path, m.media_key, m.file_sha256, m.file_enc_sha256, m.file_length, m.media_type, m.mimetype
		FROM messages m
		LEFT JOIN contacts c ON c.session_id = m.session_id AND c.jid = m.sender_jid
		WHERE m.session_id = ? AND m.chat_jid = ?
		ORDER BY m.msg_timestamp DESC, m.id DESC
		LIMIT ? OFFSET ?`, tsExpr))

	rows, err := d.QueryContext(ctx, query, sessionID, chatJID, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list chat messages: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.MessageHit, 0)
	for rows.Next() {
		var h model.MessageHit
		var dp, mk, fsha, fesha, mt, mime *string
		var flen *int64
		if err := rows.Scan(
			&h.ID, &h.MessageID, &h.SessionID, &h.ChatJID, &h.SenderJID,
			&h.Direction, &h.MsgType, &h.Body, &h.MsgTimestamp,
			&h.QuotedMessageID, &h.QuotedSenderJID, &h.PushName,
			&dp, &mk, &fsha, &fesha, &flen, &mt, &mime,
		); err != nil {
			return nil, fmt.Errorf("scan chat message: %w", err)
		}
		if dp != nil && *dp != "" {
			h.Media = &model.MessageMedia{
				DirectPath:    dp,
				MediaKey:      mk,
				FileSHA256:    fsha,
				FileEncSHA256: fesha,
				FileLength:    flen,
				MediaType:     mt,
				Mimetype:      mime,
			}
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
