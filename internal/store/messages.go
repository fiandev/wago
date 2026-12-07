package store

import (
	"context"
	"fmt"
	"time"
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
