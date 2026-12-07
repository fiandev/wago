package store

import (
	"errors"
	"testing"

	"github.com/fiandev/wago/internal/model"
)

func TestCloudCredentialsCRUD(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()

	if _, err := db.CreateSession(ctx, "cloud-1", nil, "/tmp/cloud-1"); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	// A plain web session has no cloud credentials.
	if _, err := db.GetCloudCredentials(ctx, "cloud-1"); !errors.Is(err, ErrNoCloudCredentials) {
		t.Fatalf("GetCloudCredentials(web) = %v, want ErrNoCloudCredentials", err)
	}
	// Unknown session reports absence too.
	if _, err := db.GetCloudCredentials(ctx, "nope"); !errors.Is(err, ErrNoCloudCredentials) {
		t.Fatalf("GetCloudCredentials(missing) = %v, want ErrNoCloudCredentials", err)
	}

	businessID := "biz-9"
	appID := "app-7"
	creds := CloudCredentials{
		WABAID:             "waba-1",
		PhoneNumberID:      "pn-1",
		BusinessID:         &businessID,
		AccessToken:        "EAAG-token",
		AppID:              &appID,
		AppSecret:          "app-secret",
		WebhookVerifyToken: "verify-token",
	}
	if err := db.SaveCloudCredentials(ctx, "cloud-1", creds); err != nil {
		t.Fatalf("SaveCloudCredentials: %v", err)
	}

	sess, err := db.GetSession(ctx, "cloud-1")
	if err != nil || sess == nil {
		t.Fatalf("GetSession: %v %v", sess, err)
	}
	if sess.Provider != model.ProviderCloud {
		t.Errorf("provider = %q, want whatsapp_cloud", sess.Provider)
	}

	got, err := db.GetCloudCredentials(ctx, "cloud-1")
	if err != nil {
		t.Fatalf("GetCloudCredentials: %v", err)
	}
	if got.WABAID != creds.WABAID || got.PhoneNumberID != creds.PhoneNumberID ||
		got.AccessToken != creds.AccessToken || got.AppSecret != creds.AppSecret ||
		got.WebhookVerifyToken != creds.WebhookVerifyToken {
		t.Errorf("round-trip mismatch: %+v", got)
	}
	if got.BusinessID == nil || *got.BusinessID != businessID {
		t.Errorf("BusinessID = %v, want %q", got.BusinessID, businessID)
	}
	if got.AppID == nil || *got.AppID != appID {
		t.Errorf("AppID = %v, want %q", got.AppID, appID)
	}
	if got.FlowPrivateKey != nil || got.FlowForwardURL != nil {
		t.Errorf("flow fields should be unset: %+v", got)
	}

	if err := db.ClearCloudCredentials(ctx, "cloud-1"); err != nil {
		t.Fatalf("ClearCloudCredentials: %v", err)
	}
	if _, err := db.GetCloudCredentials(ctx, "cloud-1"); !errors.Is(err, ErrNoCloudCredentials) {
		t.Fatalf("after clear = %v, want ErrNoCloudCredentials", err)
	}
	sess, _ = db.GetSession(ctx, "cloud-1")
	if sess.Provider != model.ProviderWeb {
		t.Errorf("provider after clear = %q, want whatsapp_web", sess.Provider)
	}
}

func TestCloudFlowEndpoint(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	if _, err := db.CreateSession(ctx, "cloud-flow", nil, "/tmp/cloud-flow"); err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	if err := db.SaveCloudCredentials(ctx, "cloud-flow", CloudCredentials{
		WABAID: "w", PhoneNumberID: "p", AccessToken: "t", AppSecret: "s", WebhookVerifyToken: "v",
	}); err != nil {
		t.Fatalf("SaveCloudCredentials: %v", err)
	}

	key, forward, err := db.GetFlowEndpoint(ctx, "cloud-flow")
	if err != nil {
		t.Fatalf("GetFlowEndpoint (empty): %v", err)
	}
	if key != "" || forward != nil {
		t.Fatalf("unexpected initial flow endpoint: %q %v", key, forward)
	}

	url := "https://example.com/flow"
	if err := db.SetFlowEndpoint(ctx, "cloud-flow", "-----BEGIN PRIVATE KEY-----\nfoo\n-----END PRIVATE KEY-----", &url); err != nil {
		t.Fatalf("SetFlowEndpoint: %v", err)
	}
	key, forward, err = db.GetFlowEndpoint(ctx, "cloud-flow")
	if err != nil {
		t.Fatalf("GetFlowEndpoint: %v", err)
	}
	if key == "" || forward == nil || *forward != url {
		t.Fatalf("flow endpoint mismatch: %q %v", key, forward)
	}
	creds, err := db.GetCloudCredentials(ctx, "cloud-flow")
	if err != nil {
		t.Fatalf("GetCloudCredentials: %v", err)
	}
	if creds.FlowPrivateKey == nil || creds.FlowForwardURL == nil {
		t.Fatalf("credentials did not expose flow fields: %+v", creds)
	}
}
