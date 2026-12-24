package store

import (
	"context"
	"fmt"
)

// migrations are applied in order; the applied count is kept in
// PRAGMA user_version. Never edit a shipped migration: append a new one.
var migrations = []string{
	// 1: initial schema (docs/DESIGN.md §4).
	`
CREATE TABLE artists (
  id            INTEGER PRIMARY KEY,
  slug          TEXT NOT NULL UNIQUE,
  sort_name     TEXT NOT NULL,
  display_name  TEXT NOT NULL,
  nationality   TEXT NOT NULL DEFAULT '',
  born          INTEGER,
  died          INTEGER,
  bio_md        TEXT NOT NULL DEFAULT '',
  legacy_path   TEXT UNIQUE,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);

CREATE TABLE subjects (
  id   INTEGER PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL UNIQUE
);

CREATE TABLE artworks (
  id           INTEGER PRIMARY KEY,
  slug         TEXT NOT NULL UNIQUE,
  artist_id    INTEGER NOT NULL REFERENCES artists(id),
  title        TEXT NOT NULL,
  category     TEXT NOT NULL CHECK (category IN ('prints','paintings','works-on-paper','sculpture','art-books')),
  medium       TEXT NOT NULL DEFAULT '',
  date_text    TEXT NOT NULL DEFAULT '',
  year         INTEGER,
  dimensions   TEXT NOT NULL DEFAULT '',
  edition      TEXT NOT NULL DEFAULT '',
  signed       TEXT NOT NULL DEFAULT '',
  condition    TEXT NOT NULL DEFAULT '',
  provenance   TEXT NOT NULL DEFAULT '',
  refs         TEXT NOT NULL DEFAULT '',
  notes_md     TEXT NOT NULL DEFAULT '',
  framed       INTEGER NOT NULL DEFAULT 0,
  price_cents  INTEGER,
  status       TEXT NOT NULL CHECK (status IN ('draft','preview','available','on_hold','sold')),
  published_at TEXT,
  legacy_path  TEXT UNIQUE,
  created_at   TEXT NOT NULL,
  updated_at   TEXT NOT NULL
);
CREATE INDEX artworks_artist ON artworks(artist_id);
CREATE INDEX artworks_status ON artworks(status);
CREATE INDEX artworks_year   ON artworks(year);

CREATE TABLE artwork_subjects (
  artwork_id INTEGER NOT NULL REFERENCES artworks(id) ON DELETE CASCADE,
  subject_id INTEGER NOT NULL REFERENCES subjects(id) ON DELETE CASCADE,
  PRIMARY KEY (artwork_id, subject_id)
);
CREATE INDEX artwork_subjects_subject ON artwork_subjects(subject_id);

CREATE TABLE images (
  id         INTEGER PRIMARY KEY,
  artwork_id INTEGER NOT NULL REFERENCES artworks(id) ON DELETE CASCADE,
  position   INTEGER NOT NULL,
  key        TEXT NOT NULL UNIQUE,
  width      INTEGER NOT NULL,
  height     INTEGER NOT NULL,
  alt        TEXT NOT NULL DEFAULT '',
  lqip       TEXT NOT NULL DEFAULT ''
);
CREATE INDEX images_artwork ON images(artwork_id, position);

-- Contentless FTS5 keyed by artworks.id. contentless_delete=1 lets us re-index
-- a row without having to remember its old text.
CREATE VIRTUAL TABLE artworks_fts USING fts5(
  title, artist, medium, subjects, notes,
  content='', contentless_delete=1, tokenize='porter unicode61'
);

-- email_verified is part of the model: an unverified email must never link to
-- (or collide with) a verified account, so uniqueness covers verified emails only.
CREATE TABLE users (
  id             INTEGER PRIMARY KEY,
  email          TEXT NOT NULL,
  email_verified INTEGER NOT NULL DEFAULT 0,
  name           TEXT NOT NULL DEFAULT '',
  role           TEXT NOT NULL CHECK (role IN ('collector','admin')),
  created_at     TEXT NOT NULL,
  last_seen_at   TEXT
);
CREATE UNIQUE INDEX users_verified_email ON users(email) WHERE email_verified = 1;

CREATE TABLE identities (
  provider TEXT NOT NULL,
  subject  TEXT NOT NULL,
  user_id  INTEGER NOT NULL REFERENCES users(id),
  PRIMARY KEY (provider, subject)
);

CREATE TABLE sessions (
  id_hash    BLOB PRIMARY KEY,
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf       TEXT NOT NULL,
  created_at TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  ua         TEXT,
  ip_prefix  TEXT
);
CREATE INDEX sessions_expires ON sessions(expires_at);

CREATE TABLE favorites (
  user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  artwork_id INTEGER NOT NULL REFERENCES artworks(id) ON DELETE CASCADE,
  created_at TEXT NOT NULL,
  PRIMARY KEY (user_id, artwork_id)
);

CREATE TABLE inquiries (
  id         INTEGER PRIMARY KEY,
  artwork_id INTEGER REFERENCES artworks(id),
  user_id    INTEGER REFERENCES users(id),
  kind       TEXT NOT NULL CHECK (kind IN ('purchase','general','sell')),
  name       TEXT,
  email      TEXT NOT NULL,
  message    TEXT NOT NULL,
  created_at TEXT NOT NULL,
  handled_at TEXT
);

CREATE TABLE pageviews (
  ts            TEXT NOT NULL,
  path          TEXT NOT NULL,
  visitor       TEXT NOT NULL,
  user_id       INTEGER,
  referrer_host TEXT,
  country       TEXT,
  device        TEXT
);
CREATE INDEX pageviews_ts ON pageviews(ts);

CREATE TABLE pageviews_daily (
  day      TEXT NOT NULL,
  path     TEXT NOT NULL,
  views    INTEGER NOT NULL,
  visitors INTEGER NOT NULL,
  PRIMARY KEY (day, path)
);
`,
	`
-- Searches that found nothing, and crawler hits (counted apart from people).
CREATE TABLE search_misses (
  ts      TEXT NOT NULL,
  visitor TEXT NOT NULL,
  term    TEXT NOT NULL
);
CREATE INDEX search_misses_ts ON search_misses(ts);
CREATE TABLE bot_daily (
  day   TEXT NOT NULL,
  path  TEXT NOT NULL,
  views INTEGER NOT NULL,
  PRIMARY KEY (day, path)
);
CREATE INDEX pageviews_user ON pageviews(user_id);
`,
}

// migrate applies any migrations not yet recorded in user_version.
func (s *Store) migrate(ctx context.Context) error {
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		return fmt.Errorf("read schema version: %w", err)
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.DB.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %d: %w", i+1, err)
		}
		// PRAGMA does not accept bound parameters; i is our own loop counter.
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %d: %w", i+1, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
