// Package store = SQLite data access (WAL) for videos / categories / sources.
package store

import (
	"database/sql"
	"strings"
	"time"
)

type Video struct {
	ID           int64
	SourceID     int64
	CategoryID   int64 // 0 => NULL
	RawCategory  string
	Title        string
	VideoURL     string
	ThumbnailURL string
	Duration     string
	Tags         string
	ClickCount   int
	CreatedAt    string
}

type Category struct {
	ID        int64
	Name      string
	Slug      string
	SortOrder int
}

type Source struct {
	ID                     int64
	Name, BaseURL, ListURL string
	EngineType, SelectorsJSON, Status string
	CategoryURLsJSON       string
	CategoryMappingJSON    string
	ConsecutiveFailures    int
	SelectorsHistoryJSON   string
	LastScrapedAt, LastError string
}

type Store struct{ db *sql.DB }

func New(d *sql.DB) *Store { return &Store{db: d} }

func (s *Store) Migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS categories (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			slug TEXT NOT NULL UNIQUE,
			sort_order INTEGER NOT NULL DEFAULT 0)`,
		`CREATE TABLE IF NOT EXISTS sources (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			base_url TEXT NOT NULL,
			list_url TEXT NOT NULL,
			engine_type TEXT NOT NULL DEFAULT 'static' CHECK (engine_type IN ('static','js')),
			selectors_json TEXT NOT NULL,
			category_urls_json TEXT,
			category_mapping_json TEXT,
			status TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','broken','manual_review')),
			consecutive_failures INTEGER NOT NULL DEFAULT 0,
			selectors_history_json TEXT,
			last_scraped_at TEXT,
			last_error TEXT)`,
		`CREATE TABLE IF NOT EXISTS videos (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			source_id INTEGER NOT NULL,
			category_id INTEGER,
			raw_category TEXT,
			title TEXT NOT NULL,
			video_url TEXT NOT NULL UNIQUE,
			thumbnail_url TEXT,
			duration TEXT,
			tags TEXT,
			click_count INTEGER NOT NULL DEFAULT 0,
			created_at TEXT NOT NULL DEFAULT (datetime('now')),
			updated_at TEXT NOT NULL DEFAULT (datetime('now')),
			FOREIGN KEY (source_id) REFERENCES sources(id) ON DELETE CASCADE,
			FOREIGN KEY (category_id) REFERENCES categories(id) ON DELETE SET NULL)`,
		`CREATE INDEX IF NOT EXISTS idx_videos_title ON videos(title)`,
		`CREATE INDEX IF NOT EXISTS idx_videos_category ON videos(category_id)`,
		`CREATE INDEX IF NOT EXISTS idx_videos_tags ON videos(tags)`,
		`CREATE INDEX IF NOT EXISTS idx_videos_created ON videos(created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_videos_source ON videos(source_id)`,
	}
	for _, st := range stmts {
		if _, err := s.db.Exec(st); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Categories() ([]Category, error) {
	rows, err := s.db.Query("SELECT id,name,slug,sort_order FROM categories ORDER BY sort_order ASC, name ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Slug, &c.SortOrder); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// EnsureCategory returns the category id for name (creating it if new). Empty name => "未分類".
func (s *Store) EnsureCategory(name string) (int64, bool, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		name = "未分類"
	}
	slug := slugify(name)
	var id int64
	err := s.db.QueryRow("SELECT id FROM categories WHERE slug=?", slug).Scan(&id)
	if err == sql.ErrNoRows {
		res, err := s.db.Exec("INSERT INTO categories(name,slug,sort_order) VALUES(?,?,0)", name, slug)
		if err != nil {
			return 0, false, err
		}
		rid, _ := res.LastInsertId()
		return rid, true, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, false, nil
}

// Videos returns one page (1-indexed) of videos, optionally filtered by category slug and search q.
func (s *Store) Videos(page, pageSize int, catSlug, q string) (int, []Video, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 24
	}
	if pageSize > 100 {
		pageSize = 100
	}
	conds := []string{"1=1"}
	args := []interface{}{}
	if catSlug != "" {
		conds = append(conds, "EXISTS (SELECT 1 FROM categories c WHERE c.slug=? AND c.id=v.category_id)")
		args = append(args, catSlug)
	}
	if q != "" {
		like := "%" + q + "%"
		conds = append(conds, "(v.title LIKE ? OR v.tags LIKE ?)")
		args = append(args, like, like)
	}
	where := strings.Join(conds, " AND ")
	var total int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM videos v WHERE "+where, args...).Scan(&total); err != nil {
		return 0, nil, err
	}
	offset := (page - 1) * pageSize
	query := `SELECT v.id, v.source_id, COALESCE(v.category_id,0), COALESCE(v.raw_category,''), v.title, v.video_url,
		COALESCE(v.thumbnail_url,''), COALESCE(v.duration,''), COALESCE(v.tags,''), v.click_count, v.created_at
		FROM videos v WHERE ` + where + ` ORDER BY v.created_at DESC, v.id DESC LIMIT ? OFFSET ?`
	rows, err := s.db.Query(query, append(args, pageSize, offset)...)
	if err != nil {
		return 0, nil, err
	}
	defer rows.Close()
	items := []Video{}
	for rows.Next() {
		var v Video
		if err := rows.Scan(&v.ID, &v.SourceID, &v.CategoryID, &v.RawCategory, &v.Title, &v.VideoURL,
			&v.ThumbnailURL, &v.Duration, &v.Tags, &v.ClickCount, &v.CreatedAt); err != nil {
			return 0, nil, err
		}
		items = append(items, v)
	}
	return total, items, nil
}

func (s *Store) GetByID(id int64) (*Video, error) {
	var v Video
	err := s.db.QueryRow(`SELECT id, source_id, COALESCE(category_id,0), COALESCE(raw_category,''), title, video_url,
		COALESCE(thumbnail_url,''), COALESCE(duration,''), COALESCE(tags,''), click_count, created_at
		FROM videos WHERE id=?`, id).
		Scan(&v.ID, &v.SourceID, &v.CategoryID, &v.RawCategory, &v.Title, &v.VideoURL,
			&v.ThumbnailURL, &v.Duration, &v.Tags, &v.ClickCount, &v.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func (s *Store) IncrementClick(id int64) error {
	_, err := s.db.Exec("UPDATE videos SET click_count = click_count + 1, updated_at = ? WHERE id=?",
		time.Now().UTC().Format("2006-01-02 15:04:05"), id)
	return err
}

// UpsertVideos inserts rows, ignoring duplicates on video_url; returns the number of new rows.
func (s *Store) UpsertVideos(rows []Video) (int, error) {
	if len(rows) == 0 {
		return 0, nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`INSERT INTO videos(source_id, category_id, raw_category, title, video_url, thumbnail_url, duration, tags)
		VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(video_url) DO NOTHING`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()
	inserted := 0
	for _, v := range rows {
		var cid interface{}
		if v.CategoryID != 0 {
			cid = v.CategoryID
		}
		res, err := stmt.Exec(v.SourceID, cid, v.RawCategory, v.Title, v.VideoURL, v.ThumbnailURL, v.Duration, v.Tags)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted++
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

func (s *Store) Sources() ([]Source, error) {
	rows, err := s.db.Query(`SELECT id,name,base_url,list_url,engine_type,selectors_json,
		COALESCE(category_urls_json,''), COALESCE(category_mapping_json,''), status, consecutive_failures,
		COALESCE(selectors_history_json,''), COALESCE(last_scraped_at,''), COALESCE(last_error,'')
		FROM sources ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		var src Source
		if err := rows.Scan(&src.ID, &src.Name, &src.BaseURL, &src.ListURL, &src.EngineType, &src.SelectorsJSON,
			&src.CategoryURLsJSON, &src.CategoryMappingJSON, &src.Status, &src.ConsecutiveFailures,
			&src.SelectorsHistoryJSON, &src.LastScrapedAt, &src.LastError); err != nil {
			return nil, err
		}
		out = append(out, src)
	}
	return out, nil
}

func slugify(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "cat"
	}
	return out
}

// EnsureSource inserts a source row by id if it does not already exist (FK safety net for the upsert API).
func (s *Store) EnsureSource(id int64, name, base, list, engine, status string) error {
	if id <= 0 {
		return nil
	}
	if engine == "" {
		engine = "static"
	}
	if status == "" {
		status = "active"
	}
	_, err := s.db.Exec(
		`INSERT OR IGNORE INTO sources(id, name, base_url, list_url, engine_type, status) VALUES (?,?,?,?,?,?)`,
		id, name, base, list, engine, status)
	return err
}
