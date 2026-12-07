package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/fiandev/wago/internal/model"
)

const sessionSelectCols = `id, name, phone_number, push_name, status, is_logged_in, created_at, updated_at, last_connected_at, provider, cloud_waba_id, cloud_phone_number_id, cloud_business_id, cloud_app_id`

type sessionScanner interface {
	Scan(dest ...any) error
}

func scanSession(row sessionScanner) (model.SessionInfo, error) {
	var (
		id, statusStr, provider                   string
		name, phone, pushName                     sql.NullString
		loggedIn                                  bool
		createdRaw, updatedRaw, lastConnectedRaw  any
		wabaID, phoneNumberID, businessID, appID  sql.NullString
	)
	if err := row.Scan(
		&id, &name, &phone, &pushName, &statusStr, &loggedIn,
		&createdRaw, &updatedRaw, &lastConnectedRaw,
		&provider, &wabaID, &phoneNumberID, &businessID, &appID,
	); err != nil {
		return model.SessionInfo{}, err
	}

	createdAt, _ := parseTimestamp(createdRaw)
	updatedAt, _ := parseTimestamp(updatedRaw)
	var lastConnectedAt *int64
	if ts, ok := parseTimestamp(lastConnectedRaw); ok {
		lastConnectedAt = &ts
	}
	if provider == "" {
		provider = model.ProviderWeb
	}

	return model.SessionInfo{
		ID:                 id,
		Name:               nullStrPtr(name),
		PhoneNumber:        nullStrPtr(phone),
		PushName:           nullStrPtr(pushName),
		Status:             model.ParseSessionStatus(statusStr),
		CreatedAt:          createdAt,
		UpdatedAt:          updatedAt,
		LastConnectedAt:    lastConnectedAt,
		IsLoggedIn:         loggedIn,
		Provider:           provider,
		CloudWabaID:        nullStrPtr(wabaID),
		CloudPhoneNumberID: nullStrPtr(phoneNumberID),
		CloudBusinessID:    nullStrPtr(businessID),
		CloudAppID:         nullStrPtr(appID),
	}, nil
}

func nullStrPtr(s sql.NullString) *string {
	if !s.Valid {
		return nil
	}
	v := s.String
	return &v
}

// CreateSession inserts a new whatsapp_web session row and returns it.
func (d *DB) CreateSession(ctx context.Context, id string, name *string, storagePath string) (model.SessionInfo, error) {
	nameVal := ""
	if name != nil {
		nameVal = *name
	}
	now := nowUTC()
	if d.Dialect == DialectPostgres {
		_, err := d.ExecContext(ctx,
			`INSERT INTO sessions (id, name, storage_path, status, is_logged_in) VALUES ($1, $2, $3, 'disconnected', FALSE)`,
			id, nameVal, storagePath,
		)
		if err != nil {
			return model.SessionInfo{}, fmt.Errorf("insert session: %w", err)
		}
	} else {
		_, err := d.ExecContext(ctx,
			`INSERT INTO sessions (id, name, storage_path, status, is_logged_in, created_at, updated_at) VALUES (?, ?, ?, 'disconnected', 0, ?, ?)`,
			id, nameVal, storagePath, now, now,
		)
		if err != nil {
			return model.SessionInfo{}, fmt.Errorf("insert session: %w", err)
		}
	}

	sess, err := d.GetSession(ctx, id)
	if err != nil {
		return model.SessionInfo{}, err
	}
	if sess == nil {
		return model.SessionInfo{}, fmt.Errorf("created session %s missing", id)
	}
	return *sess, nil
}

// GetSession fetches a session by ID, returning nil if not found.
func (d *DB) GetSession(ctx context.Context, id string) (*model.SessionInfo, error) {
	row := d.QueryRowContext(ctx, d.Rebind("SELECT "+sessionSelectCols+" FROM sessions WHERE id = ?"), id)
	sess, err := scanSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get session %s: %w", id, err)
	}
	return &sess, nil
}

// GetStoragePath returns the session's storage_path and whether the session exists.
func (d *DB) GetStoragePath(ctx context.Context, id string) (string, bool, error) {
	var p string
	err := d.GetContext(ctx, &p, d.Rebind("SELECT storage_path FROM sessions WHERE id = ?"), id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("get storage_path %s: %w", id, err)
	}
	return p, true, nil
}

