package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/fiandev/wago/internal/model"
)

// ErrNoCloudCredentials means the session has no Cloud API credentials (the
// row is missing, or the session provider is not whatsapp_cloud).
var ErrNoCloudCredentials = errors.New("no whatsapp_cloud credentials")

// CloudCredentials is the Cloud API credential set stored on the sessions row.
// Field names map one-to-one onto the cloud_* columns added in migrations.go.
// This type is intentionally never embedded in model.SessionInfo: the access
// token, app secret and verify token must never be serialized to an API caller.
type CloudCredentials struct {
	WABAID             string
	PhoneNumberID      string
	BusinessID         *string
	AccessToken        string
	AppID              *string
	AppSecret          string
	WebhookVerifyToken string
	FlowPrivateKey     *string
	FlowForwardURL     *string
}

// GetCloudCredentials loads the credential row for a session. It returns
// ErrNoCloudCredentials when the session does not exist or is not a
// whatsapp_cloud session. An empty access token is reported as-is (the caller
// decides whether that counts as "missing credentials").
func (d *DB) GetCloudCredentials(ctx context.Context, sessionID string) (*CloudCredentials, error) {
	var row struct {
		Provider           string         `db:"provider"`
		WABAID             sql.NullString `db:"cloud_waba_id"`
		PhoneNumberID      sql.NullString `db:"cloud_phone_number_id"`
		BusinessID         sql.NullString `db:"cloud_business_id"`
		AccessToken        sql.NullString `db:"cloud_access_token"`
		AppID              sql.NullString `db:"cloud_app_id"`
		AppSecret          sql.NullString `db:"cloud_app_secret"`
		WebhookVerifyToken sql.NullString `db:"cloud_webhook_verify_token"`
		FlowPrivateKey     sql.NullString `db:"cloud_flow_private_key"`
		FlowForwardURL     sql.NullString `db:"cloud_flow_forward_url"`
	}
	err := d.GetContext(ctx, &row, d.Rebind(`SELECT
		provider, cloud_waba_id, cloud_phone_number_id, cloud_business_id,
		cloud_access_token, cloud_app_id, cloud_app_secret,
		cloud_webhook_verify_token, cloud_flow_private_key, cloud_flow_forward_url
		FROM sessions WHERE id = ?`), sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoCloudCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("get cloud credentials %s: %w", sessionID, err)
	}
	if row.Provider != model.ProviderCloud {
		return nil, ErrNoCloudCredentials
	}
	return &CloudCredentials{
		WABAID:             row.WABAID.String,
		PhoneNumberID:      row.PhoneNumberID.String,
		BusinessID:         nullStrPtr(row.BusinessID),
		AccessToken:        row.AccessToken.String,
		AppID:              nullStrPtr(row.AppID),
		AppSecret:          row.AppSecret.String,
		WebhookVerifyToken: row.WebhookVerifyToken.String,
		FlowPrivateKey:     nullStrPtr(row.FlowPrivateKey),
		FlowForwardURL:     nullStrPtr(row.FlowForwardURL),
	}, nil
}

// SaveCloudCredentials writes the Cloud API credentials and flips the session
// provider to whatsapp_cloud. It does not create a WA runtime: cloud sessions
// have no persistent WhatsApp Web client.
func (d *DB) SaveCloudCredentials(ctx context.Context, sessionID string, creds CloudCredentials) error {
	_, err := d.ExecContext(ctx, d.Rebind(`UPDATE sessions SET
		provider = 'whatsapp_cloud',
		cloud_waba_id = ?,
		cloud_phone_number_id = ?,
		cloud_business_id = ?,
		cloud_access_token = ?,
		cloud_app_id = ?,
		cloud_app_secret = ?,
		cloud_webhook_verify_token = ?,
		updated_at = ?
		WHERE id = ?`),
		creds.WABAID,
		creds.PhoneNumberID,
		nullStringArg(creds.BusinessID),
		creds.AccessToken,
		nullStringArg(creds.AppID),
		creds.AppSecret,
		creds.WebhookVerifyToken,
		d.tsArg(time.Now()),
		sessionID,
	)
	if err != nil {
		return fmt.Errorf("save cloud credentials %s: %w", sessionID, err)
	}
	return nil
}

// ClearCloudCredentials removes Cloud API credentials and returns the session
// to the whatsapp_web provider. Flow endpoint material is cleared too.
func (d *DB) ClearCloudCredentials(ctx context.Context, sessionID string) error {
	_, err := d.ExecContext(ctx, d.Rebind(`UPDATE sessions SET
		provider = 'whatsapp_web',
		cloud_waba_id = NULL,
		cloud_phone_number_id = NULL,
		cloud_business_id = NULL,
		cloud_access_token = NULL,
		cloud_app_id = NULL,
		cloud_app_secret = NULL,
		cloud_webhook_verify_token = NULL,
		cloud_flow_private_key = NULL,
		cloud_flow_forward_url = NULL,
		updated_at = ?
		WHERE id = ?`), d.tsArg(time.Now()), sessionID)
	if err != nil {
		return fmt.Errorf("clear cloud credentials %s: %w", sessionID, err)
	}
	return nil
}

// SetFlowEndpoint stores the PEM-encoded RSA private key used by the Flows Data
// Exchange and the optional URL decrypted requests are forwarded to. Pass an
// empty privateKeyPEM and nil forwardURL to clear both.
func (d *DB) SetFlowEndpoint(ctx context.Context, sessionID, privateKeyPEM string, forwardURL *string) error {
	_, err := d.ExecContext(ctx, d.Rebind(`UPDATE sessions SET
		cloud_flow_private_key = ?,
		cloud_flow_forward_url = ?,
		updated_at = ?
		WHERE id = ?`),
		nullStringValue(privateKeyPEM),
		nullStringArg(forwardURL),
		d.tsArg(time.Now()),
		sessionID,
	)
	if err != nil {
		return fmt.Errorf("set flow endpoint %s: %w", sessionID, err)
	}
	return nil
}

// GetFlowEndpoint returns the Flow private key (empty when unset) and forward
// URL (nil when unset).
func (d *DB) GetFlowEndpoint(ctx context.Context, sessionID string) (string, *string, error) {
	var row struct {
		PrivateKey sql.NullString `db:"cloud_flow_private_key"`
		ForwardURL sql.NullString `db:"cloud_flow_forward_url"`
	}
	err := d.GetContext(ctx, &row, d.Rebind(`SELECT cloud_flow_private_key, cloud_flow_forward_url FROM sessions WHERE id = ?`), sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil, ErrNoCloudCredentials
	}
	if err != nil {
		return "", nil, fmt.Errorf("get flow endpoint %s: %w", sessionID, err)
	}
	return row.PrivateKey.String, nullStrPtr(row.ForwardURL), nil
}

func nullStringArg(v *string) any {
	if v == nil {
		return nil
	}
	return *v
}

func nullStringValue(v string) any {
	if v == "" {
		return nil
	}
	return v
}
