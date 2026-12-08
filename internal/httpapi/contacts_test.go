package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

func TestContactsRoutesTable(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "c-live")

	// Seed a DB-only (disconnected) session.
	discDrv := &fakeDriver{autoConnect: false}
	_ = discDrv
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions", testSuperadmin, map[string]any{"id": "c-disc"}); rec.Code != http.StatusOK {
		t.Fatalf("seed disconnected session: %d", rec.Code)
	}
	if err := a.DisconnectSession(context.Background(), "c-disc"); err != nil {
		t.Fatalf("disconnect c-disc: %v", err)
	}

	routes := []struct {
		name         string
		method       string
		pathSuffix   string
		body         any
		requiresConn bool
	}{
		{"list_contacts", http.MethodGet, "/contacts", nil, false},
		{"check_on_whatsapp", http.MethodPost, "/contacts/check", map[string]any{"phones": []string{"559999999999"}}, true},
		{"get_contact_info", http.MethodPost, "/contacts/info", map[string]any{"phones": []string{"559999999999"}}, true},
		{"get_user_info", http.MethodPost, "/contacts/users", map[string]any{"jids": []string{"559999999999@s.whatsapp.net"}}, true},
		{"save_contact", http.MethodPut, "/contacts/559999999999", map[string]any{"full_name": "Jane Doe"}, true},
		{"resolve_lid", http.MethodGet, "/contacts/100000012345678@lid/lid", nil, true},
		{"get_profile_picture", http.MethodGet, "/contacts/559999999999@s.whatsapp.net/picture", nil, true},
	}

	for _, r := range routes {
		t.Run(r.name, func(t *testing.T) {
			if rec, _ := doJSON(t, srv, r.method, "/api/v1/sessions/c-live"+r.pathSuffix, "", r.body); rec.Code != http.StatusUnauthorized {
				t.Fatalf("no token: got %d, want 401", rec.Code)
			}
			if rec, _ := doJSON(t, srv, r.method, "/api/v1/sessions/unknown-sess"+r.pathSuffix, testSuperadmin, r.body); rec.Code != http.StatusNotFound {
				t.Fatalf("unknown session: got %d, want 404 (%s)", rec.Code, rec.Body.String())
			}
			if r.requiresConn {
				if rec, _ := doJSON(t, srv, r.method, "/api/v1/sessions/c-disc"+r.pathSuffix, testSuperadmin, r.body); rec.Code != http.StatusServiceUnavailable {
					t.Fatalf("disconnected session: got %d, want 503 (%s)", rec.Code, rec.Body.String())
				}
			}
		})
	}

	// list_contacts works even on disconnected session and supports q/limit/offset.
	fullName := "Alice Smith"
	phone := "551111111111"
	if err := a.DB.UpsertContact(context.Background(), model.ContactUpsert{
		SessionID: "c-disc",
		JID:       "551111111111@s.whatsapp.net",
		Phone:     &phone,
		FullName:  &fullName,
		Source:    "appstate",
	}); err != nil {
		t.Fatalf("seed contact: %v", err)
	}
	rec, out := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/c-disc/contacts?q=Alice&limit=10&offset=0", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["total"] != float64(1) || out["limit"] != float64(10) || out["offset"] != float64(0) {
		t.Fatalf("list_contacts: %d %v", rec.Code, out)
	}
	contacts, ok := out["contacts"].([]any)
	if !ok || len(contacts) != 1 {
		t.Fatalf("contacts slice: %v", out["contacts"])
	}
	first := contacts[0].(map[string]any)
	if first["jid"] != "551111111111@s.whatsapp.net" || first["full_name"] != "Alice Smith" || first["source"] != "appstate" {
		t.Fatalf("unexpected contact item: %v", first)
	}

	// check_on_whatsapp
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/c-live/contacts/check", testSuperadmin, map[string]any{
		"phones": []string{"559999999999"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("check_on_whatsapp: %d %s", rec.Code, rec.Body.String())
	}
	resArr := out["results"].([]any)
	res0 := resArr[0].(map[string]any)
	if res0["phone"] != "559999999999" || res0["jid"] != "559999999999@s.whatsapp.net" || res0["is_registered"] != true {
		t.Fatalf("check result: %v", res0)
	}

	// get_contact_info
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/c-live/contacts/info", testSuperadmin, map[string]any{
		"phones": []string{"559999999999"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("get_contact_info: %d %s", rec.Code, rec.Body.String())
	}
	info0 := out["contacts"].([]any)[0].(map[string]any)
	if info0["jid"] != "559999999999@s.whatsapp.net" || info0["is_registered"] != true || info0["is_business"] != false {
		t.Fatalf("contact info: %v", info0)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/c-live/contacts/info", testSuperadmin, map[string]any{"phones": []string{"bad@"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("get_contact_info bad jid: %d", rec.Code)
	}

	// get_user_info
	rec, out = doJSON(t, srv, http.MethodPost, "/api/v1/sessions/c-live/contacts/users", testSuperadmin, map[string]any{
		"jids": []string{"559999999999@s.whatsapp.net"},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("get_user_info: %d %s", rec.Code, rec.Body.String())
	}
	u0 := out["users"].([]any)[0].(map[string]any)
	if u0["jid"] != "559999999999@s.whatsapp.net" || u0["lid"] != "100000000000001@lid" {
		t.Fatalf("user info: %v", u0)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, "/api/v1/sessions/c-live/contacts/users", testSuperadmin, map[string]any{"jids": []string{"no-at-sign"}}); rec.Code != http.StatusBadRequest {
		t.Fatalf("get_user_info non-jid: %d", rec.Code)
	}

	// save_contact: missing name rejected before client lookup (400 even for unknown/disconnected).
	if rec, _ := doJSON(t, srv, http.MethodPut, "/api/v1/sessions/c-disc/contacts/15551234567", testSuperadmin, map[string]any{
		"save_on_primary_addressbook": true,
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("save_contact missing name: %d", rec.Code)
	}
	// save_contact rejects LID / group / device JIDs with 400.
	for _, badJID := range []string{"100000012345678@lid", "123456@g.us", "15551234567:2@s.whatsapp.net"} {
		if rec, _ := doJSON(t, srv, http.MethodPut, "/api/v1/sessions/c-live/contacts/"+badJID, testSuperadmin, map[string]any{
			"full_name": "Nope",
		}); rec.Code != http.StatusBadRequest {
			t.Fatalf("save_contact %s: got %d, want 400", badJID, rec.Code)
		}
	}
	rec, out = doJSON(t, srv, http.MethodPut, "/api/v1/sessions/c-live/contacts/15551234567", testSuperadmin, map[string]any{
		"full_name":                   "Jane Doe",
		"first_name":                  "Jane",
		"save_on_primary_addressbook": true,
	})
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("save_contact: %d %v", rec.Code, out)
	}

	// resolve_lid: 404 when unmapped, 200 when mapped.
	if rec, _ := doJSON(t, srv, http.MethodGet, "/api/v1/sessions/c-live/contacts/999@lid/lid", testSuperadmin, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("resolve_lid unmapped: got %d, want 404", rec.Code)
	}
	fc.setExt("lid_entries", map[string]model.LidPnEntry{
		"100000012345678@lid": {
			LID:            "100000012345678",
			PhoneNumber:    "15551234567",
			CreatedAt:      1700000000,
			LearningSource: "usync",
		},
	})
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/c-live/contacts/100000012345678@lid/lid", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["lid"] != "100000012345678" || out["phone_number"] != "15551234567" || out["learning_source"] != "usync" {
		t.Fatalf("resolve_lid: %d %v", rec.Code, out)
	}

	// get_profile_picture: found and empty (null fields).
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/c-live/contacts/559999999999@s.whatsapp.net/picture", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["url"] != "https://pps.whatsapp.net/v/fake.jpg" || out["picture_id"] != "123456" {
		t.Fatalf("get_profile_picture: %d %v", rec.Code, out)
	}
	fc.setExt("profile_picture", model.ProfilePictureInfo{})
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/c-live/contacts/559999999999@s.whatsapp.net/picture", testSuperadmin, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get_profile_picture empty: %d", rec.Code)
	}
	if _, hasURL := out["url"]; !hasURL || out["url"] != nil {
		t.Fatalf("expected explicit null url, got %v", out)
	}

	recorded := strings.Join(fc.recorded(), "\n")
	for _, want := range []string{"CheckOnWhatsApp|", "GetUserInfo|", "SaveContact|15551234567@s.whatsapp.net|Jane Doe|Jane|true", "ResolveLIDEntry|", "GetProfilePicture|"} {
		if !strings.Contains(recorded, want) {
			t.Errorf("missing fake call %q in:\n%s", want, recorded)
		}
	}

	// Inbound message and contact_sync events populate gateway contacts table.
	push := "Bob"
	fromPhone := "552222222222"
	fc.onEvent(wa.Event{
		Kind: wa.EventMessage,
		Message: &model.MessageEventData{
			From:      "552222222222@s.whatsapp.net",
			FromPhone: &fromPhone,
			Chat:      "552222222222@s.whatsapp.net",
			MessageID: "inbound-c-1",
			PushName:  &push,
			Type:      "text",
		},
	})
	biz := "Bob Shop"
	fc.onEvent(wa.Event{
		Kind: wa.EventContactSync,
		ContactSync: &wa.ContactSyncEvent{
			JID:          "552222222222@s.whatsapp.net",
			BusinessName: &biz,
			Source:       "business_name",
		},
	})
	rec, out = doJSON(t, srv, http.MethodGet, "/api/v1/sessions/c-live/contacts?q=Bob", testSuperadmin, nil)
	if rec.Code != http.StatusOK || out["total"] != float64(2) {
		t.Fatalf("list_contacts after events: %d %v", rec.Code, out)
	}
	bob := out["contacts"].([]any)[0].(map[string]any)
	if bob["push_name"] != "Bob" || bob["business_name"] != "Bob Shop" {
		t.Fatalf("expected coalesced inbound contact fields, got %v", bob)
	}
}

