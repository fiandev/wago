package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fiandev/wago/internal/model"
)

func (d *DB) migrateChatStoreTables(ctx context.Context) error {
	if d.Dialect == DialectPostgres {
		stmts := []string{
			`ALTER TABLE chat_meta ADD COLUMN IF NOT EXISTS name TEXT`,
			`ALTER TABLE chat_meta ADD COLUMN IF NOT EXISTS last_message_ts_ms BIGINT NOT NULL DEFAULT 0`,
			`ALTER TABLE chat_meta ADD COLUMN IF NOT EXISTS last_message_preview TEXT`,
			`ALTER TABLE chat_meta ADD COLUMN IF NOT EXISTS last_message_kind TEXT`,
			`ALTER TABLE chat_meta ADD COLUMN IF NOT EXISTS read_boundary_ms BIGINT NOT NULL DEFAULT 0`,
			`ALTER TABLE chat_meta ADD COLUMN IF NOT EXISTS read_boundary_ids TEXT`,
			`ALTER TABLE chat_meta ADD COLUMN IF NOT EXISTS pinned_at_ms BIGINT`,
			`ALTER TABLE chat_meta ADD COLUMN IF NOT EXISTS muted_until_ms BIGINT`,
			`ALTER TABLE messages ADD COLUMN IF NOT EXISTS timestamp_ms BIGINT NOT NULL DEFAULT 0`,
			`ALTER TABLE messages ADD COLUMN IF NOT EXISTS proto BYTEA`,
			`ALTER TABLE messages ADD COLUMN IF NOT EXISTS status INTEGER NOT NULL DEFAULT 1`,
			`ALTER TABLE messages ADD COLUMN IF NOT EXISTS edited_at_ms BIGINT`,
			`ALTER TABLE messages ADD COLUMN IF NOT EXISTS revoked INTEGER NOT NULL DEFAULT 0`,
			`CREATE INDEX IF NOT EXISTS idx_messages_session_chat_ts ON messages(session_id, chat_jid, timestamp_ms DESC, id DESC)`,
			`CREATE INDEX IF NOT EXISTS idx_messages_session_kind_ts ON messages(session_id, msg_type, timestamp_ms DESC, id DESC)`,
			`CREATE TABLE IF NOT EXISTS message_reactions (
				session_id VARCHAR(255) NOT NULL,
				chat_jid VARCHAR(255) NOT NULL,
				msg_id VARCHAR(255) NOT NULL,
				sender_jid VARCHAR(255) NOT NULL,
				emoji TEXT NOT NULL,
				ts_ms BIGINT NOT NULL,
				PRIMARY KEY (session_id, chat_jid, msg_id, sender_jid)
			)`,
			`CREATE TABLE IF NOT EXISTS message_receipts (
				session_id VARCHAR(255) NOT NULL,
				chat_jid VARCHAR(255) NOT NULL,
				msg_id VARCHAR(255) NOT NULL,
				user_jid VARCHAR(255) NOT NULL,
				receipt_type INTEGER NOT NULL,
				ts_ms BIGINT NOT NULL,
				PRIMARY KEY (session_id, chat_jid, msg_id, user_jid, receipt_type)
			)`,
			`CREATE TABLE IF NOT EXISTS chat_store_polls (
				session_id VARCHAR(255) NOT NULL,
				chat_jid VARCHAR(255) NOT NULL,
				msg_id VARCHAR(255) NOT NULL,
				question TEXT NOT NULL,
				options_json TEXT NOT NULL,
				selectable_count INTEGER NOT NULL DEFAULT 0,
				creator_jid VARCHAR(255) NOT NULL,
				from_me INTEGER NOT NULL DEFAULT 0,
				secret BYTEA,
				PRIMARY KEY (session_id, chat_jid, msg_id)
			)`,
			`CREATE TABLE IF NOT EXISTS chat_store_poll_votes (
				session_id VARCHAR(255) NOT NULL,
				chat_jid VARCHAR(255) NOT NULL,
				poll_msg_id VARCHAR(255) NOT NULL,
				voter_jid VARCHAR(255) NOT NULL,
				selected_hashes_json TEXT NOT NULL,
				sender_ts_ms BIGINT NOT NULL,
				PRIMARY KEY (session_id, chat_jid, poll_msg_id, voter_jid)
			)`,
		}
		for _, s := range stmts {
			if _, err := d.ExecContext(ctx, s); err != nil {
				return fmt.Errorf("postgres chatstore ddl: %w", err)
			}
		}
		return nil
	}

	if err := d.ensureSQLiteColumns(ctx, "chat_meta", [][2]string{
		{"name", "TEXT"},
		{"last_message_ts_ms", "INTEGER NOT NULL DEFAULT 0"},
		{"last_message_preview", "TEXT"},
		{"last_message_kind", "TEXT"},
		{"read_boundary_ms", "INTEGER NOT NULL DEFAULT 0"},
		{"read_boundary_ids", "TEXT"},
		{"pinned_at_ms", "INTEGER"},
		{"muted_until_ms", "INTEGER"},
	}); err != nil {
		return err
	}

	if err := d.ensureSQLiteColumns(ctx, "messages", [][2]string{
		{"timestamp_ms", "INTEGER NOT NULL DEFAULT 0"},
		{"proto", "BLOB"},
		{"status", "INTEGER NOT NULL DEFAULT 1"},
		{"edited_at_ms", "INTEGER"},
		{"revoked", "INTEGER NOT NULL DEFAULT 0"},
	}); err != nil {
		return err
	}

	stmts := []string{
		`CREATE INDEX IF NOT EXISTS idx_messages_session_chat_ts ON messages(session_id, chat_jid, timestamp_ms DESC, id DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_messages_session_kind_ts ON messages(session_id, msg_type, timestamp_ms DESC, id DESC)`,
		`CREATE TABLE IF NOT EXISTS message_reactions (
			session_id TEXT NOT NULL,
			chat_jid TEXT NOT NULL,
			msg_id TEXT NOT NULL,
			sender_jid TEXT NOT NULL,
			emoji TEXT NOT NULL,
			ts_ms INTEGER NOT NULL,
			PRIMARY KEY (session_id, chat_jid, msg_id, sender_jid)
		)`,
		`CREATE TABLE IF NOT EXISTS message_receipts (
			session_id TEXT NOT NULL,
			chat_jid TEXT NOT NULL,
			msg_id TEXT NOT NULL,
			user_jid TEXT NOT NULL,
			receipt_type INTEGER NOT NULL,
			ts_ms INTEGER NOT NULL,
			PRIMARY KEY (session_id, chat_jid, msg_id, user_jid, receipt_type)
		)`,
		`CREATE TABLE IF NOT EXISTS chat_store_polls (
			session_id TEXT NOT NULL,
			chat_jid TEXT NOT NULL,
			msg_id TEXT NOT NULL,
			question TEXT NOT NULL,
			options_json TEXT NOT NULL,
			selectable_count INTEGER NOT NULL DEFAULT 0,
			creator_jid TEXT NOT NULL,
			from_me INTEGER NOT NULL DEFAULT 0,
			secret BLOB,
			PRIMARY KEY (session_id, chat_jid, msg_id)
		)`,
		`CREATE TABLE IF NOT EXISTS chat_store_poll_votes (
			session_id TEXT NOT NULL,
			chat_jid TEXT NOT NULL,
			poll_msg_id TEXT NOT NULL,
			voter_jid TEXT NOT NULL,
			selected_hashes_json TEXT NOT NULL,
			sender_ts_ms INTEGER NOT NULL,
			PRIMARY KEY (session_id, chat_jid, poll_msg_id, voter_jid)
		)`,
	}
	for _, s := range stmts {
		if _, err := d.ExecContext(ctx, s); err != nil {
			return fmt.Errorf("sqlite chatstore ddl: %w", err)
		}
	}
	return nil
}

// StoreChangeResult summarizes which surfaces changed during a store write.
type StoreChangeResult struct {
	Chats        bool
	Contacts     bool
	MessageChats []string
}

// StorePollRow holds stored poll metadata for poll_results and vote.
type StorePollRow struct {
	ChatJID         string
	MsgID           string
	Question        string
	Options         []string
	SelectableCount uint32
	CreatorJID      string
	FromMe          bool
	Secret          []byte
}

// StorePollVoteRow holds one voter's latest decrypted option hashes.
type StorePollVoteRow struct {
	VoterJID       string
	SelectedHashes [][]byte
	SenderTsMs     int64
}

func (d *DB) formatTimestampParam(tsMs int64) any {
	t := time.UnixMilli(tsMs).UTC()
	if d.Dialect == DialectPostgres {
		return t
	}
	return t.Format(tsLayout)
}

func (d *DB) tsExpr(alias string) string {
	if d.Dialect == DialectPostgres {
		return fmt.Sprintf("to_char(%s.msg_timestamp AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS')", alias)
	}
	return alias + ".msg_timestamp"
}

func inPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	parts := make([]string, n)
	for i := range parts {
		parts[i] = "?"
	}
	return strings.Join(parts, ",")
}

func nonADJID(raw string) string {
	parsed, err := model.ParseJID(raw)
	if err != nil {
		return raw
	}
	user := parsed.User
	if idx := strings.IndexByte(user, ':'); idx >= 0 {
		user = user[:idx]
	}
	return model.JID{User: user, Server: parsed.Server}.String()
}

