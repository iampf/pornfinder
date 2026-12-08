-- SQLite schema + WAL tuning. App also sets these on connect (PRAGMA journal_mode/busy_timeout).
PRAGMA journal_mode=WAL;
PRAGMA busy_timeout=5000;

CREATE TABLE IF NOT EXISTS categories (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  name       TEXT NOT NULL UNIQUE,
  slug       TEXT NOT NULL UNIQUE,
  sort_order INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS sources (
  id                       INTEGER PRIMARY KEY AUTOINCREMENT,
  name                     TEXT NOT NULL,
  base_url                 TEXT NOT NULL,
  list_url                 TEXT NOT NULL,
  engine_type              TEXT NOT NULL DEFAULT 'static' CHECK (engine_type IN ('static','js')),
  selectors_json           TEXT NOT NULL,
  category_urls_json       TEXT,
  category_mapping_json    TEXT,
  status                   TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','broken','manual_review')),
  consecutive_failures     INTEGER NOT NULL DEFAULT 0,
  selectors_history_json   TEXT,
  last_scraped_at          TEXT,
  last_error               TEXT
);

CREATE TABLE IF NOT EXISTS videos (
  id            INTEGER PRIMARY KEY AUTOINCREMENT,
  source_id     INTEGER NOT NULL,
  category_id   INTEGER,
  raw_category  TEXT,
  title         TEXT NOT NULL,
  video_url     TEXT NOT NULL UNIQUE,
  thumbnail_url TEXT,
  duration      TEXT,
  tags          TEXT,
  click_count   INTEGER NOT NULL DEFAULT 0,
  created_at    TEXT NOT NULL DEFAULT (datetime('now')),
  updated_at    TEXT NOT NULL DEFAULT (datetime('now')),
  FOREIGN KEY (source_id)   REFERENCES sources(id) ON DELETE CASCADE,
  FOREIGN KEY (category_id) REFERENCES categories(id) ON DELETE SET NULL
);

CREATE INDEX IF NOT EXISTS idx_videos_title    ON videos(title);
CREATE INDEX IF NOT EXISTS idx_videos_category ON videos(category_id);
CREATE INDEX IF NOT EXISTS idx_videos_tags     ON videos(tags);
CREATE INDEX IF NOT EXISTS idx_videos_created  ON videos(created_at);
CREATE INDEX IF NOT EXISTS idx_videos_source   ON videos(source_id);
