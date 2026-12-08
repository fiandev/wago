package wa

import (
	"errors"
	"fmt"
	"slices"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/appstate"
)

func TestParseAppStateCollection(t *testing.T) {
	valid := []struct {
		in   string
		want appstate.WAPatchName
	}{
		{"critical_block", appstate.WAPatchCriticalBlock},
		{"critical_unblock_low", appstate.WAPatchCriticalUnblockLow},
		{"regular_low", appstate.WAPatchRegularLow},
		{"regular_high", appstate.WAPatchRegularHigh},
		{"regular", appstate.WAPatchRegular},
	}
	for _, tc := range valid {
		got, err := ParseAppStateCollection(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseAppStateCollection(%q) = (%q, %v), want (%q, nil)", tc.in, got, err, tc.want)
		}
	}

	for _, bad := range []string{"", "bogus", "unknown", "Critical_Block"} {
		if _, err := ParseAppStateCollection(bad); err == nil {
			t.Fatalf("ParseAppStateCollection(%q) expected error, got nil", bad)
		}
	}
}

func TestNormalizeAppStateCollections(t *testing.T) {
	if _, err := NormalizeAppStateCollections(nil); err == nil {
		t.Fatal("expected error for empty collections")
	}
	got, err := NormalizeAppStateCollections([]string{"regular", "critical_block", "regular"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !slices.Equal(got, []string{"regular", "critical_block"}) {
		t.Fatalf("got %v, want [regular critical_block]", got)
	}
}

func TestParseAppStateResyncMode(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	if full, err := ParseAppStateResyncMode(nil); err != nil || full {
		t.Fatalf("nil mode: (%v, %v)", full, err)
	}
	if full, err := ParseAppStateResyncMode(strPtr("incremental")); err != nil || full {
		t.Fatalf("incremental mode: (%v, %v)", full, err)
	}
	if full, err := ParseAppStateResyncMode(strPtr("snapshot")); err != nil || !full {
		t.Fatalf("snapshot mode: (%v, %v)", full, err)
	}
	if _, err := ParseAppStateResyncMode(strPtr("full")); err == nil {
		t.Fatal("expected error for mode=full")
	}
}

func TestClassifyAppStateErr(t *testing.T) {
	if got := classifyAppStateErr(nil); got != "" {
		t.Fatalf("nil -> %q", got)
	}
	if got := classifyAppStateErr(fmt.Errorf("wrapped: %w", whatsmeow.ErrNotConnected)); got != "not_connected" {
		t.Fatalf("ErrNotConnected -> %q", got)
	}
	if got := classifyAppStateErr(fmt.Errorf("iq: %w", &whatsmeow.IQError{Code: 400, Text: "bad-request"})); got != "fatal" {
		t.Fatalf("IQ 400 -> %q", got)
	}
	if got := classifyAppStateErr(&whatsmeow.IQError{Code: 404, Text: "not-found"}); got != "fatal" {
		t.Fatalf("IQ 404 -> %q", got)
	}
	if got := classifyAppStateErr(errors.New("transient timeout")); got != "retryable" {
		t.Fatalf("transient -> %q", got)
	}
}