// StoreChatKeyCandidates expands rawChat with any known PN/LID aliases from contacts plus extraAliases.
func (d *DB) StoreChatKeyCandidates(ctx context.Context, sessionID, rawChat string, extraAliases ...string) ([]string, error) {
	seen := make(map[string]struct{})
	add := func(s string) {
		if s == "" {
			return
		}
		if _, ok := seen[s]; !ok {
			seen[s] = struct{}{}
		}
	}

	norm := nonADJID(rawChat)
	add(norm)
	if rawChat != norm && rawChat != "" {
		add(rawChat)
	}
	for _, a := range extraAliases {
		if a != "" {
			add(nonADJID(a))
			add(a)
		}
	}

	seed := make([]string, 0, len(seen))
	for k := range seen {
		seed = append(seed, k)
	}
	if len(seed) > 0 {
		args := make([]any, 0, 1+2*len(seed))
		args = append(args, sessionID)
		for _, s := range seed {
			args = append(args, s)
		}
		for _, s := range seed {
			args = append(args, s)
		}
		ph := inPlaceholders(len(seed))
		rows, err := d.QueryContext(ctx,
			d.Rebind(fmt.Sprintf(`SELECT jid, lid_jid FROM contacts WHERE session_id = ? AND (jid IN (%s) OR lid_jid IN (%s))`, ph, ph)),
			args...,
		)
		if err == nil {
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				var jid string
				var lid sql.NullString
				if scanErr := rows.Scan(&jid, &lid); scanErr == nil {
					add(jid)
					if lid.Valid {
						add(lid.String)
					}
				}
			}
		}
	}

	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

// StoreApplyInboundMessage materializes a normalized inbound message (or edit/revoke/reaction) and updates FTS/chat_meta.
func (d *DB) StoreApplyInboundMessage(
	ctx context.Context,
	sessionID string,
	rec MessageRecord,
	in *model.StoreMessageInput,
	bumpUnread bool,
) (StoreChangeResult, error) {
	var changes StoreChangeResult
	if in == nil {
		return changes, nil
	}

	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return changes, fmt.Errorf("begin store inbound: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if !in.FromMe && in.SenderJID != "" {
		if in.PushName != "" {
			if err := d.upsertContactPushTx(ctx, tx, sessionID, in.SenderJID, in.SenderAltJID, in.PushName); err != nil {
				return changes, err
			}
			changes.Contacts = true
		}
		if in.BusinessName != "" {
			if err := d.upsertContactBizTx(ctx, tx, sessionID, in.SenderJID, in.BusinessName); err != nil {
				return changes, err
			}
			changes.Contacts = true
		}
	}

	switch in.Op {
	case model.StoreOpIgnore:
		if err := tx.Commit(); err != nil {
			return changes, err
		}
		return changes, nil

	case model.StoreOpReact:
		if err := d.upsertReactionTx(ctx, tx, sessionID, in.ChatJID, in.TargetID, in.SenderJID, in.ReactionEmoji, in.TimestampMs); err != nil {
			return changes, err
		}
		changes.MessageChats = append(changes.MessageChats, in.ChatJID)

	case model.StoreOpEdit:
		chatChanged, err := d.applyEditTx(ctx, tx, sessionID, in.ChatJID, in.TargetID, in.SenderJID, in.FromMe, in.Kind, in.Text, in.ProtoBytes, in.TimestampMs)
		if err != nil {
			return changes, err
		}
		if chatChanged {
			changes.Chats = true
		}
		changes.MessageChats = append(changes.MessageChats, in.ChatJID)

	case model.StoreOpRevoke:
		targetSender := in.SenderJID
		if in.TargetParticipant != nil && *in.TargetParticipant != "" {
			targetSender = nonADJID(*in.TargetParticipant)
		}
		chatChanged, err := d.applyRevokeTx(ctx, tx, sessionID, in.ChatJID, in.TargetID, targetSender, in.TargetFromMe, in.TimestampMs)
		if err != nil {
			return changes, err
		}
		if chatChanged {
			changes.Chats = true
		}
		changes.MessageChats = append(changes.MessageChats, in.ChatJID)

	case model.StoreOpStore:
		rec.MsgType = in.Kind
		rec.Body = in.Text
		inserted, refreshed, err := d.insertStoreMessageTx(ctx, tx, rec, in.TimestampMs, in.ProtoBytes, int32(in.Status), in.Starred, true)
		if err != nil {
			return changes, err
		}
		if in.PollCreation != nil {
			if err := d.savePollTx(ctx, tx, sessionID, in.ChatJID, in.MessageID, in.PollCreation, in.SenderJID, in.FromMe); err != nil {
				return changes, err
			}
		}
		if in.PollVote != nil {
			if err := d.savePollVoteTx(ctx, tx, sessionID, in.ChatJID, in.PollVote.PollMsgID, in.PollVote.VoterJID, in.PollVote.SelectedHashes, in.PollVote.SenderTsMs); err != nil {
				return changes, err
			}
		}
		if inserted || refreshed {
			unreadDelta := int32(0)
			if inserted && !in.FromMe && bumpUnread {
				unreadDelta = 1
			}
			if err := d.bumpChatTx(ctx, tx, sessionID, in.ChatJID, in.MessageID, in.TimestampMs, in.Text, &in.Kind, unreadDelta); err != nil {
				return changes, err
			}
			changes.Chats = true
		}
		changes.MessageChats = append(changes.MessageChats, in.ChatJID)
	}

	if err := tx.Commit(); err != nil {
		return changes, fmt.Errorf("commit store inbound: %w", err)
	}
	return changes, nil
}

