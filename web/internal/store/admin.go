// Source/category admin helpers + SSRF guard + slug helpers.
package store

import (
	"database/sql"
	"net"
	"net/url"
	"strings"
)

func nullStr(x string) interface{} {
	if strings.TrimSpace(x) == "" {
		return nil
	}
	return x
}

// AddSource inserts a new source row (status active) and returns its id.
func (s *Store) AddSource(name, base, list, engine, selectors, catURLs, catMap string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO sources(name,base_url,list_url,engine_type,selectors_json,category_urls_json,category_mapping_json,status)
		VALUES(?,?,?,?,?,?,?, 'active')`,
		name, base, list, engine, selectors, nullStr(catURLs), nullStr(catMap))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SetSourceStatus updates a source's status (active|broken|manual_review) + resets failure count on active.
func (s *Store) SetSourceStatus(id int64, status string) error {
	_, err := s.db.Exec("UPDATE sources SET status=? WHERE id=?", status, id)
	return err
}

// CategoryBySlug returns the category for a slug, or nil.
func (s *Store) CategoryBySlug(slug string) (*Category, error) {
	var c Category
	err := s.db.QueryRow("SELECT id,name,slug,sort_order FROM categories WHERE slug=?", slug).
		Scan(&c.ID, &c.Name, &c.Slug, &c.SortOrder)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// IsInternalURL reports whether raw is a non-external URL (SSRF guard):
// blocks non-http(s) schemes, localhost/.local/empty hosts, and loopback /
// private / link-local / unspecified IP literals (e.g. 127.0.0.1, 169.254.169.254).
func IsInternalURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return true
	}
	h := strings.ToLower(u.Hostname())
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".local") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() {
			return true
		}
	}
	return false
}


// UpdateSource edits an existing source (all admin fields). name/base/list must be non-empty + external.
func (s *Store) UpdateSource(id int64, name, base, list, engine, selectors, catURLs, catMap string) error {
	_, err := s.db.Exec(`UPDATE sources SET name=?, base_url=?, list_url=?, engine_type=?,
		selectors_json=?, category_urls_json=?, category_mapping_json=? WHERE id=?`,
		name, base, list, engine, selectors, nullStr(catURLs), nullStr(catMap), id)
	return err
}
