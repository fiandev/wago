package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// TokenRecord represents a minted API token row with its bound session IDs and prefixes.
type TokenRecord struct {
	ID              string
	Name            *string
	SessionIDs      []string
	SessionPrefixes []string
	CreatedAt       string
	ExpiresAt       *string
	RevokedAt       *string
}

// TokenStatus holds the hot-path authz state for a token carrying a jti.
type TokenStatus struct {
	Revoked         bool
	SessionIDs      []string
	SessionPrefixes []string
}

// Covers reports whether sessionID is inside this token's explicit IDs or prefixes.
func (s *TokenStatus) Covers(sessionID string) bool {
	for _, id := range s.SessionIDs {
		if id == sessionID {
			return true
		}
	}
	for _, prefix := range s.SessionPrefixes {
		if len(prefix) > 0 && len(sessionID) >= len(prefix) && sessionID[:len(prefix)] == prefix {
			return true
		}
	}
	return false
}

// CreateToken persists a new token and its session/prefix bindings inside a transaction.
func (d *DB) CreateToken(ctx context.Context, id string, name *string, expiresAt *time.Time, sessionIDs, sessionPrefixes []string) error {
	tx, err := d.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if d.Dialect == DialectPostgres {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO tokens (id, name, expires_at) VALUES ($1, $2, $3)`,
			id, name, expiresAt,
		); err != nil {
			return fmt.Errorf("insert token: %w", err)
		}
	} else {
		var expStr *string
		if expiresAt != nil {
			s := expiresAt.UTC().Format(tsLayout)
			expStr = &s
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO tokens (id, name, expires_at, created_at) VALUES (?, ?, ?, ?)`,
			id, name, expStr, nowUTC(),
		); err != nil {
			return fmt.Errorf("insert token: %w", err)
		}
	}

	for _, sid := range sessionIDs {
		if _, err := tx.ExecContext(ctx,
			d.Rebind(`INSERT INTO token_sessions (token_id, session_id) VALUES (?, ?)`),
			id, sid,
		); err != nil {
			return fmt.Errorf("insert token_session: %w", err)
		}
	}
	for _, prefix := range sessionPrefixes {
		if _, err := tx.ExecContext(ctx,
			d.Rebind(`INSERT INTO token_session_prefixes (token_id, prefix) VALUES (?, ?)`),
			id, prefix,
		); err != nil {
			return fmt.Errorf("insert token_session_prefix: %w", err)
		}
	}

	return tx.Commit()
}

// GetTokenStatus returns the revocation and scope state for a token ID, or nil if not found.
func (d *DB) GetTokenStatus(ctx context.Context, id string) (*TokenStatus, error) {
	var revokedRaw any
	err := d.QueryRowContext(ctx, d.Rebind(`SELECT revoked_at FROM tokens WHERE id = ?`), id).Scan(&revokedRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get token status: %w", err)
	}

	status := &TokenStatus{
		Revoked:         revokedRaw != nil,
		SessionIDs:      []string{},
		SessionPrefixes: []string{},
	}

	if err := d.SelectContext(ctx, &status.SessionIDs,
		d.Rebind(`SELECT session_id FROM token_sessions WHERE token_id = ?`), id,
	); err != nil {
		return nil, fmt.Errorf("get token_sessions: %w", err)
	}
	if err := d.SelectContext(ctx, &status.SessionPrefixes,
		d.Rebind(`SELECT prefix FROM token_session_prefixes WHERE token_id = ?`), id,
	); err != nil {
		return nil, fmt.Errorf("get token_session_prefixes: %w", err)
	}

	return status, nil
}

// ListTokens returns token metadata ordered newest first, never including any bearer secret.
func (d *DB) ListTokens(ctx context.Context, limit, offset int) ([]TokenRecord, error) {
	if limit < 1 {
		limit = 1
	}
	if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	var query string
	if d.Dialect == DialectPostgres {
		query = `SELECT id, name,
			to_char(created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS'),
			to_char(expires_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS'),
			to_char(revoked_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS')
			FROM tokens ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	} else {
		query = `SELECT id, name, created_at, expires_at, revoked_at FROM tokens ORDER BY created_at DESC LIMIT ? OFFSET ?`
	}

	rows, err := d.QueryContext(ctx, query, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list tokens: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var records []TokenRecord
	for rows.Next() {
		var (
			id                    string
			name, expAt, revAt    sql.NullString
			createdAt             string
		)
		if err := rows.Scan(&id, &name, &createdAt, &expAt, &revAt); err != nil {
			return nil, err
		}
		records = append(records, TokenRecord{
			ID:              id,
			Name:            nullStrPtr(name),
			SessionIDs:      []string{},
			SessionPrefixes: []string{},
			CreatedAt:       createdAt,
			ExpiresAt:       nullStrPtr(expAt),
			RevokedAt:       nullStrPtr(revAt),
		})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range records {
		st, err := d.GetTokenStatus(ctx, records[i].ID)
		if err != nil {
			return nil, err
		}
		if st != nil {
			records[i].SessionIDs = st.SessionIDs
			records[i].SessionPrefixes = st.SessionPrefixes
		}
	}
	return records, nil
}

// RevokeToken marks a token revoked and returns false if not found or already revoked.
func (d *DB) RevokeToken(ctx context.Context, id string) (bool, error) {
	var res sql.Result
	var err error
	if d.Dialect == DialectPostgres {
		res, err = d.ExecContext(ctx,
			`UPDATE tokens SET revoked_at = NOW() WHERE id = $1 AND revoked_at IS NULL`,
			id,
		)
	} else {
		res, err = d.ExecContext(ctx,
			`UPDATE tokens SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL`,
			nowUTC(), id,
		)
	}
	if err != nil {
		return false, fmt.Errorf("revoke token: %w", err)
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
