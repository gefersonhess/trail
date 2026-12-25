// Package store is trail's local state, one SQLite file that the app and
// trail watch share (ADR 0016): each reviewer's review state, and the pull
// requests trail watch has read with where they sit in the inbox.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "github.com/ncruces/go-sqlite3/driver" // registers the "sqlite3" driver
	_ "github.com/ncruces/go-sqlite3/embed"  // embeds SQLite itself
)

// busyTimeout is how long a write waits for the other process's write to
// finish. Both write in short transactions, so a wait this long means
// something is stuck.
const busyTimeout = 5 * time.Second

// ErrNotFound is what a lookup returns for something the store doesn't have.
var ErrNotFound = errors.New("not in the store")

type Store struct {
	db *sql.DB
}

// Path is $XDG_STATE_HOME/trail/trail.db, or ~/.local/state/trail/trail.db.
func Path() (string, error) {
	if dir := os.Getenv("XDG_STATE_HOME"); dir != "" {
		return filepath.Join(dir, "trail", "trail.db"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w", err)
	}
	return filepath.Join(home, ".local", "state", "trail", "trail.db"), nil
}

// Open opens or creates the store at path, readable by its owner only, and
// brings its schema up to date.
func Open(ctx context.Context, path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("creating the store's directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: the reviewer's own state file.
	if err != nil {
		return nil, fmt.Errorf("creating the store: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, fmt.Errorf("creating the store: %w", err)
	}
	dsn := (&url.URL{Scheme: "file", Path: path, RawQuery: url.Values{"_pragma": {
		// First, so that the others wait too: switching to WAL needs a lock that
		// a program closing the store may hold.
		fmt.Sprintf("busy_timeout(%d)", busyTimeout.Milliseconds()),
		"journal_mode(wal)",
		"foreign_keys(1)",
	}}.Encode()}).String()
	db, err := sql.Open("sqlite3", dsn)
	if err != nil {
		return nil, fmt.Errorf("opening the store: %w", err)
	}
	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return s, nil
}

func (s *Store) Close() error {
	if err := s.db.Close(); err != nil {
		return fmt.Errorf("closing the store: %w", err)
	}
	return nil
}

// migrations[i] takes the schema from version i to i+1.
var migrations = []string{
	`CREATE TABLE review_state (
		key        TEXT PRIMARY KEY,
		data       TEXT NOT NULL,
		updated_at INTEGER NOT NULL
	);
	CREATE TABLE pulls (
		host       TEXT NOT NULL,
		repo       TEXT NOT NULL,
		number     INTEGER NOT NULL,
		data       TEXT NOT NULL,
		section    TEXT NOT NULL,
		updated_at INTEGER NOT NULL,
		done       INTEGER NOT NULL DEFAULT 0,
		muted      INTEGER NOT NULL DEFAULT 0,
		seen_head  TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (host, repo, number)
	);
	CREATE TABLE version (
		id    INTEGER PRIMARY KEY CHECK (id = 1),
		value INTEGER NOT NULL
	);
	INSERT INTO version (id, value) VALUES (1, 0);
	CREATE TABLE polls (
		host      TEXT PRIMARY KEY,
		at        INTEGER NOT NULL,
		error     TEXT NOT NULL DEFAULT '',
		remaining INTEGER NOT NULL DEFAULT -1
	);`,
	`ALTER TABLE pulls ADD COLUMN size TEXT NOT NULL DEFAULT '';`,
}

func (s *Store) migrate(ctx context.Context) error {
	var version int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("reading the store's version: %w", err)
	}
	if version > len(migrations) {
		return fmt.Errorf("the store is from a newer trail (schema %d, this one knows %d)", version, len(migrations))
	}
	for i := version; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("migrating the store: %w", err)
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			return errors.Join(fmt.Errorf("migrating the store: %w", err), tx.Rollback())
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			return errors.Join(fmt.Errorf("migrating the store: %w", err), tx.Rollback())
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migrating the store: %w", err)
		}
	}
	return nil
}

// Version goes up with every write, from either process. The app polls it
// to know when to read again.
func (s *Store) Version(ctx context.Context) (int64, error) {
	var v int64
	if err := s.db.QueryRowContext(ctx, "SELECT value FROM version WHERE id = 1").Scan(&v); err != nil {
		return 0, fmt.Errorf("reading the store's version: %w", err)
	}
	return v, nil
}

// write runs fn in a transaction that also bumps the version.
func (s *Store) write(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting a write: %w", err)
	}
	if err := fn(tx); err != nil {
		return errors.Join(err, tx.Rollback())
	}
	if _, err := tx.ExecContext(ctx, "UPDATE version SET value = value + 1 WHERE id = 1"); err != nil {
		return errors.Join(fmt.Errorf("bumping the version: %w", err), tx.Rollback())
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing a write: %w", err)
	}
	return nil
}

func now() int64 {
	return time.Now().UnixMilli()
}

func encode(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("encoding: %w", err)
	}
	return string(data), nil
}