func TestOpenAPIContractContactsSlice(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "api", "openapi.json"))
	if err != nil {
		t.Fatalf("read api/openapi.json: %v", err)
	}
	var frozen frozenSpec
	if err := json.Unmarshal(raw, &frozen); err != nil {
		t.Fatalf("parse api/openapi.json: %v", err)
	}

	sliceTags := map[string]bool{"contacts": true, "presence": true, "privacy": true, "profile": true}
	targetPaths := make(map[string]map[string]frozenOperation)
	count := 0
	for path, methods := range frozen.Paths {
		for method, op := range methods {
			for _, tag := range op.Tags {
				if sliceTags[tag] {
					if targetPaths[path] == nil {
						targetPaths[path] = make(map[string]frozenOperation)
					}
					targetPaths[path][method] = op
					count++
				}
			}
		}
	}
	if count != 15 {
		t.Fatalf("expected 15 operations in slice, got %d", count)
	}

	srv, _ := newTestServer(t)
	diffs := checkOpenAPIContract(frozenSpec{OpenAPI: frozen.OpenAPI, Paths: targetPaths}, srv.API.OpenAPI())
	if len(diffs) > 0 {
		t.Fatalf("OpenAPI contract failed (%d diffs):\n%s", len(diffs), strings.Join(diffs, "\n"))
	}
}