// StoreRecordOutgoing persists an outgoing message into the chat store and updates chat_meta preview.
func (d *DB) StoreRecordOutgoing(
	ctx context.Context,
	sessionID, msgID, chatJID, kind string,
	body *string,
	tsMs int64,
	protoBytes []byte,
	quotedID, quotedSender *string,
) error {
	if msgID == "" {
		return nil
	}
	if tsMs <= 0 {
		tsMs = time.Now().UTC().UnixMilli()
	}
	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	rec := MessageRecord{
		MessageID:       msgID,
		SessionID:       sessionID,
		ChatJID:         chatJID,
		SenderJID:       "",
		Direction:       "out",
		MsgType:         kind,
		Body:            body,
		MsgTimestamp:    time.UnixMilli(tsMs).UTC(),
		QuotedMessageID: quotedID,
		QuotedSenderJID: quotedSender,
	}
	inserted, refreshed, err := d.insertStoreMessageTx(ctx, tx, rec, tsMs, protoBytes, int32(model.MessageStatusPending), false, true)
	if err != nil {
		return err
	}
	if inserted || refreshed {
		if err := d.bumpChatTx(ctx, tx, sessionID, chatJID, msgID, tsMs, body, &kind, 0); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StoreSavePoll records poll creation metadata for /polls/{chat}/{message_id} and /vote.
func (d *DB) StoreSavePoll(
	ctx context.Context,
	sessionID, chatJID, msgID string,
	poll *model.PollCreationData,
	creatorJID string,
	fromMe bool,
) error {
	if poll == nil || msgID == "" {
		return nil
	}
	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := d.savePollTx(ctx, tx, sessionID, chatJID, msgID, poll, creatorJID, fromMe); err != nil {
		return err
	}
	return tx.Commit()
}

// StoreSavePollVote persists a decrypted poll vote from voterJID.
func (d *DB) StoreSavePollVote(
	ctx context.Context,
	sessionID, chatJID, pollMsgID, voterJID string,
	selectedHashes [][]byte,
	senderTsMs int64,
) error {
	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := d.savePollVoteTx(ctx, tx, sessionID, chatJID, pollMsgID, voterJID, selectedHashes, senderTsMs); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) savePollTx(
	ctx context.Context,
	tx *sqlTxWrapper,
	sessionID, chatJID, msgID string,
	poll *model.PollCreationData,
	creatorJID string,
	fromMe bool,
) error {
	optsJSON, err := json.Marshal(poll.Options)
	if err != nil {
		return err
	}
	fm := 0
	if fromMe {
		fm = 1
	}
	_, err = tx.ExecContext(ctx, d.Rebind(`INSERT INTO chat_store_polls
		(session_id, chat_jid, msg_id, question, options_json, selectable_count, creator_jid, from_me, secret)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (session_id, chat_jid, msg_id) DO UPDATE SET
			question = excluded.question,
			options_json = excluded.options_json,
			selectable_count = excluded.selectable_count,
			creator_jid = CASE WHEN excluded.creator_jid <> '' THEN excluded.creator_jid ELSE chat_store_polls.creator_jid END,
			secret = COALESCE(excluded.secret, chat_store_polls.secret)`),
		sessionID, chatJID, msgID, poll.Question, string(optsJSON), int32(poll.SelectableCount), nonADJID(creatorJID), fm, poll.Secret,
	)
	return err
}

func (d *DB) savePollVoteTx(
	ctx context.Context,
	tx *sqlTxWrapper,
	sessionID, chatJID, pollMsgID, voterJID string,
	selectedHashes [][]byte,
	senderTsMs int64,
) error {
	encoded := make([]string, 0, len(selectedHashes))
	for _, h := range selectedHashes {
		encoded = append(encoded, base64.StdEncoding.EncodeToString(h))
	}
	rawJSON, err := json.Marshal(encoded)
	if err != nil {
		return err
	}
	voter := nonADJID(voterJID)
	_, err = tx.ExecContext(ctx, d.Rebind(`INSERT INTO chat_store_poll_votes
		(session_id, chat_jid, poll_msg_id, voter_jid, selected_hashes_json, sender_ts_ms)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (session_id, chat_jid, poll_msg_id, voter_jid) DO UPDATE SET
			selected_hashes_json = excluded.selected_hashes_json,
			sender_ts_ms = excluded.sender_ts_ms
		WHERE chat_store_poll_votes.sender_ts_ms <= excluded.sender_ts_ms`),
		sessionID, chatJID, pollMsgID, voter, string(rawJSON), senderTsMs,
	)
	return err
}

// StoreGetPoll fetches stored poll creation metadata across chatKeys.
func (d *DB) StoreGetPoll(ctx context.Context, sessionID string, chatKeys []string, msgID string) (*StorePollRow, error) {
	if len(chatKeys) == 0 {
		return nil, nil
	}
	args := make([]any, 0, 2+len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, msgID)
	q := fmt.Sprintf(`SELECT chat_jid, msg_id, question, options_json, selectable_count, creator_jid, from_me, secret
		FROM chat_store_polls WHERE session_id = ? AND chat_jid IN (%s) AND msg_id = ? LIMIT 1`, inPlaceholders(len(chatKeys)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("get stored poll: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var r StorePollRow
	var optsJSON string
	var selCount int32
	var fromMeN int
	if err := rows.Scan(&r.ChatJID, &r.MsgID, &r.Question, &optsJSON, &selCount, &r.CreatorJID, &fromMeN, &r.Secret); err != nil {
		return nil, fmt.Errorf("scan stored poll: %w", err)
	}
	r.SelectableCount = uint32(max(0, selCount))
	r.FromMe = fromMeN != 0
	_ = json.Unmarshal([]byte(optsJSON), &r.Options)
	return &r, nil
}

// StoreListPollVotes returns all stored decrypted votes for pollMsgID across chatKeys.
func (d *DB) StoreListPollVotes(ctx context.Context, sessionID string, chatKeys []string, pollMsgID string) ([]StorePollVoteRow, error) {
	if len(chatKeys) == 0 {
		return nil, nil
	}
	args := make([]any, 0, 2+len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, pollMsgID)
	q := fmt.Sprintf(`SELECT voter_jid, selected_hashes_json, sender_ts_ms
		FROM chat_store_poll_votes
		WHERE session_id = ? AND chat_jid IN (%s) AND poll_msg_id = ?
		ORDER BY sender_ts_ms ASC`, inPlaceholders(len(chatKeys)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("list poll votes: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []StorePollVoteRow
	for rows.Next() {
		var r StorePollVoteRow
		var rawJSON string
		if err := rows.Scan(&r.VoterJID, &rawJSON, &r.SenderTsMs); err != nil {
			return nil, fmt.Errorf("scan poll vote: %w", err)
		}
		var b64s []string
		if err := json.Unmarshal([]byte(rawJSON), &b64s); err == nil {
			for _, s := range b64s {
				if b, err := base64.StdEncoding.DecodeString(s); err == nil {
					r.SelectedHashes = append(r.SelectedHashes, b)
				}
			}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// StoreApplyReceipt records delivery/read/played receipts or advances read_boundary_ms for ReadSelf.
func (d *DB) StoreApplyReceipt(ctx context.Context, sessionID string, ev *model.StoreReceiptEvent) (StoreChangeResult, error) {
	var changes StoreChangeResult
	if ev == nil || len(ev.MessageIDs) == 0 {
		return changes, nil
	}
	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return changes, err
	}
	defer func() { _ = tx.Rollback() }()

	if ev.ReadSelf {
		if err := d.ensureChatTx(ctx, tx, sessionID, ev.ChatJID); err != nil {
			return changes, err
		}
		args := make([]any, 0, 2+len(ev.MessageIDs))
		args = append(args, sessionID, ev.ChatJID)
		for _, id := range ev.MessageIDs {
			args = append(args, id)
		}
		var maxTs sql.NullInt64
		q := fmt.Sprintf(`SELECT MAX(timestamp_ms) FROM messages WHERE session_id = ? AND chat_jid = ? AND message_id IN (%s)`, inPlaceholders(len(ev.MessageIDs)))
		_ = tx.QueryRowContext(ctx, d.Rebind(q), args...).Scan(&maxTs)
		boundaryMs := ev.TimestampMs
		if maxTs.Valid && maxTs.Int64 > 0 {
			boundaryMs = maxTs.Int64
		}
		if _, err := tx.ExecContext(ctx,
			d.Rebind(`UPDATE chat_meta SET read_boundary_ms = CASE WHEN read_boundary_ms < ? THEN ? ELSE read_boundary_ms END,
				unread_count = (SELECT COUNT(1) FROM messages m WHERE m.session_id = ? AND m.chat_jid = ? AND m.direction = 'in' AND m.timestamp_ms > ?)
				WHERE session_id = ? AND chat_jid = ? AND unread_count >= 0`),
			boundaryMs, boundaryMs, sessionID, ev.ChatJID, boundaryMs, sessionID, ev.ChatJID,
		); err != nil {
			return changes, err
		}
		changes.Chats = true
		if err := tx.Commit(); err != nil {
			return changes, err
		}
		return changes, nil
	}

	user := nonADJID(ev.SenderJID)
	statusVal := int32(ev.Status)
	for _, msgID := range ev.MessageIDs {
		if _, err := tx.ExecContext(ctx,
			d.Rebind(`UPDATE messages SET status = ? WHERE session_id = ? AND chat_jid = ? AND message_id = ? AND direction = 'out' AND status < ?`),
			statusVal, sessionID, ev.ChatJID, msgID, statusVal,
		); err != nil {
			return changes, err
		}
		var exists int
		if err := tx.QueryRowContext(ctx,
			d.Rebind(`SELECT COUNT(1) FROM messages WHERE session_id = ? AND chat_jid = ? AND message_id = ? AND direction = 'out'`),
			sessionID, ev.ChatJID, msgID,
		).Scan(&exists); err == nil && exists > 0 {
			if _, err := tx.ExecContext(ctx,
				d.Rebind(`INSERT INTO message_receipts (session_id, chat_jid, msg_id, user_jid, receipt_type, ts_ms)
					VALUES (?, ?, ?, ?, ?, ?)
					ON CONFLICT (session_id, chat_jid, msg_id, user_jid, receipt_type) DO UPDATE SET
						ts_ms = excluded.ts_ms WHERE message_receipts.ts_ms > excluded.ts_ms`),
				sessionID, ev.ChatJID, msgID, user, statusVal, ev.TimestampMs,
			); err != nil {
				return changes, err
			}
		}
	}
	changes.MessageChats = append(changes.MessageChats, ev.ChatJID)
	if err := tx.Commit(); err != nil {
		return changes, err
	}
	return changes, nil
}

// StoreApplyUndecryptable inserts a placeholder row when a message cannot be decrypted yet.
func (d *DB) StoreApplyUndecryptable(ctx context.Context, sessionID string, ev *model.StoreUndecryptableEvent) (StoreChangeResult, error) {
	var changes StoreChangeResult
	if ev == nil || ev.MessageID == "" {
		return changes, nil
	}
	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return changes, err
	}
	defer func() { _ = tx.Rollback() }()
	dir := "in"
	if ev.FromMe {
		dir = "out"
	}
	rec := MessageRecord{
		MessageID:    ev.MessageID,
		SessionID:    sessionID,
		ChatJID:      ev.ChatJID,
		SenderJID:    ev.SenderJID,
		Direction:    dir,
		MsgType:      ev.Kind,
		MsgTimestamp: time.UnixMilli(ev.TimestampMs).UTC(),
	}
	inserted, _, err := d.insertStoreMessageTx(ctx, tx, rec, ev.TimestampMs, nil, int32(model.MessageStatusDelivered), false, false)
	if err != nil {
		return changes, err
	}
	if inserted {
		unreadDelta := int32(0)
		if !ev.FromMe {
			unreadDelta = 1
		}
		kind := ev.Kind
		if err := d.bumpChatTx(ctx, tx, sessionID, ev.ChatJID, ev.MessageID, ev.TimestampMs, nil, &kind, unreadDelta); err != nil {
			return changes, err
		}
		changes.Chats = true
	}
	changes.MessageChats = append(changes.MessageChats, ev.ChatJID)
	if err := tx.Commit(); err != nil {
		return changes, err
	}
	return changes, nil
}

// StoreApplyGroupNotice inserts a system notice row for a group metadata change.
func (d *DB) StoreApplyGroupNotice(ctx context.Context, sessionID string, ev *model.StoreGroupNoticeEvent) (StoreChangeResult, error) {
	var changes StoreChangeResult
	if ev == nil || ev.MessageID == "" {
		return changes, nil
	}
	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return changes, err
	}
	defer func() { _ = tx.Rollback() }()
	txt := ev.Text
	rec := MessageRecord{
		MessageID:    ev.MessageID,
		SessionID:    sessionID,
		ChatJID:      ev.ChatJID,
		SenderJID:    ev.SenderJID,
		Direction:    "in",
		MsgType:      "system",
		Body:         &txt,
		MsgTimestamp: time.UnixMilli(ev.TimestampMs).UTC(),
	}
	inserted, _, err := d.insertStoreMessageTx(ctx, tx, rec, ev.TimestampMs, nil, int32(model.MessageStatusServerAck), false, false)
	if err != nil {
		return changes, err
	}
	if inserted {
		changes.MessageChats = append(changes.MessageChats, ev.ChatJID)
	}
	if err := tx.Commit(); err != nil {
		return changes, err
	}
	return changes, nil
}

// StoreUpsertContact updates contact push_name, business_name, full_name, or first_name.
func (d *DB) StoreUpsertContact(ctx context.Context, sessionID string, ev *model.StoreContactEvent) error {
	if ev == nil || ev.JID == "" {
		return nil
	}
	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if ev.PushName != nil && *ev.PushName != "" {
		if err := d.upsertContactPushTx(ctx, tx, sessionID, ev.JID, ev.AltJID, *ev.PushName); err != nil {
			return err
		}
	}
	if ev.BusinessName != nil && *ev.BusinessName != "" {
		if err := d.upsertContactBizTx(ctx, tx, sessionID, ev.JID, *ev.BusinessName); err != nil {
			return err
		}
	}
	if ev.FullName != nil || ev.FirstName != nil {
		if err := d.upsertContactNamesTx(ctx, tx, sessionID, ev.JID, ev.FullName, ev.FirstName); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StoreApplyHistorySync persists a HistorySync batch inside a single transaction.
func (d *DB) StoreApplyHistorySync(ctx context.Context, sessionID string, hs *model.StoreHistorySyncEvent) (StoreChangeResult, error) {
	var changes StoreChangeResult
	if hs == nil {
		return changes, nil
	}
	tx, err := d.beginStoreTx(ctx)
	if err != nil {
		return changes, err
	}
	defer func() { _ = tx.Rollback() }()

	for _, pn := range hs.PushNames {
		if pn.PushName != nil && *pn.PushName != "" {
			if err := d.upsertContactPushTx(ctx, tx, sessionID, pn.JID, pn.AltJID, *pn.PushName); err != nil {
				return changes, err
			}
			changes.Contacts = true
		}
	}

	touchedChats := make(map[string]struct{})
	for _, conv := range hs.Conversations {
		arch := 0
		if conv.Archived {
			arch = 1
		}
		var eph *int32
		if conv.EphemeralExpiration != nil {
			v := int32(*conv.EphemeralExpiration)
			eph = &v
		}
		_, err := tx.ExecContext(ctx, d.Rebind(`INSERT INTO chat_meta
			(session_id, chat_jid, name, last_message_ts_ms, unread_count, pinned_at_ms, muted_until_ms, archived, ephemeral_expiration)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (session_id, chat_jid) DO UPDATE SET
				name = COALESCE(excluded.name, chat_meta.name),
				last_message_ts_ms = CASE WHEN chat_meta.last_message_ts_ms < excluded.last_message_ts_ms THEN excluded.last_message_ts_ms ELSE chat_meta.last_message_ts_ms END`),
			sessionID, conv.ChatJID, conv.Name, conv.LastMessageTsMs, conv.UnreadCount,
			conv.PinnedAtMs, conv.MutedUntilMs, arch, eph,
		)
		if err != nil {
			return changes, err
		}

		for _, m := range conv.Messages {
			if !m.FromMe && m.PushName != "" && m.SenderJID != "" {
				if err := d.upsertContactPushTx(ctx, tx, sessionID, m.SenderJID, m.SenderAltJID, m.PushName); err != nil {
					return changes, err
				}
				changes.Contacts = true
			}
			switch m.Op {
			case model.StoreOpStore:
				dir := "in"
				if m.FromMe {
					dir = "out"
				}
				rec := MessageRecord{
					MessageID:    m.MessageID,
					SessionID:    sessionID,
					ChatJID:      conv.ChatJID,
					SenderJID:    m.SenderJID,
					Direction:    dir,
					MsgType:      m.Kind,
					Body:         m.Text,
					MsgTimestamp: time.UnixMilli(m.TimestampMs).UTC(),
				}
				if _, _, err := d.insertStoreMessageTx(ctx, tx, rec, m.TimestampMs, m.ProtoBytes, int32(m.Status), m.Starred, false); err != nil {
					return changes, err
				}
				if m.PollCreation != nil {
					if err := d.savePollTx(ctx, tx, sessionID, conv.ChatJID, m.MessageID, m.PollCreation, m.SenderJID, m.FromMe); err != nil {
						return changes, err
					}
				}
				if m.PollVote != nil {
					if err := d.savePollVoteTx(ctx, tx, sessionID, conv.ChatJID, m.PollVote.PollMsgID, m.PollVote.VoterJID, m.PollVote.SelectedHashes, m.PollVote.SenderTsMs); err != nil {
						return changes, err
					}
				}
			case model.StoreOpReact:
				if err := d.upsertReactionTx(ctx, tx, sessionID, conv.ChatJID, m.TargetID, m.SenderJID, m.ReactionEmoji, m.TimestampMs); err != nil {
					return changes, err
				}
			case model.StoreOpEdit:
				if _, err := d.applyEditTx(ctx, tx, sessionID, conv.ChatJID, m.TargetID, m.SenderJID, m.FromMe, m.Kind, m.Text, m.ProtoBytes, m.TimestampMs); err != nil {
					return changes, err
				}
			case model.StoreOpRevoke:
				sender := m.SenderJID
				if m.TargetParticipant != nil && *m.TargetParticipant != "" {
					sender = nonADJID(*m.TargetParticipant)
				}
				if _, err := d.applyRevokeTx(ctx, tx, sessionID, conv.ChatJID, m.TargetID, sender, m.TargetFromMe, m.TimestampMs); err != nil {
					return changes, err
				}
			}
		}

		for _, r := range conv.ExtraReactions {
			if err := d.upsertReactionTx(ctx, tx, sessionID, conv.ChatJID, r.MsgID, r.SenderJID, r.Emoji, r.TimestampMs); err != nil {
				return changes, err
			}
		}

		if err := d.recomputeChatPreviewTx(ctx, tx, sessionID, conv.ChatJID); err != nil {
			return changes, err
		}
		changes.Chats = true
		touchedChats[conv.ChatJID] = struct{}{}
	}
	for ch := range touchedChats {
		changes.MessageChats = append(changes.MessageChats, ch)
	}
	if err := tx.Commit(); err != nil {
		return changes, err
	}
	return changes, nil
}

type sqlTxWrapper struct {
	exec    func(context.Context, string, ...any) (sql.Result, error)
	query   func(context.Context, string, ...any) (*sql.Rows, error)
	queryRw func(context.Context, string, ...any) *sql.Row
	commit  func() error
	rollbk  func() error
}

func (d *DB) beginStoreTx(ctx context.Context) (*sqlTxWrapper, error) {
	tx, err := d.DB.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	return &sqlTxWrapper{
		exec:    tx.ExecContext,
		query:   tx.QueryContext,
		queryRw: tx.QueryRowContext,
		commit:  tx.Commit,
		rollbk:  tx.Rollback,
	}, nil
}

func (t *sqlTxWrapper) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	return t.exec(ctx, q, args...)
}
func (t *sqlTxWrapper) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	return t.query(ctx, q, args...)
}
func (t *sqlTxWrapper) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	return t.queryRw(ctx, q, args...)
}
func (t *sqlTxWrapper) Commit() error   { return t.commit() }
func (t *sqlTxWrapper) Rollback() error { return t.rollbk() }

func (d *DB) upsertContactPushTx(ctx context.Context, tx *sqlTxWrapper, sessionID, rawJID, altJID, pushName string) error {
	key := nonADJID(rawJID)
	var lidPtr *string
	if strings.HasSuffix(key, "@lid") {
		lidPtr = &key
	} else if altJID != "" && strings.HasSuffix(altJID, "@lid") {
		a := nonADJID(altJID)
		lidPtr = &a
	}
	_, err := tx.ExecContext(ctx, d.Rebind(`INSERT INTO contacts (session_id, jid, lid_jid, push_name, source, updated_at)
		VALUES (?, ?, ?, ?, 'chatstore', ?)
		ON CONFLICT (session_id, jid) DO UPDATE SET
			push_name = excluded.push_name,
			lid_jid = COALESCE(excluded.lid_jid, contacts.lid_jid),
			updated_at = excluded.updated_at`),
		sessionID, key, lidPtr, pushName, d.formatTimestampParam(time.Now().UTC().UnixMilli()),
	)
	return err
}

func (d *DB) upsertContactBizTx(ctx context.Context, tx *sqlTxWrapper, sessionID, rawJID, bizName string) error {
	key := nonADJID(rawJID)
	_, err := tx.ExecContext(ctx, d.Rebind(`INSERT INTO contacts (session_id, jid, business_name, source, updated_at)
		VALUES (?, ?, ?, 'chatstore', ?)
		ON CONFLICT (session_id, jid) DO UPDATE SET
			business_name = excluded.business_name,
			updated_at = excluded.updated_at`),
		sessionID, key, bizName, d.formatTimestampParam(time.Now().UTC().UnixMilli()),
	)
	return err
}

func (d *DB) upsertContactNamesTx(ctx context.Context, tx *sqlTxWrapper, sessionID, rawJID string, fullName, firstName *string) error {
	key := nonADJID(rawJID)
	_, err := tx.ExecContext(ctx, d.Rebind(`INSERT INTO contacts (session_id, jid, full_name, first_name, source, updated_at)
		VALUES (?, ?, ?, ?, 'chatstore', ?)
		ON CONFLICT (session_id, jid) DO UPDATE SET
			full_name = excluded.full_name,
			first_name = excluded.first_name,
			updated_at = excluded.updated_at`),
		sessionID, key, fullName, firstName, d.formatTimestampParam(time.Now().UTC().UnixMilli()),
	)
	return err
}

func (d *DB) upsertReactionTx(ctx context.Context, tx *sqlTxWrapper, sessionID, chatJID, targetID, senderJID, emoji string, tsMs int64) error {
	sender := ""
	if senderJID != "" {
		sender = nonADJID(senderJID)
	}
	_, err := tx.ExecContext(ctx, d.Rebind(`INSERT INTO message_reactions (session_id, chat_jid, msg_id, sender_jid, emoji, ts_ms)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (session_id, chat_jid, msg_id, sender_jid) DO UPDATE SET
			emoji = excluded.emoji,
			ts_ms = excluded.ts_ms
		WHERE message_reactions.ts_ms <= excluded.ts_ms`),
		sessionID, chatJID, targetID, sender, emoji, tsMs,
	)
	return err
}

func (d *DB) syncSQLiteFTSTx(ctx context.Context, tx *sqlTxWrapper, sessionID, msgID string, body *string) {
	if d.Dialect == DialectPostgres {
		return
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM messages_fts WHERE session_id = ? AND message_id = ?`, sessionID, msgID)
	if body != nil && *body != "" {
		_, _ = tx.ExecContext(ctx, `INSERT INTO messages_fts (body, session_id, message_id) VALUES (?, ?, ?)`, *body, sessionID, msgID)
	}
}

func (d *DB) insertStoreMessageTx(
	ctx context.Context,
	tx *sqlTxWrapper,
	m MessageRecord,
	tsMs int64,
	protoBytes []byte,
	status int32,
	starred bool,
	overwrite bool,
) (inserted bool, refreshed bool, err error) {
	tsParam := d.formatTimestampParam(m.MsgTimestamp.UTC().UnixMilli())
	var res sql.Result
	if d.Dialect == DialectPostgres {
		res, err = tx.ExecContext(ctx, `INSERT INTO messages (
			message_id, session_id, chat_jid, sender_jid, direction, msg_type, body, msg_timestamp,
			media_key, file_sha256, file_enc_sha256, direct_path, file_length, media_type, mimetype,
			quoted_message_id, quoted_sender_jid, timestamp_ms, proto, status
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20)
		ON CONFLICT (session_id, message_id) DO NOTHING`,
			m.MessageID, m.SessionID, m.ChatJID, m.SenderJID, m.Direction, m.MsgType, m.Body, tsParam,
			m.MediaKey, m.FileSHA256, m.FileEncSHA256, m.DirectPath, m.FileLength, m.MediaType, m.Mimetype,
			m.QuotedMessageID, m.QuotedSenderJID, tsMs, protoBytes, status,
		)
	} else {
		res, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO messages (
			message_id, session_id, chat_jid, sender_jid, direction, msg_type, body, msg_timestamp, created_at,
			media_key, file_sha256, file_enc_sha256, direct_path, file_length, media_type, mimetype,
			quoted_message_id, quoted_sender_jid, timestamp_ms, proto, status
		) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			m.MessageID, m.SessionID, m.ChatJID, m.SenderJID, m.Direction, m.MsgType, m.Body, tsParam, nowUTC(),
			m.MediaKey, m.FileSHA256, m.FileEncSHA256, m.DirectPath, m.FileLength, m.MediaType, m.Mimetype,
			m.QuotedMessageID, m.QuotedSenderJID, tsMs, protoBytes, status,
		)
	}
	if err != nil {
		return false, false, fmt.Errorf("insert store message: %w", err)
	}
	aff, _ := res.RowsAffected()
	if aff > 0 {
		d.syncSQLiteFTSTx(ctx, tx, m.SessionID, m.MessageID, m.Body)
		if starred {
			_, _ = tx.ExecContext(ctx, d.Rebind(`INSERT INTO message_stars (session_id, chat_jid, message_id) VALUES (?, ?, ?) ON CONFLICT (session_id, chat_jid, message_id) DO NOTHING`), m.SessionID, m.ChatJID, m.MessageID)
		}
		return true, false, nil
	}
	if overwrite {
		upd, err := tx.ExecContext(ctx, d.Rebind(`UPDATE messages SET
			msg_type = ?, body = ?, proto = ?, timestamp_ms = CASE WHEN timestamp_ms = 0 THEN ? ELSE timestamp_ms END
			WHERE session_id = ? AND chat_jid = ? AND message_id = ? AND revoked = 0 AND sender_jid = ? AND edited_at_ms IS NULL`),
			m.MsgType, m.Body, protoBytes, tsMs, m.SessionID, m.ChatJID, m.MessageID, m.SenderJID,
		)
		if err != nil {
			return false, false, fmt.Errorf("refresh store message: %w", err)
		}
		if rAff, _ := upd.RowsAffected(); rAff > 0 {
			d.syncSQLiteFTSTx(ctx, tx, m.SessionID, m.MessageID, m.Body)
			return false, true, nil
		}
	}
	return false, false, nil
}

func (d *DB) applyEditTx(
	ctx context.Context,
	tx *sqlTxWrapper,
	sessionID, chatJID, targetID, senderJID string,
	fromMe bool,
	newKind string,
	newText *string,
	newProto []byte,
	tsMs int64,
) (bool, error) {
	res, err := tx.ExecContext(ctx, d.Rebind(`UPDATE messages SET
		body = ?, msg_type = ?, proto = ?, edited_at_ms = ?
		WHERE session_id = ? AND chat_jid = ? AND message_id = ? AND revoked = 0 AND (edited_at_ms IS NULL OR edited_at_ms <= ?)`),
		newText, newKind, newProto, tsMs, sessionID, chatJID, targetID, tsMs,
	)
	if err != nil {
		return false, err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		dir := "in"
		status := int32(model.MessageStatusDelivered)
		if fromMe {
			dir = "out"
			status = int32(model.MessageStatusServerAck)
		}
		rec := MessageRecord{
			MessageID:    targetID,
			SessionID:    sessionID,
			ChatJID:      chatJID,
			SenderJID:    senderJID,
			Direction:    dir,
			MsgType:      newKind,
			Body:         newText,
			MsgTimestamp: time.UnixMilli(tsMs).UTC(),
		}
		inserted, _, err := d.insertStoreMessageTx(ctx, tx, rec, tsMs, newProto, status, false, false)
		if err != nil {
			return false, err
		}
		if inserted {
			_, _ = tx.ExecContext(ctx, d.Rebind(`UPDATE messages SET edited_at_ms = ? WHERE session_id = ? AND chat_jid = ? AND message_id = ?`), tsMs, sessionID, chatJID, targetID)
			unreadDelta := int32(0)
			if !fromMe {
				unreadDelta = 1
			}
			if err := d.bumpChatTx(ctx, tx, sessionID, chatJID, targetID, tsMs, newText, &newKind, unreadDelta); err != nil {
				return false, err
			}
			return true, nil
		}
		return false, nil
	}
	d.syncSQLiteFTSTx(ctx, tx, sessionID, targetID, newText)
	return d.refreshPreviewIfLatestTx(ctx, tx, sessionID, chatJID, targetID, newText, &newKind)
}

func (d *DB) applyRevokeTx(
	ctx context.Context,
	tx *sqlTxWrapper,
	sessionID, chatJID, targetID, senderJID string,
	targetFromMe bool,
	tsMs int64,
) (bool, error) {
	res, err := tx.ExecContext(ctx, d.Rebind(`UPDATE messages SET
		revoked = 1, body = NULL, proto = NULL
		WHERE session_id = ? AND chat_jid = ? AND message_id = ?`),
		sessionID, chatJID, targetID,
	)
	if err != nil {
		return false, err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		dir := "in"
		if targetFromMe {
			dir = "out"
		}
		rec := MessageRecord{
			MessageID:    targetID,
			SessionID:    sessionID,
			ChatJID:      chatJID,
			SenderJID:    senderJID,
			Direction:    dir,
			MsgType:      "unknown",
			MsgTimestamp: time.UnixMilli(tsMs).UTC(),
		}
		inserted, _, err := d.insertStoreMessageTx(ctx, tx, rec, tsMs, nil, int32(model.MessageStatusPending), false, false)
		if err != nil {
			return false, err
		}
		if inserted {
			_, _ = tx.ExecContext(ctx, d.Rebind(`UPDATE messages SET revoked = 1 WHERE session_id = ? AND chat_jid = ? AND message_id = ?`), sessionID, chatJID, targetID)
			unreadDelta := int32(0)
			if !targetFromMe {
				unreadDelta = 1
			}
			if err := d.bumpChatTx(ctx, tx, sessionID, chatJID, targetID, tsMs, nil, nil, unreadDelta); err != nil {
				return false, err
			}
			return true, nil
		}
		return false, nil
	}
	d.syncSQLiteFTSTx(ctx, tx, sessionID, targetID, nil)
	return d.refreshPreviewIfLatestTx(ctx, tx, sessionID, chatJID, targetID, nil, nil)
}

func (d *DB) ensureChatTx(ctx context.Context, tx *sqlTxWrapper, sessionID, chatJID string) error {
	_, err := tx.ExecContext(ctx, d.Rebind(`INSERT INTO chat_meta (session_id, chat_jid) VALUES (?, ?) ON CONFLICT (session_id, chat_jid) DO NOTHING`), sessionID, chatJID)
	return err
}

func (d *DB) bumpChatTx(ctx context.Context, tx *sqlTxWrapper, sessionID, chatJID, msgID string, tsMs int64, preview, kind *string, unreadDelta int32) error {
	if err := d.ensureChatTx(ctx, tx, sessionID, chatJID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, d.Rebind(`UPDATE chat_meta SET last_message_ts_ms = ? WHERE session_id = ? AND chat_jid = ? AND last_message_ts_ms <= ?`), tsMs, sessionID, chatJID, tsMs); err != nil {
		return err
	}
	if _, err := d.refreshPreviewIfLatestTx(ctx, tx, sessionID, chatJID, msgID, preview, kind); err != nil {
		return err
	}
	if unreadDelta != 0 {
		var boundary sql.NullInt64
		_ = tx.QueryRowContext(ctx, d.Rebind(`SELECT read_boundary_ms FROM chat_meta WHERE session_id = ? AND chat_jid = ?`), sessionID, chatJID).Scan(&boundary)
		if !boundary.Valid || tsMs > boundary.Int64 {
			if _, err := tx.ExecContext(ctx, d.Rebind(`UPDATE chat_meta SET unread_count = unread_count + ? WHERE session_id = ? AND chat_jid = ? AND unread_count >= 0`), unreadDelta, sessionID, chatJID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *DB) refreshPreviewIfLatestTx(ctx context.Context, tx *sqlTxWrapper, sessionID, chatJID, msgID string, preview, kind *string) (bool, error) {
	var newestID string
	err := tx.QueryRowContext(ctx, d.Rebind(`SELECT message_id FROM messages WHERE session_id = ? AND chat_jid = ? ORDER BY timestamp_ms DESC, id DESC LIMIT 1`), sessionID, chatJID).Scan(&newestID)
	if err != nil || newestID != msgID {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, d.Rebind(`UPDATE chat_meta SET last_message_preview = ?, last_message_kind = ? WHERE session_id = ? AND chat_jid = ?`), preview, kind, sessionID, chatJID)
	return err == nil, err
}

func (d *DB) recomputeChatPreviewTx(ctx context.Context, tx *sqlTxWrapper, sessionID, chatJID string) error {
	var body, kind sql.NullString
	var revoked int
	err := tx.QueryRowContext(ctx, d.Rebind(`SELECT body, msg_type, revoked FROM messages WHERE session_id = ? AND chat_jid = ? ORDER BY timestamp_ms DESC, id DESC LIMIT 1`), sessionID, chatJID).Scan(&body, &kind, &revoked)
	var p, k *string
	if err == nil && revoked == 0 {
		if body.Valid {
			p = &body.String
		}
		if kind.Valid {
			k = &kind.String
		}
	}
	_, err = tx.ExecContext(ctx, d.Rebind(`UPDATE chat_meta SET last_message_preview = ?, last_message_kind = ? WHERE session_id = ? AND chat_jid = ?`), p, k, sessionID, chatJID)
	return err
}

func scanWireChat(rows *sql.Rows) (model.WireChat, error) {
	var c model.WireChat
	var name, preview, kind sql.NullString
	var lastTsMs, unread, archivedN int64
	var pinnedAtMs, pinnedAtSec, mutedUntilMs, mutedUntilSec, eph sql.NullInt64
	err := rows.Scan(
		&c.JID, &name, &lastTsMs, &preview, &kind, &unread,
		&pinnedAtMs, &pinnedAtSec, &mutedUntilMs, &mutedUntilSec, &archivedN, &eph,
	)
	if err != nil {
		return c, err
	}
	if name.Valid {
		c.Name = &name.String
	}
	if lastTsMs > 0 {
		c.LastMessageAtMs = &lastTsMs
	}
	if preview.Valid {
		c.LastMessagePreview = &preview.String
	}
	if kind.Valid {
		c.LastMessageKind = &kind.String
	}
	c.UnreadCount = int32(unread)
	if pinnedAtMs.Valid {
		c.PinnedAtMs = &pinnedAtMs.Int64
	} else if pinnedAtSec.Valid && pinnedAtSec.Int64 > 0 {
		v := pinnedAtSec.Int64 * 1000
		c.PinnedAtMs = &v
	}
	if mutedUntilMs.Valid {
		c.MutedUntilMs = &mutedUntilMs.Int64
	} else if mutedUntilSec.Valid {
		if mutedUntilSec.Int64 < 0 {
			v := int64(math.MaxInt64)
			c.MutedUntilMs = &v
		} else if mutedUntilSec.Int64 > 0 {
			v := mutedUntilSec.Int64 * 1000
			c.MutedUntilMs = &v
		}
	}
	c.Archived = archivedN != 0
	if eph.Valid && eph.Int64 >= 0 {
		v := uint32(eph.Int64)
		c.EphemeralExpiration = &v
	}
	return c, nil
}

// StoreListChats lists chats for sessionID ordered by pinned_at_ms DESC, last_message_ts_ms DESC, jid DESC.
func (d *DB) StoreListChats(ctx context.Context, sessionID string, includeArchived bool, limit int64) ([]model.WireChat, error) {
	if limit <= 0 {
		return []model.WireChat{}, nil
	}
	archClause := ""
	if !includeArchived {
		archClause = "AND COALESCE(cm.archived, 0) = 0"
	}
	q := fmt.Sprintf(`SELECT
			j.jid,
			cm.name,
			CASE
				WHEN COALESCE(cm.last_message_ts_ms, 0) > 0 THEN cm.last_message_ts_ms
				ELSE COALESCE(lm.ts_ms, 0)
			END AS eff_ts_ms,
			COALESCE(cm.last_message_preview, lm.body),
			COALESCE(cm.last_message_kind, lm.msg_type),
			COALESCE(cm.unread_count, 0),
			cm.pinned_at_ms,
			cm.pinned_at,
			cm.muted_until_ms,
			cm.muted_until,
			COALESCE(cm.archived, 0),
			cm.ephemeral_expiration
		FROM (
			SELECT chat_jid AS jid FROM chat_meta WHERE session_id = ?
			UNION
			SELECT chat_jid AS jid FROM messages WHERE session_id = ?
		) j
		LEFT JOIN chat_meta cm ON cm.session_id = ? AND cm.chat_jid = j.jid
		LEFT JOIN (
			SELECT m.chat_jid, m.body, m.msg_type, m.timestamp_ms AS ts_ms
			FROM messages m
			WHERE m.session_id = ? AND m.id = (
				SELECT m2.id FROM messages m2 WHERE m2.session_id = m.session_id AND m2.chat_jid = m.chat_jid
				ORDER BY m2.timestamp_ms DESC, m2.id DESC LIMIT 1
			)
		) lm ON lm.chat_jid = j.jid
		WHERE 1=1 %s
		ORDER BY
			(CASE WHEN COALESCE(cm.pinned_at_ms, cm.pinned_at) IS NULL THEN 0 ELSE 1 END) DESC,
			COALESCE(cm.pinned_at_ms, cm.pinned_at * 1000) DESC,
			eff_ts_ms DESC,
			j.jid DESC
		LIMIT ?`, archClause)
	rows, err := d.QueryContext(ctx, d.Rebind(q), sessionID, sessionID, sessionID, sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("store list chats: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireChat, 0)
	for rows.Next() {
		c, err := scanWireChat(rows)
		if err != nil {
			return nil, fmt.Errorf("scan store chat: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// StoreGetChat returns one chat matching chatKeys or nil when absent.
func (d *DB) StoreGetChat(ctx context.Context, sessionID string, chatKeys []string) (*model.WireChat, error) {
	if len(chatKeys) == 0 {
		return nil, nil
	}
	ph := inPlaceholders(len(chatKeys))
	args := make([]any, 0, 4+2*len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, sessionID, sessionID)

	q := fmt.Sprintf(`SELECT
			j.jid,
			cm.name,
			CASE
				WHEN COALESCE(cm.last_message_ts_ms, 0) > 0 THEN cm.last_message_ts_ms
				ELSE COALESCE(lm.ts_ms, 0)
			END AS eff_ts_ms,
			COALESCE(cm.last_message_preview, lm.body),
			COALESCE(cm.last_message_kind, lm.msg_type),
			COALESCE(cm.unread_count, 0),
			cm.pinned_at_ms,
			cm.pinned_at,
			cm.muted_until_ms,
			cm.muted_until,
			COALESCE(cm.archived, 0),
			cm.ephemeral_expiration
		FROM (
			SELECT chat_jid AS jid FROM chat_meta WHERE session_id = ? AND chat_jid IN (%s)
			UNION
			SELECT chat_jid AS jid FROM messages WHERE session_id = ? AND chat_jid IN (%s)
		) j
		LEFT JOIN chat_meta cm ON cm.session_id = ? AND cm.chat_jid = j.jid
		LEFT JOIN (
			SELECT m.chat_jid, m.body, m.msg_type, m.timestamp_ms AS ts_ms
			FROM messages m
			WHERE m.session_id = ? AND m.id = (
				SELECT m2.id FROM messages m2 WHERE m2.session_id = m.session_id AND m2.chat_jid = m.chat_jid
				ORDER BY m2.timestamp_ms DESC, m2.id DESC LIMIT 1
			)
		) lm ON lm.chat_jid = j.jid
		ORDER BY eff_ts_ms DESC, j.jid DESC
		LIMIT 1`, ph, ph)
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("store get chat: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	c, err := scanWireChat(rows)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (d *DB) messageSelectCols() string {
	return fmt.Sprintf(`m.chat_jid, m.message_id, m.sender_jid, m.direction, m.timestamp_ms, %s,
		m.msg_type, m.body, m.proto, m.status,
		(CASE WHEN ms.message_id IS NOT NULL THEN 1 ELSE 0 END) AS starred,
		m.edited_at_ms, m.revoked, m.id`, d.tsExpr("m"))
}

func scanWireMessage(rows *sql.Rows) (model.WireMessage, error) {
	var m model.WireMessage
	var dir, tsStr string
	var tsMs int64
	var body sql.NullString
	var protoBytes []byte
	var starredN, revokedN int
	var editedAtMs sql.NullInt64
	err := rows.Scan(
		&m.ChatJID, &m.ID, &m.SenderJID, &dir, &tsMs, &tsStr,
		&m.Kind, &body, &protoBytes, &m.Status, &starredN, &editedAtMs, &revokedN, &m.Seq,
	)
	if err != nil {
		return m, err
	}
	m.FromMe = dir == "out"
	if tsMs > 0 {
		m.TimestampMs = tsMs
	} else {
		m.TimestampMs = parseTS(tsStr) * 1000
	}
	if body.Valid {
		m.Text = &body.String
	}
	if len(protoBytes) > 0 {
		b64 := base64.StdEncoding.EncodeToString(protoBytes)
		m.Proto = &b64
	}
	m.Starred = starredN != 0
	if editedAtMs.Valid {
		m.EditedAtMs = &editedAtMs.Int64
	}
	m.Revoked = revokedN != 0
	return m, nil
}

// StoreMessageRawRow holds a message row plus its raw protobuf bytes (for poll scan fallback).
type StoreMessageRawRow struct {
	Wire       model.WireMessage
	ProtoBytes []byte
}

// StoreListMessages returns a keyset-paginated page of messages for chatKeys, newest first.
func (d *DB) StoreListMessages(ctx context.Context, sessionID string, chatKeys []string, beforeMs, beforeSeq *int64, limit int64) ([]model.WireMessage, error) {
	if limit <= 0 || len(chatKeys) == 0 {
		return []model.WireMessage{}, nil
	}
	args := make([]any, 0, 4+len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	cursorSQL := ""
	if beforeMs != nil && beforeSeq != nil {
		cursorSQL = " AND (m.timestamp_ms < ? OR (m.timestamp_ms = ? AND m.id < ?))"
		args = append(args, *beforeMs, *beforeMs, *beforeSeq)
	}
	args = append(args, limit)
	q := fmt.Sprintf(`SELECT %s
		FROM messages m
		LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
		WHERE m.session_id = ? AND m.chat_jid IN (%s)%s
		ORDER BY m.timestamp_ms DESC, m.id DESC
		LIMIT ?`, d.messageSelectCols(), inPlaceholders(len(chatKeys)), cursorSQL)
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("store list messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireMessage, 0)
	for rows.Next() {
		m, err := scanWireMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("scan store message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// StoreListChatRawMessages returns messages with raw proto bytes (used by polls aggregation).
func (d *DB) StoreListChatRawMessages(ctx context.Context, sessionID string, chatKeys []string, limit int64) ([]StoreMessageRawRow, error) {
	if limit <= 0 || len(chatKeys) == 0 {
		return nil, nil
	}
	args := make([]any, 0, 2+len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, limit)
	q := fmt.Sprintf(`SELECT %s
		FROM messages m
		LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
		WHERE m.session_id = ? AND m.chat_jid IN (%s)
		ORDER BY m.timestamp_ms DESC, m.id DESC
		LIMIT ?`, d.messageSelectCols(), inPlaceholders(len(chatKeys)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []StoreMessageRawRow
	for rows.Next() {
		m, err := scanWireMessage(rows)
		if err != nil {
			return nil, err
		}
		var raw []byte
		if m.Proto != nil {
			raw, _ = base64.StdEncoding.DecodeString(*m.Proto)
		}
		out = append(out, StoreMessageRawRow{Wire: m, ProtoBytes: raw})
	}
	return out, rows.Err()
}

// StoreGetMessage returns one message by chatKeys + messageID, or nil when absent.
func (d *DB) StoreGetMessage(ctx context.Context, sessionID string, chatKeys []string, msgID string) (*model.WireMessage, []byte, error) {
	if len(chatKeys) == 0 {
		return nil, nil, nil
	}
	args := make([]any, 0, 2+len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, msgID)
	q := fmt.Sprintf(`SELECT %s
		FROM messages m
		LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
		WHERE m.session_id = ? AND m.chat_jid IN (%s) AND m.message_id = ?
		LIMIT 1`, d.messageSelectCols(), inPlaceholders(len(chatKeys)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, nil, fmt.Errorf("store get message: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, nil, rows.Err()
	}
	m, err := scanWireMessage(rows)
	if err != nil {
		return nil, nil, err
	}
	var raw []byte
	if m.Proto != nil {
		raw, _ = base64.StdEncoding.DecodeString(*m.Proto)
	}
	return &m, raw, nil
}

// StoreGetMessageByID returns one message by sessionID + messageID across all chats, or nil when absent.
func (d *DB) StoreGetMessageByID(ctx context.Context, sessionID, msgID string) (*model.WireMessage, []byte, error) {
	q := fmt.Sprintf(`SELECT %s
		FROM messages m
		LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
		WHERE m.session_id = ? AND m.message_id = ?
		ORDER BY m.timestamp_ms DESC
		LIMIT 1`, d.messageSelectCols())
	rows, err := d.QueryContext(ctx, d.Rebind(q), sessionID, msgID)
	if err != nil {
		return nil, nil, fmt.Errorf("store get message by id: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, nil, rows.Err()
	}
	m, err := scanWireMessage(rows)
	if err != nil {
		return nil, nil, err
	}
	var raw []byte
	if m.Proto != nil {
		raw, _ = base64.StdEncoding.DecodeString(*m.Proto)
	}
	return &m, raw, nil
}

// StoreListReactions returns non-empty reactions on one message, oldest first.
func (d *DB) StoreListReactions(ctx context.Context, sessionID string, chatKeys []string, msgID string) ([]model.WireReaction, error) {
	if len(chatKeys) == 0 {
		return []model.WireReaction{}, nil
	}
	args := make([]any, 0, 2+len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, msgID)
	q := fmt.Sprintf(`SELECT sender_jid, emoji, ts_ms
		FROM message_reactions
		WHERE session_id = ? AND chat_jid IN (%s) AND msg_id = ? AND emoji <> ''
		ORDER BY ts_ms ASC`, inPlaceholders(len(chatKeys)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("store list reactions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireReaction, 0)
	for rows.Next() {
		var r model.WireReaction
		if err := rows.Scan(&r.SenderJID, &r.Emoji, &r.TimestampMs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// StoreListReceipts returns per-user delivery/read receipts for one message, oldest first.
func (d *DB) StoreListReceipts(ctx context.Context, sessionID string, chatKeys []string, msgID string) ([]model.WireReceipt, error) {
	if len(chatKeys) == 0 {
		return []model.WireReceipt{}, nil
	}
	args := make([]any, 0, 2+len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, msgID)
	q := fmt.Sprintf(`SELECT user_jid, receipt_type, ts_ms
		FROM message_receipts
		WHERE session_id = ? AND chat_jid IN (%s) AND msg_id = ?
		ORDER BY ts_ms ASC`, inPlaceholders(len(chatKeys)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("store list receipts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireReceipt, 0)
	for rows.Next() {
		var r model.WireReceipt
		if err := rows.Scan(&r.UserJID, &r.Status, &r.TimestampMs); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// StoreMessagesOfKinds returns non-revoked messages matching kinds in one chat, newest first.
func (d *DB) StoreMessagesOfKinds(ctx context.Context, sessionID string, chatKeys, kinds []string, limit int64) ([]model.WireMessage, error) {
	if limit <= 0 || len(chatKeys) == 0 || len(kinds) == 0 {
		return []model.WireMessage{}, nil
	}
	args := make([]any, 0, 2+len(chatKeys)+len(kinds))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	for _, kind := range kinds {
		args = append(args, kind)
	}
	args = append(args, limit)
	q := fmt.Sprintf(`SELECT %s
		FROM messages m
		LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
		WHERE m.session_id = ? AND m.chat_jid IN (%s) AND m.msg_type IN (%s) AND m.revoked = 0
		ORDER BY m.timestamp_ms DESC, m.id DESC
		LIMIT ?`, d.messageSelectCols(), inPlaceholders(len(chatKeys)), inPlaceholders(len(kinds)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("store kinds: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireMessage, 0)
	for rows.Next() {
		m, err := scanWireMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// StoreRecentOfKinds returns non-revoked messages matching kinds across all chats, newest first.
func (d *DB) StoreRecentOfKinds(ctx context.Context, sessionID string, kinds []string, limit int64) ([]model.WireMessage, error) {
	if limit <= 0 || len(kinds) == 0 {
		return []model.WireMessage{}, nil
	}
	args := make([]any, 0, 2+len(kinds))
	args = append(args, sessionID)
	for _, kind := range kinds {
		args = append(args, kind)
	}
	args = append(args, limit)
	q := fmt.Sprintf(`SELECT %s
		FROM messages m
		LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
		WHERE m.session_id = ? AND m.msg_type IN (%s) AND m.revoked = 0
		ORDER BY m.timestamp_ms DESC, m.id DESC
		LIMIT ?`, d.messageSelectCols(), inPlaceholders(len(kinds)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("store recent: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireMessage, 0)
	for rows.Next() {
		m, err := scanWireMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// StoreMessagesWithLinks returns non-revoked messages containing URLs in one chat, newest first.
func (d *DB) StoreMessagesWithLinks(ctx context.Context, sessionID string, chatKeys []string, limit int64) ([]model.WireMessage, error) {
	if limit <= 0 || len(chatKeys) == 0 {
		return []model.WireMessage{}, nil
	}
	args := make([]any, 0, 2+len(chatKeys))
	args = append(args, sessionID)
	for _, k := range chatKeys {
		args = append(args, k)
	}
	args = append(args, limit)
	q := fmt.Sprintf(`SELECT %s
		FROM messages m
		LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
		WHERE m.session_id = ? AND m.chat_jid IN (%s) AND m.revoked = 0
		  AND (LOWER(m.body) LIKE '%%http://%%' OR LOWER(m.body) LIKE '%%https://%%' OR LOWER(m.body) LIKE '%%www.%%')
		ORDER BY m.timestamp_ms DESC, m.id DESC
		LIMIT ?`, d.messageSelectCols(), inPlaceholders(len(chatKeys)))
	rows, err := d.QueryContext(ctx, d.Rebind(q), args...)
	if err != nil {
		return nil, fmt.Errorf("store links: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireMessage, 0)
	for rows.Next() {
		m, err := scanWireMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// StoreStarred returns starred messages across all chats for the session, newest first.
func (d *DB) StoreStarred(ctx context.Context, sessionID string, limit int64) ([]model.WireMessage, error) {
	if limit <= 0 {
		return []model.WireMessage{}, nil
	}
	q := fmt.Sprintf(`SELECT %s
		FROM message_stars ms
		JOIN messages m ON m.session_id = ms.session_id AND m.chat_jid = ms.chat_jid AND m.message_id = ms.message_id
		WHERE ms.session_id = ?
		ORDER BY m.timestamp_ms DESC, m.id DESC
		LIMIT ?`, d.messageSelectCols())
	rows, err := d.QueryContext(ctx, d.Rebind(q), sessionID, limit)
	if err != nil {
		return nil, fmt.Errorf("store starred: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireMessage, 0)
	for rows.Next() {
		m, err := scanWireMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// BuildFTSPrefixQuery converts whitespace-separated search terms into quoted FTS5 prefix terms.
func BuildFTSPrefixQuery(input string) (query string, allMin3 bool) {
	tokens := strings.Fields(input)
	if len(tokens) == 0 {
		return "", false
	}
	allMin3 = true
	parts := make([]string, 0, len(tokens))
	for _, tok := range tokens {
		if utf8.RuneCountInString(tok) < 3 {
			allMin3 = false
		}
		escaped := strings.ReplaceAll(tok, `"`, `""`)
		parts = append(parts, `"`+escaped+`"*`)
	}
	return strings.Join(parts, " "), allMin3
}

// StoreSearchMessages performs prefix full-text search over stored messages for a session.
func (d *DB) StoreSearchMessages(ctx context.Context, sessionID, query string, chatKeys []string, limit int64) ([]model.WireMessage, error) {
	ftsQuery, ranked := BuildFTSPrefixQuery(query)
	if ftsQuery == "" {
		return nil, &model.BadRequestError{Message: "Search query 'q' must not be empty"}
	}
	if limit <= 0 {
		return []model.WireMessage{}, nil
	}

	var rows *sql.Rows
	var err error
	if d.Dialect == DialectPostgres {
		qStr := strings.TrimSpace(query)
		if len(chatKeys) > 0 {
			pgArgs := make([]any, 0, 3+len(chatKeys))
			pgArgs = append(pgArgs, sessionID)
			for _, k := range chatKeys {
				pgArgs = append(pgArgs, k)
			}
			pgArgs = append(pgArgs, qStr, limit)
			q := fmt.Sprintf(`SELECT %s
				FROM messages m
				LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
				WHERE m.session_id = ? AND m.chat_jid IN (%s) AND m.body_tsv @@ plainto_tsquery('simple', ?)
				ORDER BY m.timestamp_ms DESC, m.id DESC
				LIMIT ?`, d.messageSelectCols(), inPlaceholders(len(chatKeys)))
			rows, err = d.QueryContext(ctx, d.Rebind(q), pgArgs...)
		} else {
			q := fmt.Sprintf(`SELECT %s
				FROM messages m
				LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
				WHERE m.session_id = ? AND m.body_tsv @@ plainto_tsquery('simple', ?)
				ORDER BY m.timestamp_ms DESC, m.id DESC
				LIMIT ?`, d.messageSelectCols())
			rows, err = d.QueryContext(ctx, d.Rebind(q), sessionID, qStr, limit)
		}
	} else {
		orderExpr := "m.id DESC"
		if ranked {
			orderExpr = "messages_fts.rank"
		}
		if len(chatKeys) > 0 {
			args := make([]any, 0, 3+len(chatKeys))
			args = append(args, ftsQuery, sessionID)
			for _, k := range chatKeys {
				args = append(args, k)
			}
			args = append(args, limit)
			q := fmt.Sprintf(`SELECT %s
				FROM messages_fts
				JOIN messages m ON m.session_id = messages_fts.session_id AND m.message_id = messages_fts.message_id
				LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
				WHERE messages_fts MATCH ? AND m.session_id = ? AND m.chat_jid IN (%s)
				ORDER BY %s
				LIMIT ?`, d.messageSelectCols(), inPlaceholders(len(chatKeys)), orderExpr)
			rows, err = d.QueryContext(ctx, q, args...)
		} else {
			q := fmt.Sprintf(`SELECT %s
				FROM messages_fts
				JOIN messages m ON m.session_id = messages_fts.session_id AND m.message_id = messages_fts.message_id
				LEFT JOIN message_stars ms ON ms.session_id = m.session_id AND ms.chat_jid = m.chat_jid AND ms.message_id = m.message_id
				WHERE messages_fts MATCH ? AND m.session_id = ?
				ORDER BY %s
				LIMIT ?`, d.messageSelectCols(), orderExpr)
			rows, err = d.QueryContext(ctx, q, ftsQuery, sessionID, limit)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("store search messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireMessage, 0)
	for rows.Next() {
		m, err := scanWireMessage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func contactDisplayName(c model.WireContact) string {
	switch {
	case c.FullName != nil && *c.FullName != "":
		return *c.FullName
	case c.FirstName != nil && *c.FirstName != "":
		return *c.FirstName
	case c.PushName != nil && *c.PushName != "":
		return *c.PushName
	case c.BusinessName != nil && *c.BusinessName != "":
		return *c.BusinessName
	default:
		return ""
	}
}

// StoreListContacts returns all stored contacts for sessionID, sorted by display name.
func (d *DB) StoreListContacts(ctx context.Context, sessionID string) ([]model.WireContact, error) {
	rows, err := d.QueryContext(ctx,
		d.Rebind(`SELECT jid, push_name, full_name, first_name, business_name FROM contacts WHERE session_id = ?`),
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("store list contacts: %w", err)
	}
	defer func() { _ = rows.Close() }()
	out := make([]model.WireContact, 0)
	for rows.Next() {
		var c model.WireContact
		var pn, fn, first, biz sql.NullString
		if err := rows.Scan(&c.JID, &pn, &fn, &first, &biz); err != nil {
			return nil, err
		}
		if pn.Valid {
			c.PushName = &pn.String
		}
		if fn.Valid {
			c.FullName = &fn.String
		}
		if first.Valid {
			c.FirstName = &first.String
		}
		if biz.Valid {
			c.BusinessName = &biz.String
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(contactDisplayName(out[i])) < strings.ToLower(contactDisplayName(out[j]))
	})
	return out, nil
}

// StoreGetContact returns one stored contact by non-AD JID, or nil when absent.
func (d *DB) StoreGetContact(ctx context.Context, sessionID, jid string) (*model.WireContact, error) {
	key := nonADJID(jid)
	rows, err := d.QueryContext(ctx,
		d.Rebind(`SELECT jid, push_name, full_name, first_name, business_name FROM contacts WHERE session_id = ? AND jid = ? LIMIT 1`),
		sessionID, key,
	)
	if err != nil {
		return nil, fmt.Errorf("store get contact: %w", err)
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		return nil, rows.Err()
	}
	var c model.WireContact
	var pn, fn, first, biz sql.NullString
	if err := rows.Scan(&c.JID, &pn, &fn, &first, &biz); err != nil {
		return nil, err
	}
	if pn.Valid {
		c.PushName = &pn.String
	}
	if fn.Valid {
		c.FullName = &fn.String
	}
	if first.Valid {
		c.FirstName = &first.String
	}
	if biz.Valid {
		c.BusinessName = &biz.String
	}
	return &c, nil
}