// ListSessions returns all sessions ordered newest first.
func (d *DB) ListSessions(ctx context.Context) ([]model.SessionInfo, error) {
	rows, err := d.QueryContext(ctx, "SELECT "+sessionSelectCols+" FROM sessions ORDER BY created_at DESC")
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []model.SessionInfo
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, fmt.Errorf("scan session: %w", err)
		}
		out = append(out, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// UpdateSessionStatus updates status, is_logged_in, and updated_at.
func (d *DB) UpdateSessionStatus(ctx context.Context, id string, status model.SessionStatus, isLoggedIn bool) error {
	if d.Dialect == DialectPostgres {
		_, err := d.ExecContext(ctx,
			`UPDATE sessions SET status = $1, is_logged_in = $2, updated_at = NOW() WHERE id = $3`,
			string(status), isLoggedIn, id,
		)
		return err
	}
	logged := 0
	if isLoggedIn {
		logged = 1
	}
	_, err := d.ExecContext(ctx,
		`UPDATE sessions SET status = ?, is_logged_in = ?, updated_at = ? WHERE id = ?`,
		string(status), logged, nowUTC(), id,
	)
	return err
}

// UpdateSessionIdentity updates phone_number, push_name, wa_device_jid, and wa_lid when non-nil.
func (d *DB) UpdateSessionIdentity(ctx context.Context, id string, phone, pushName, deviceJID, lid *string) error {
	if d.Dialect == DialectPostgres {
		_, err := d.ExecContext(ctx,
			`UPDATE sessions SET
				phone_number = COALESCE($1, phone_number),
				push_name = COALESCE($2, push_name),
				wa_device_jid = COALESCE($3, wa_device_jid),
				wa_lid = COALESCE($4, wa_lid),
				updated_at = NOW()
			 WHERE id = $5`,
			phone, pushName, deviceJID, lid, id,
		)
		return err
	}
	_, err := d.ExecContext(ctx,
		`UPDATE sessions SET
			phone_number = COALESCE(?, phone_number),
			push_name = COALESCE(?, push_name),
			wa_device_jid = COALESCE(?, wa_device_jid),
			wa_lid = COALESCE(?, wa_lid),
			updated_at = ?
		 WHERE id = ?`,
		phone, pushName, deviceJID, lid, nowUTC(), id,
	)
	return err
}

// UpdateLastConnected sets last_connected_at and updated_at to the current UTC timestamp.
func (d *DB) UpdateLastConnected(ctx context.Context, id string) error {
	if d.Dialect == DialectPostgres {
		_, err := d.ExecContext(ctx,
			`UPDATE sessions SET last_connected_at = NOW(), updated_at = NOW() WHERE id = $1`,
			id,
		)
		return err
	}
	now := nowUTC()
	_, err := d.ExecContext(ctx,
		`UPDATE sessions SET last_connected_at = ?, updated_at = ? WHERE id = ?`,
		now, now, id,
	)
	return err
}

// DeleteSession removes dependent rows and the session row inside a transaction.
func (d *DB) DeleteSession(ctx context.Context, id string) (bool, error) {
	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()

	for _, table := range []string{"webhooks", "contacts", "webhook_dlq", "token_sessions", "new_chats", "new_chat_limits", "new_chat_incidents"} {
		if _, err := tx.ExecContext(ctx, d.Rebind(fmt.Sprintf("DELETE FROM %s WHERE session_id = ?", table)), id); err != nil {
			return false, fmt.Errorf("purge %s: %w", table, err)
		}
	}

	res, err := tx.ExecContext(ctx, d.Rebind("DELETE FROM sessions WHERE id = ?"), id)
	if err != nil {
		return false, fmt.Errorf("delete session: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return affected > 0, nil
}

// CreateWebhook inserts a webhook registration for a session.
func (d *DB) CreateWebhook(ctx context.Context, id, sessionID string, cfg model.WebhookConfig) error {
	events := make([]string, len(cfg.Events))
	for i, ev := range cfg.Events {
		events[i] = string(ev)
	}
	eventsStr := strings.Join(events, ",")
	if d.Dialect == DialectPostgres {
		_, err := d.ExecContext(ctx,
			`INSERT INTO webhooks (id, session_id, url, events, secret, enabled) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, sessionID, cfg.URL, eventsStr, cfg.Secret, cfg.Enabled,
		)
		return err
	}
	enabled := 0
	if cfg.Enabled {
		enabled = 1
	}
	_, err := d.ExecContext(ctx,
		`INSERT INTO webhooks (id, session_id, url, events, secret, enabled, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, sessionID, cfg.URL, eventsStr, cfg.Secret, enabled, nowUTC(),
	)
	return err
}

// ListWebhooks returns all webhooks registered on sessionID.
func (d *DB) ListWebhooks(ctx context.Context, sessionID string) ([]model.WebhookConfig, error) {
	rows, err := d.QueryContext(ctx,
		d.Rebind(`SELECT id, url, events, secret, enabled FROM webhooks WHERE session_id = ?`),
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("list webhooks: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []model.WebhookConfig
	for rows.Next() {
		var (
			id, url, eventsRaw string
			secret             sql.NullString
			enabled            bool
		)
		if err := rows.Scan(&id, &url, &eventsRaw, &secret, &enabled); err != nil {
			return nil, err
		}
		var evs []model.WebhookEvent
		for _, part := range strings.Split(eventsRaw, ",") {
			if p := strings.TrimSpace(part); p != "" {
				evs = append(evs, model.WebhookEvent(p))
			}
		}
		out = append(out, model.WebhookConfig{
			ID:      id,
			URL:     url,
			Events:  evs,
			Secret:  nullStrPtr(secret),
			Enabled: enabled,
		})
	}
	return out, rows.Err()
}

// RestoreAutoDisabledWebhooks re-enables webhooks that older waxum releases auto-disabled.
func (d *DB) RestoreAutoDisabledWebhooks(ctx context.Context) (int64, error) {
	var query string
	if d.Dialect == DialectPostgres {
		query = `UPDATE webhooks SET enabled = true, disabled_at = NULL, disabled_reason = NULL WHERE enabled = false AND disabled_reason LIKE '100 consecutive failures%'`
	} else {
		query = `UPDATE webhooks SET enabled = 1, disabled_at = NULL, disabled_reason = NULL WHERE enabled = 0 AND disabled_reason LIKE '100 consecutive failures%'`
	}
	res, err := d.ExecContext(ctx, query)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
