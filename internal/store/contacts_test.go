package store

import (
	"context"
	"testing"

	"github.com/fiandev/wago/internal/model"
)

func strPtr(s string) *string { return &s }

func openContactTestDB(t *testing.T) *DB {
	t.Helper()
	db := openTestDB(t)
	if _, err := db.CreateSession(context.Background(), "s1", nil, t.TempDir()); err != nil {
		t.Fatalf("seed session: %v", err)
	}
	return db
}

func TestContactsLikeEscapingAndSearch(t *testing.T) {
	ctx := context.Background()
	db := openContactTestDB(t)

	if err := db.UpsertContact(ctx, model.ContactUpsert{
		SessionID: "s1",
		JID:       "111@s.whatsapp.net",
		Phone:     strPtr("111"),
		FullName:  strPtr("100% Fresh Produce"),
		Source:    "manual",
	}); err != nil {
		t.Fatalf("upsert 1: %v", err)
	}
	if err := db.UpsertContact(ctx, model.ContactUpsert{
		SessionID: "s1",
		JID:       "222@s.whatsapp.net",
		Phone:     strPtr("222"),
		FullName:  strPtr("100 Percent Fresh"),
		Source:    "manual",
	}); err != nil {
		t.Fatalf("upsert 2: %v", err)
	}
	if err := db.UpsertContact(ctx, model.ContactUpsert{
		SessionID: "s1",
		JID:       "333@s.whatsapp.net",
		Phone:     strPtr("333"),
		FullName:  strPtr("Budi_Santoso"),
		Source:    "manual",
	}); err != nil {
		t.Fatalf("upsert 3: %v", err)
	}

	q := "100% Fresh"
	got, total, err := db.ListContacts(ctx, "s1", &q, 20, 0)
	if err != nil {
		t.Fatalf("list percent: %v", err)
	}
	if total != 3 {
		t.Fatalf("total = %d, want 3", total)
	}
	if len(got) != 1 || got[0].JID != "111@s.whatsapp.net" {
		t.Fatalf("escaped %% query got %+v", got)
	}

	qu := "Budi_S"
	got, _, err = db.ListContacts(ctx, "s1", &qu, 20, 0)
	if err != nil {
		t.Fatalf("list underscore: %v", err)
	}
	if len(got) != 1 || got[0].JID != "333@s.whatsapp.net" {
		t.Fatalf("escaped _ query got %+v", got)
	}

	qs := "Santoso"
	got, _, err = db.ListContacts(ctx, "s1", &qs, 20, 0)
	if err != nil {
		t.Fatalf("list substring: %v", err)
	}
	if len(got) != 1 || got[0].JID != "333@s.whatsapp.net" {
		t.Fatalf("substring query got %+v", got)
	}

	qnone := "nonexistent"
	got, _, err = db.ListContacts(ctx, "s1", &qnone, 20, 0)
	if err != nil {
		t.Fatalf("list nonexistent: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty, got %+v", got)
	}
}

func TestContactsUpsertCoalesceAndPagination(t *testing.T) {
	ctx := context.Background()
	db := openContactTestDB(t)

	if err := db.UpsertContact(ctx, model.ContactUpsert{
		SessionID: "s1",
		JID:       "555@s.whatsapp.net",
		Phone:     strPtr("555"),
		FullName:  strPtr("Alice Doe"),
		Source:    "appstate",
	}); err != nil {
		t.Fatalf("upsert initial: %v", err)
	}
	if err := db.UpsertContact(ctx, model.ContactUpsert{
		SessionID: "s1",
		JID:       "555@s.whatsapp.net",
		PushName:  strPtr("Ally"),
		Source:    "message",
	}); err != nil {
		t.Fatalf("upsert update: %v", err)
	}

	got, total, err := db.ListContacts(ctx, "s1", nil, 10, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 || len(got) != 1 {
		t.Fatalf("got %d total %d", len(got), total)
	}
	if got[0].FullName == nil || *got[0].FullName != "Alice Doe" {
		t.Fatalf("full_name clobbered: %+v", got[0].FullName)
	}
	if got[0].PushName == nil || *got[0].PushName != "Ally" {
		t.Fatalf("push_name not updated: %+v", got[0].PushName)
	}
	if got[0].Source != "message" || got[0].UpdatedAt == nil {
		t.Fatalf("unexpected metadata: %+v", got[0])
	}
}
