package store

import (
	"context"
	"fmt"
	"time"
)

func (d *DB) migrateChatTables(ctx context.Context) error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS chat_meta (
			session_id VARCHAR(255) NOT NULL,
			chat_jid VARCHAR(255) NOT NULL,
			pinned_at BIGINT,
			muted_until BIGINT,
			archived INTEGER NOT NULL DEFAULT 0,
			unread_count INTEGER NOT NULL DEFAULT 0,
			ephemeral_expiration INTEGER,
			PRIMARY KEY (session_id, chat_jid)
		)`,
		`CREATE TABLE IF NOT EXISTS message_stars (
			session_id VARCHAR(255) NOT NULL,
			chat_jid VARCHAR(255) NOT NULL,
			message_id VARCHAR(255) NOT NULL,
			PRIMARY KEY (session_id, chat_jid, message_id)
		)`,
	}
	for _, s := range stmts {
		if _, err := d.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("chat tables ddl: %w", err)
		}
	}
	return nil
}

// ChatSummaryRow is one row of the chat list.
type ChatSummaryRow struct {
	JID                 string
	Name                *string
	LastMessageAt       *int64
	LastMessagePreview  *string
	LastMessageKind     *string
	UnreadCount         int32
	Pinned              bool
	MutedUntil          *int64
	Archived            bool
	EphemeralExpiration *int32
}

// StarredRow is one starred message.
type StarredRow struct {
	ChatJID   string
	MessageID string
	SenderJID string
	FromMe    bool
	Timestamp int64
	Kind      string
	Text      *string
}

// StoredMessageRef is the minimum message identity needed to build app-state keys.
type StoredMessageRef struct {
	MessageID string
	SenderJID string
	FromMe    bool
	Timestamp int64
}

var chatMetaColumns = map[string]bool{
	"pinned_at": true, "muted_until": true, "archived": true,
	"unread_count": true, "ephemeral_expiration": true,
}

func (d *DB) setChatMeta(ctx context.Context, sessionID, chatJID, col string, val any) error {
	if !chatMetaColumns[col] {
		return fmt.Errorf("unknown chat_meta column %q", col)
	}
	q := fmt.Sprintf(`INSERT INTO chat_meta (session_id, chat_jid, %[1]s) VALUES (?, ?, ?)
		ON CONFLICT (session_id, chat_jid) DO UPDATE SET %[1]s = excluded.%[1]s`, col)
	if _, err := d.ExecContext(ctx, d.Rebind(q), sessionID, chatJID, val); err != nil {
		return fmt.Errorf("set chat %s: %w", col, err)
	}
	return nil
}

// SetChatPinned pins (at the given unix time) or unpins a chat.
func (d *DB) SetChatPinned(ctx context.Context, sessionID, chatJID string, pinned bool, at int64) error {
	var v any
	if pinned {
		v = at
	}
	return d.setChatMeta(ctx, sessionID, chatJID, "pinned_at", v)
}

// SetChatArchived sets the archived flag; archiving also unpins.
func (d *DB) SetChatArchived(ctx context.Context, sessionID, chatJID string, archived bool) error {
	n := 0
	if archived {
		n = 1
	}
	if err := d.setChatMeta(ctx, sessionID, chatJID, "archived", n); err != nil {
		return err
	}
	if archived {
		return d.setChatMeta(ctx, sessionID, chatJID, "pinned_at", nil)
	}
	return nil
}

// SetChatMuted stores the mute end time; until nil clears the mute, -1 means forever.
func (d *DB) SetChatMuted(ctx context.Context, sessionID, chatJID string, until *int64) error {
	var v any
	if until != nil {
		v = *until
	}
	return d.setChatMeta(ctx, sessionID, chatJID, "muted_until", v)
}

// SetChatUnread sets the unread counter (-1 means manually marked unread).
func (d *DB) SetChatUnread(ctx context.Context, sessionID, chatJID string, n int32) error {
	return d.setChatMeta(ctx, sessionID, chatJID, "unread_count", n)
}

// SetChatEphemeral stores the disappearing-message timer in seconds.
func (d *DB) SetChatEphemeral(ctx context.Context, sessionID, chatJID string, seconds int32) error {
	return d.setChatMeta(ctx, sessionID, chatJID, "ephemeral_expiration", seconds)
}

// IncrementChatUnread adds one unread message unless the chat is manually marked unread.
func (d *DB) IncrementChatUnread(ctx context.Context, sessionID, chatJID string) error {
	_, err := d.ExecContext(ctx, d.Rebind(`INSERT INTO chat_meta (session_id, chat_jid, unread_count) VALUES (?, ?, 1)
		ON CONFLICT (session_id, chat_jid) DO UPDATE SET unread_count =
			CASE WHEN chat_meta.unread_count < 0 THEN chat_meta.unread_count ELSE chat_meta.unread_count + 1 END`),
		sessionID, chatJID)
	if err != nil {
		return fmt.Errorf("increment unread: %w", err)
	}
	return nil
}

// DeleteChatData removes messages, stars and metadata for a chat.
func (d *DB) DeleteChatData(ctx context.Context, sessionID, chatJID string) error {
	return d.clearChat(ctx, sessionID, chatJID, false, true)
}

// ClearChatMessages removes messages from a chat, optionally keeping starred ones.
func (d *DB) ClearChatMessages(ctx context.Context, sessionID, chatJID string, keepStarred bool) error {
	return d.clearChat(ctx, sessionID, chatJID, keepStarred, false)
}

func (d *DB) clearChat(ctx context.Context, sessionID, chatJID string, keepStarred, dropMeta bool) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin clear chat: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	del := `DELETE FROM messages WHERE session_id = ? AND chat_jid = ?`
	if keepStarred {
		del += ` AND message_id NOT IN (SELECT message_id FROM message_stars WHERE session_id = ? AND chat_jid = ?)`
		_, err = tx.ExecContext(ctx, d.Rebind(del), sessionID, chatJID, sessionID, chatJID)
	} else {
		_, err = tx.ExecContext(ctx, d.Rebind(del), sessionID, chatJID)
	}
	if err != nil {
		return fmt.Errorf("clear chat messages: %w", err)
	}
	if !keepStarred {
		if _, err = tx.ExecContext(ctx, d.Rebind(`DELETE FROM message_stars WHERE session_id = ? AND chat_jid = ?`), sessionID, chatJID); err != nil {
			return fmt.Errorf("clear chat stars: %w", err)
		}
	}
	if dropMeta {
		if _, err = tx.ExecContext(ctx, d.Rebind(`DELETE FROM chat_meta WHERE session_id = ? AND chat_jid = ?`), sessionID, chatJID); err != nil {
			return fmt.Errorf("delete chat meta: %w", err)
		}
	} else if _, err = tx.ExecContext(ctx, d.Rebind(`UPDATE chat_meta SET unread_count = 0 WHERE session_id = ? AND chat_jid = ?`), sessionID, chatJID); err != nil {
		return fmt.Errorf("reset unread: %w", err)
	}
	return tx.Commit()
}

// DeleteMessageRow removes a single message and its star.
func (d *DB) DeleteMessageRow(ctx context.Context, sessionID, chatJID, messageID string) error {
	if _, err := d.ExecContext(ctx, d.Rebind(`DELETE FROM messages WHERE session_id = ? AND chat_jid = ? AND message_id = ?`), sessionID, chatJID, messageID); err != nil {
		return fmt.Errorf("delete message: %w", err)
	}
	return d.SetMessageStar(ctx, sessionID, chatJID, messageID, false)
}

// SetMessageStar records or removes a star.
func (d *DB) SetMessageStar(ctx context.Context, sessionID, chatJID, messageID string, starred bool) error {
	if starred {
		_, err := d.ExecContext(ctx, d.Rebind(`INSERT INTO message_stars (session_id, chat_jid, message_id) VALUES (?, ?, ?)
			ON CONFLICT (session_id, chat_jid, message_id) DO NOTHING`), sessionID, chatJID, messageID)
		if err != nil {
			return fmt.Errorf("star message: %w", err)
		}
		return nil
	}
	if _, err := d.ExecContext(ctx, d.Rebind(`DELETE FROM message_stars WHERE session_id = ? AND chat_jid = ? AND message_id = ?`), sessionID, chatJID, messageID); err != nil {
		return fmt.Errorf("unstar message: %w", err)
	}
	return nil
}

func (d *DB) tsText() string {
	if d.Dialect == DialectPostgres {
		return "to_char(m.msg_timestamp AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS')"
	}
	return "m.msg_timestamp"
}

func parseTS(s string) int64 {
	t, err := time.Parse("2006-01-02 15:04:05", s)
	if err != nil {
		if t, err = time.Parse(time.RFC3339, s); err != nil {
			return 0
		}
	}
	return t.Unix()
}

// GetStoredMessage looks up one message in the history index. Returns nil when absent.
func (d *DB) GetStoredMessage(ctx context.Context, sessionID, chatJID, messageID string) (*StoredMessageRef, error) {
	q := fmt.Sprintf(`SELECT m.message_id, m.sender_jid, m.direction, %s FROM messages m
		WHERE m.session_id = ? AND m.chat_jid = ? AND m.message_id = ?`, d.tsText())
	rows, err := d.QueryContext(ctx, d.Rebind(q), sessionID, chatJID, messageID)
	if err != nil {
		return nil, fmt.Errorf("get stored message: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var r StoredMessageRef
	var dir, ts string
	if err := rows.Scan(&r.MessageID, &r.SenderJID, &dir, &ts); err != nil {
		return nil, fmt.Errorf("scan stored message: %w", err)
	}
	r.FromMe = dir == "out"
	r.Timestamp = parseTS(ts)
	return &r, nil
}

// LastStoredMessage returns the newest stored message of a chat or nil.
func (d *DB) LastStoredMessage(ctx context.Context, sessionID, chatJID string) (*StoredMessageRef, error) {
	q := fmt.Sprintf(`SELECT m.message_id, m.sender_jid, m.direction, %s FROM messages m
		WHERE m.session_id = ? AND m.chat_jid = ? ORDER BY m.msg_timestamp DESC, m.id DESC LIMIT 1`, d.tsText())
	rows, err := d.QueryContext(ctx, d.Rebind(q), sessionID, chatJID)
	if err != nil {
		return nil, fmt.Errorf("last stored message: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var r StoredMessageRef
	var dir, ts string
	if err := rows.Scan(&r.MessageID, &r.SenderJID, &dir, &ts); err != nil {
		return nil, fmt.Errorf("scan last message: %w", err)
	}
	r.FromMe = dir == "out"
	r.Timestamp = parseTS(ts)
	return &r, nil
}

// ListChats returns chats known from message history or chat metadata, newest activity first.
func (d *DB) ListChats(ctx context.Context, sessionID string, archived bool, limit int) ([]ChatSummaryRow, error) {
	arch := 0
	if archived {
		arch = 1
	}
	q := fmt.Sprintf(`SELECT j.jid, c.push_name, lm.msg_type, lm.body, lm.ts,
			cm.unread_count, cm.pinned_at, cm.muted_until, cm.archived, cm.ephemeral_expiration
		FROM (SELECT chat_jid AS jid FROM messages WHERE session_id = ?
			UNION SELECT chat_jid FROM chat_meta WHERE session_id = ?) j
		LEFT JOIN chat_meta cm ON cm.session_id = ? AND cm.chat_jid = j.jid
		LEFT JOIN contacts c ON c.session_id = ? AND c.jid = j.jid
		LEFT JOIN (SELECT m.chat_jid AS chat_jid, m.msg_type AS msg_type, m.body AS body, %s AS ts, m.msg_timestamp AS raw_ts, m.id AS mid
			FROM messages m WHERE m.session_id = ? AND m.id = (
				SELECT m2.id FROM messages m2 WHERE m2.session_id = m.session_id AND m2.chat_jid = m.chat_jid
				ORDER BY m2.msg_timestamp DESC, m2.id DESC LIMIT 1)) lm ON lm.chat_jid = j.jid
		WHERE COALESCE(cm.archived, 0) = ?
		ORDER BY (CASE WHEN cm.pinned_at IS NULL THEN 0 ELSE 1 END) DESC, cm.pinned_at DESC, lm.raw_ts DESC
		LIMIT ?`, d.tsText())
	rows, err := d.QueryContext(ctx, d.Rebind(q), sessionID, sessionID, sessionID, sessionID, sessionID, arch, limit)
	if err != nil {
		return nil, fmt.Errorf("list chats: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]ChatSummaryRow, 0)
	for rows.Next() {
		var r ChatSummaryRow
		var kind, body, ts *string
		var unread, archivedN, eph *int64
		var pinnedAt *int64
		if err := rows.Scan(&r.JID, &r.Name, &kind, &body, &ts, &unread, &pinnedAt, &r.MutedUntil, &archivedN, &eph); err != nil {
			return nil, fmt.Errorf("scan chat: %w", err)
		}
		r.LastMessageKind = kind
		r.LastMessagePreview = body
		if ts != nil {
			v := parseTS(*ts)
			r.LastMessageAt = &v
		}
		if unread != nil {
			r.UnreadCount = int32(*unread)
		}
		r.Pinned = pinnedAt != nil
		r.Archived = archivedN != nil && *archivedN != 0
		if eph != nil {
			v := int32(*eph)
			r.EphemeralExpiration = &v
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListStarred returns up to limit starred messages, newest first.
func (d *DB) ListStarred(ctx context.Context, sessionID string, limit int) ([]StarredRow, error) {
	q := fmt.Sprintf(`SELECT m.chat_jid, m.message_id, m.sender_jid, m.direction, %s, m.msg_type, m.body
		FROM message_stars s JOIN messages m ON m.session_id = s.session_id AND m.chat_jid = s.chat_jid AND m.message_id = s.message_id
		WHERE s.session_id = ? ORDER BY m.msg_timestamp DESC, m.id DESC LIMIT ?`, d.tsText())
	rows, err := d.QueryContext(ctx, d.Rebind(q), sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("list starred: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]StarredRow, 0)
	for rows.Next() {
		var r StarredRow
		var dir, ts string
		if err := rows.Scan(&r.ChatJID, &r.MessageID, &r.SenderJID, &dir, &ts, &r.Kind, &r.Text); err != nil {
			return nil, fmt.Errorf("scan starred: %w", err)
		}
		r.FromMe = dir == "out"
		r.Timestamp = parseTS(ts)
		out = append(out, r)
	}
	return out, rows.Err()
}
