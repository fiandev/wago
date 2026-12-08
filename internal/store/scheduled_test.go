package store

import (
	"testing"
	"time"
)

func TestScheduledStoreLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()

	now := time.Now().UTC()
	past := now.Add(-1 * time.Minute)
	future := now.Add(10 * time.Minute)

	if err := db.InsertScheduledMessage(ctx, "sch-due", "s1", "text", `{"to":"1","text":"due"}`, past); err != nil {
		t.Fatalf("InsertScheduledMessage due: %v", err)
	}
	if err := db.InsertScheduledMessage(ctx, "sch-fut", "s2", "text", `{"to":"2","text":"fut"}`, future); err != nil {
		t.Fatalf("InsertScheduledMessage future: %v", err)
	}

	due, err := db.DuePendingScheduled(ctx, 50)
	if err != nil {
		t.Fatalf("DuePendingScheduled: %v", err)
	}
	if len(due) != 1 || due[0].ID != "sch-due" {
		t.Fatalf("DuePendingScheduled = %+v, want [sch-due]", due)
	}

	claimed, err := db.ClaimScheduled(ctx, "sch-due")
	if err != nil || !claimed {
		t.Fatalf("first ClaimScheduled = %v, %v", claimed, err)
	}
	claimed2, err := db.ClaimScheduled(ctx, "sch-due")
	if err != nil || claimed2 {
		t.Fatalf("second ClaimScheduled = %v, %v (want false)", claimed2, err)
	}

	// Reset stale sending row back to pending, then claim again and settle.
	resetN, err := db.ResetSendingScheduled(ctx)
	if err != nil || resetN != 1 {
		t.Fatalf("ResetSendingScheduled = %d, %v", resetN, err)
	}
	row, err := db.GetScheduled(ctx, "s1", "sch-due")
	if err != nil || row == nil || row.Status != "pending" {
		t.Fatalf("GetScheduled after reset = %+v, %v", row, err)
	}

	if ok, err := db.ClaimScheduled(ctx, "sch-due"); err != nil || !ok {
		t.Fatalf("re-claim failed: %v, %v", ok, err)
	}
	if err := db.MarkScheduledSent(ctx, "sch-due", "MID-123"); err != nil {
		t.Fatalf("MarkScheduledSent: %v", err)
	}
	row, err = db.GetScheduled(ctx, "s1", "sch-due")
	if err != nil || row == nil || row.Status != "sent" || row.MessageID == nil || *row.MessageID != "MID-123" || row.Error != nil {
		t.Fatalf("GetScheduled after sent = %+v, %v", row, err)
	}

	// Cancel pending vs non-pending vs wrong session.
	if ok, err := db.CancelPendingScheduled(ctx, "s1", "sch-fut"); err != nil || ok {
		t.Fatalf("cross-session CancelPendingScheduled = %v, %v", ok, err)
	}
	if ok, err := db.CancelPendingScheduled(ctx, "s2", "sch-fut"); err != nil || !ok {
		t.Fatalf("CancelPendingScheduled = %v, %v", ok, err)
	}
	if ok, err := db.CancelPendingScheduled(ctx, "s2", "sch-fut"); err != nil || ok {
		t.Fatalf("re-cancel CancelPendingScheduled = %v, %v", ok, err)
	}

	// Mark failed check.
	if err := db.InsertScheduledMessage(ctx, "sch-fail", "s1", "text", `{"to":"1","text":"x"}`, past); err != nil {
		t.Fatalf("InsertScheduledMessage fail: %v", err)
	}
	if err := db.MarkScheduledFailed(ctx, "sch-fail", "boom"); err != nil {
		t.Fatalf("MarkScheduledFailed: %v", err)
	}
	row, err = db.GetScheduled(ctx, "s1", "sch-fail")
	if err != nil || row == nil || row.Status != "failed" || row.Error == nil || *row.Error != "boom" {
		t.Fatalf("GetScheduled after failed = %+v, %v", row, err)
	}

	all, err := db.ListScheduled(ctx, "", "")
	if err != nil || len(all) != 3 {
		t.Fatalf("ListScheduled all = %d, %v", len(all), err)
	}
	s1Sent, err := db.ListScheduled(ctx, "s1", "sent")
	if err != nil || len(s1Sent) != 1 || s1Sent[0].ID != "sch-due" {
		t.Fatalf("ListScheduled(s1, sent) = %+v, %v", s1Sent, err)
	}
}
