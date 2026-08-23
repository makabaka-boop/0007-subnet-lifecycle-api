package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

// Store wraps the SQLite connection and exposes repository access.
type Store struct {
	db *sql.DB
}

// Open creates (if needed) the data directory, opens the SQLite database,
// enables foreign keys, WAL and busy timeout, and runs migrations.
func Open(dbPath string, busyTimeoutMs int) (*Store, error) {
	dir := filepath.Dir(dbPath)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	dsn := "file:" + dbPath + "?_foreign_keys=on&_busy_timeout=" + itoa(busyTimeoutMs)
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying connection.
func (s *Store) Close() error { return s.db.Close() }

// Ping verifies the database is reachable.
func (s *Store) Ping() error { return s.db.Ping() }

// DB exposes the raw handle for transaction orchestration.
func (s *Store) DB() *sql.DB { return s.db }

// BeginContext starts a transaction for a request-scoped operation.
//
// The supplied context is honored so that an already-cancelled (or expired)
// request fails fast at BeginTx instead of starting work the caller has
// abandoned. Replacing the context with context.Background() here would mask
// cancellation and let an abandoned allocate persist, leaking the network.
func (s *Store) BeginContext(ctx context.Context) (*sql.Tx, error) {
	ctx = normalizeBeginContext(ctx)
	return s.db.BeginTx(ctx, nil)
}

func normalizeBeginContext(ctx context.Context) context.Context {
	if ctx == nil {
		return context.Background()
	}
	return ctx
}

func itoa(n int) string {
	return strconvItoa(n)
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS networks (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    cidr          TEXT NOT NULL UNIQUE,
    prefix_len    INTEGER NOT NULL,
    network_addr  TEXT NOT NULL,
    broadcast_addr TEXT NOT NULL,
    capacity      INTEGER NOT NULL,
    parent_id     INTEGER REFERENCES networks(id),
    status        TEXT NOT NULL,
    name          TEXT,
    description   TEXT,
    purpose       TEXT,
    owner         TEXT,
    depth         INTEGER NOT NULL DEFAULT 0,
    expires_at    DATETIME,
    created_at    DATETIME NOT NULL,
    updated_at    DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_networks_parent ON networks(parent_id);
CREATE INDEX IF NOT EXISTS idx_networks_status ON networks(status);
CREATE INDEX IF NOT EXISTS idx_networks_expires ON networks(expires_at);

CREATE TABLE IF NOT EXISTS change_log (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    network_id    INTEGER NOT NULL REFERENCES networks(id),
    action        TEXT NOT NULL,
    before_status TEXT NOT NULL,
    after_status  TEXT NOT NULL,
    owner_before  TEXT,
    owner_after   TEXT,
    detail        TEXT,
    request_id    TEXT NOT NULL,
    created_at    DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_changelog_network ON change_log(network_id);
CREATE INDEX IF NOT EXISTS idx_changelog_request ON change_log(request_id);

CREATE TABLE IF NOT EXISTS requests (
    request_id    TEXT PRIMARY KEY,
    action        TEXT NOT NULL,
    status_code   INTEGER NOT NULL,
    response_body TEXT NOT NULL,
    created_at    DATETIME NOT NULL
);
`
	_, err := s.db.Exec(schema)
	return err
}

// now returns the current UTC time used for timestamps.
func now() time.Time { return time.Now().UTC() }
