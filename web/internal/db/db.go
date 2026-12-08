// Package db opens a pure-Go SQLite DB with WAL + busy_timeout on every connection.
package db

import (
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// Open opens path and enforces PRAGMA journal_mode=WAL, busy_timeout=5000,
// foreign_keys=ON, synchronous=NORMAL on each connection (via DSN _pragma params).
func Open(path string) (*sql.DB, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)&_pragma=synchronous(NORMAL)", path)
	d, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if err := d.Ping(); err != nil {
		return nil, err
	}
	return d, nil
}
