package wa

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestSQLStoreAndMultiSessionSpike(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()

	s1, err := OpenSessionStore(ctx, root, "sess-alpha")
	if err != nil {
		t.Fatalf("OpenSessionStore(sess-alpha) error: %v", err)
	}
	defer s1.Close()

	s2, err := OpenSessionStore(ctx, root, "sess-beta")
	if err != nil {
		t.Fatalf("OpenSessionStore(sess-beta) error: %v", err)
	}
	defer s2.Close()

	if s1.Client == nil || s2.Client == nil {
		t.Fatal("expected non-nil whatsmeow clients")
	}

	var eventCount int
	handlerID := s1.Client.AddEventHandler(func(evt any) {
		eventCount++
	})
	if handlerID == 0 {
		t.Fatal("expected non-zero event handler ID")
	}
	s1.Client.RemoveEventHandler(handlerID)

	for _, id := range []string{"sess-alpha", "sess-beta"} {
		p := filepath.Join(root, id, "store.db")
		if _, err := os.Stat(p); err != nil {
			t.Errorf("expected %s to exist: %v", p, err)
		}
	}

	// Re-open the first session store to verify persistence on disk.
	if err := s1.Close(); err != nil {
		t.Fatalf("s1.Close() error: %v", err)
	}
	s1Reopened, err := OpenSessionStore(ctx, root, "sess-alpha")
	if err != nil {
		t.Fatalf("reopen sess-alpha error: %v", err)
	}
	defer s1Reopened.Close()
}
