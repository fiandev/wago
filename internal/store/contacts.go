package store

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fiandev/wago/internal/model"
)

func nonEmptyPtr(p *string) *string {
	if p == nil || *p == "" {
		return nil
	}
	v := *p
	return &v
}

// LikePattern escapes SQL LIKE wildcards (\, %, _) and wraps the query in %...%.
func LikePattern(query string) string {
	r := strings.NewReplacer(
		`\`, `\\`,
		`%`, `\%`,
		`_`, `\_`,
	)
	return "%" + r.Replace(query) + "%"
}

// UpsertContact inserts or updates a cached contact row in the gateway contacts table.
func (d *DB) UpsertContact(ctx context.Context, c model.ContactUpsert) error {
	source := c.Source
	if source == "" {
		source = "unknown"
	}
	var updatedAt any = nowUTC()
	if d.Dialect == DialectPostgres {
		updatedAt = time.Now().UTC()
	}

	_, err := d.ExecContext(ctx, d.Rebind(`
		INSERT INTO contacts (
			session_id, jid, phone, lid_jid, full_name, first_name, push_name, business_name, source, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (session_id, jid) DO UPDATE SET
			phone = COALESCE(excluded.phone, contacts.phone),
			lid_jid = COALESCE(excluded.lid_jid, contacts.lid_jid),
			full_name = COALESCE(excluded.full_name, contacts.full_name),
			first_name = COALESCE(excluded.first_name, contacts.first_name),
			push_name = COALESCE(excluded.push_name, contacts.push_name),
			business_name = COALESCE(excluded.business_name, contacts.business_name),
			source = excluded.source,
			updated_at = excluded.updated_at`),
		c.SessionID,
		c.JID,
		nonEmptyPtr(c.Phone),
		nonEmptyPtr(c.LIDJID),
		nonEmptyPtr(c.FullName),
		nonEmptyPtr(c.FirstName),
		nonEmptyPtr(c.PushName),
		nonEmptyPtr(c.BusinessName),
		source,
		updatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert contact %s/%s: %w", c.SessionID, c.JID, err)
	}
	return nil
}

// ListContacts returns a paginated slice of cached contacts and the total contact count for the session.
func (d *DB) ListContacts(ctx context.Context, sessionID string, q *string, limit, offset int) ([]model.StoredContact, uint64, error) {
	if limit <= 0 {
		limit = 100
	} else if limit > 1000 {
		limit = 1000
	}
	if offset < 0 {
		offset = 0
	}

	var total int64
	if err := d.GetContext(ctx, &total, d.Rebind(`SELECT COUNT(*) FROM contacts WHERE session_id = ?`), sessionID); err != nil {
		return nil, 0, fmt.Errorf("count contacts: %w", err)
	}

	tsExpr := "updated_at"
	likeOp := "LIKE"
	if d.Dialect == DialectPostgres {
		tsExpr = "to_char(updated_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI:SS')"
		likeOp = "ILIKE"
	}

	var query string
	var args []any
	if q != nil && *q != "" {
		pat := LikePattern(*q)
		query = d.Rebind(fmt.Sprintf(`
			SELECT jid, phone, lid_jid, full_name, first_name, push_name, business_name, source, %s
			FROM contacts
			WHERE session_id = ?
				AND (COALESCE(full_name,'') %s ? ESCAPE '\'
					OR COALESCE(first_name,'') %s ? ESCAPE '\'
					OR COALESCE(push_name,'') %s ? ESCAPE '\'
					OR COALESCE(phone,'') %s ? ESCAPE '\'
					OR COALESCE(business_name,'') %s ? ESCAPE '\')
			ORDER BY COALESCE(full_name, push_name, jid) ASC
			LIMIT ? OFFSET ?`, tsExpr, likeOp, likeOp, likeOp, likeOp, likeOp))
		args = []any{sessionID, pat, pat, pat, pat, pat, limit, offset}
	} else {
		query = d.Rebind(fmt.Sprintf(`
			SELECT jid, phone, lid_jid, full_name, first_name, push_name, business_name, source, %s
			FROM contacts
			WHERE session_id = ?
			ORDER BY COALESCE(full_name, push_name, jid) ASC
			LIMIT ? OFFSET ?`, tsExpr))
		args = []any{sessionID, limit, offset}
	}

	rows, err := d.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("list contacts: %w", err)
	}
	defer func() { _ = rows.Close() }()

	out := make([]model.StoredContact, 0)
	for rows.Next() {
		var c model.StoredContact
		if err := rows.Scan(
			&c.JID, &c.Phone, &c.LIDJID, &c.FullName, &c.FirstName,
			&c.PushName, &c.BusinessName, &c.Source, &c.UpdatedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan contact: %w", err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, uint64(total), nil
}
