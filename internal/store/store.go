// Package store holds the SQLite database: providers, settings, the
// catalogue cache and the download queue.
package store

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// Store wraps the SQLite database.
type Store struct {
	DB *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS settings (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS providers (
	id              INTEGER PRIMARY KEY AUTOINCREMENT,
	name            TEXT NOT NULL,
	type            TEXT NOT NULL CHECK (type IN ('xtream','m3u')),
	url             TEXT NOT NULL,
	username        TEXT NOT NULL DEFAULT '',
	password        TEXT NOT NULL DEFAULT '',
	max_connections INTEGER NOT NULL DEFAULT 1,
	user_agent      TEXT NOT NULL DEFAULT '',
	last_refresh    INTEGER NOT NULL DEFAULT 0,
	refresh_error   TEXT NOT NULL DEFAULT '',
	created_at      INTEGER NOT NULL DEFAULT (unixepoch())
);

CREATE TABLE IF NOT EXISTS categories (
	provider_id INTEGER NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
	kind        TEXT NOT NULL CHECK (kind IN ('movie','series')),
	id          TEXT NOT NULL,
	name        TEXT NOT NULL,
	item_count  INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (provider_id, kind, id)
);

-- One row for each movie or series in a provider catalogue.
CREATE TABLE IF NOT EXISTS items (
	rowid       INTEGER PRIMARY KEY,
	provider_id INTEGER NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
	kind        TEXT NOT NULL CHECK (kind IN ('movie','series')),
	remote_id   TEXT NOT NULL,
	name        TEXT NOT NULL,
	clean_name  TEXT NOT NULL,
	year        INTEGER NOT NULL DEFAULT 0,
	category_id TEXT NOT NULL DEFAULT '',
	poster      TEXT NOT NULL DEFAULT '',
	rating      TEXT NOT NULL DEFAULT '',
	plot        TEXT NOT NULL DEFAULT '',
	ext         TEXT NOT NULL DEFAULT '',
	stream_url  TEXT NOT NULL DEFAULT '',
	added       INTEGER NOT NULL DEFAULT 0,
	extra       TEXT NOT NULL DEFAULT '',
	UNIQUE (provider_id, kind, remote_id)
);
CREATE INDEX IF NOT EXISTS items_cat ON items(provider_id, kind, category_id);

CREATE VIRTUAL TABLE IF NOT EXISTS items_fts USING fts5(
	name, content='items', content_rowid='rowid',
	tokenize='unicode61 remove_diacritics 2'
);
CREATE TRIGGER IF NOT EXISTS items_ai AFTER INSERT ON items BEGIN
	INSERT INTO items_fts(rowid, name) VALUES (new.rowid, new.name);
END;
CREATE TRIGGER IF NOT EXISTS items_ad AFTER DELETE ON items BEGIN
	INSERT INTO items_fts(items_fts, rowid, name) VALUES ('delete', old.rowid, old.name);
END;
CREATE TRIGGER IF NOT EXISTS items_au AFTER UPDATE ON items BEGIN
	INSERT INTO items_fts(items_fts, rowid, name) VALUES ('delete', old.rowid, old.name);
	INSERT INTO items_fts(rowid, name) VALUES (new.rowid, new.name);
END;

-- M3U series episodes (Xtream episodes come from the API on demand).
CREATE TABLE IF NOT EXISTS m3u_episodes (
	provider_id INTEGER NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
	series_id   TEXT NOT NULL,
	season      INTEGER NOT NULL,
	episode     INTEGER NOT NULL,
	title       TEXT NOT NULL,
	ext         TEXT NOT NULL,
	url         TEXT NOT NULL,
	poster      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS m3u_episodes_series ON m3u_episodes(provider_id, series_id);

CREATE TABLE IF NOT EXISTS downloads (
	id           INTEGER PRIMARY KEY AUTOINCREMENT,
	provider_id  INTEGER NOT NULL,
	kind         TEXT NOT NULL CHECK (kind IN ('movie','episode')),
	remote_id    TEXT NOT NULL,
	parent_id    TEXT NOT NULL DEFAULT '',
	title        TEXT NOT NULL,
	series_name  TEXT NOT NULL DEFAULT '',
	season       INTEGER NOT NULL DEFAULT 0,
	episode      INTEGER NOT NULL DEFAULT 0,
	year         INTEGER NOT NULL DEFAULT 0,
	poster       TEXT NOT NULL DEFAULT '',
	url          TEXT NOT NULL,
	dest_path    TEXT NOT NULL,
	subtitles    TEXT NOT NULL DEFAULT '[]',
	status       TEXT NOT NULL DEFAULT 'queued',
	priority     INTEGER NOT NULL DEFAULT 0,
	batch        INTEGER NOT NULL DEFAULT 0,
	bytes_done   INTEGER NOT NULL DEFAULT 0,
	bytes_total  INTEGER NOT NULL DEFAULT 0,
	error        TEXT NOT NULL DEFAULT '',
	attempts     INTEGER NOT NULL DEFAULT 0,
	created_at   INTEGER NOT NULL DEFAULT (unixepoch()),
	finished_at  INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS downloads_status ON downloads(status);
`

// Open opens or creates the database at path.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(60000)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_txlock=immediate", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// WAL mode lets readers run while a catalogue refresh writes.
	db.SetMaxOpenConns(4)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("create schema: %w", err)
	}
	// A download that was active when the app stopped goes back to the queue.
	if _, err := db.Exec(`UPDATE downloads SET status='queued' WHERE status='downloading'`); err != nil {
		db.Close()
		return nil, err
	}
	return &Store{DB: db}, nil
}

// Close closes the database.
func (s *Store) Close() error { return s.DB.Close() }
