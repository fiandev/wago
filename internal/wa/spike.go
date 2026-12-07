package wa

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	waLog "go.mau.fi/whatsmeow/util/log"
	_ "modernc.org/sqlite"
)

// SessionStore wraps a per-session SQLite sqlstore.Container and its underlying *sql.DB.
type SessionStore struct {
	DB        *sql.DB
	Container *sqlstore.Container
	Client    *whatsmeow.Client
}

// OpenSessionStore opens or creates a per-session SQLite device store at
// <storageRoot>/<sessionID>/store.db using modernc.org/sqlite and initializes a
// whatsmeow.Client backed by it.
func OpenSessionStore(ctx context.Context, storageRoot, sessionID string) (*SessionStore, error) {
	dir := filepath.Join(storageRoot, sessionID)
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create session dir: %w", err)
	}
	dbPath := filepath.Join(dir, "store.db")
	dsn := fmt.Sprintf("file:%s?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)", dbPath)

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open session sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)

	container := sqlstore.NewWithDB(db, "sqlite", waLog.Noop)
	if err := container.Upgrade(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("upgrade whatsmeow sqlstore: %w", err)
	}

	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("get first device: %w", err)
	}

	client := whatsmeow.NewClient(device, waLog.Noop)
	return &SessionStore{
		DB:        db,
		Container: container,
		Client:    client,
	}, nil
}

// Close closes the underlying SQLite connection.
func (s *SessionStore) Close() error {
	if s.Client != nil {
		s.Client.Disconnect()
	}
	if s.DB != nil {
		return s.DB.Close()
	}
	return nil
}
