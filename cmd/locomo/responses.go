package main

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// All routers in the benchmark process share the same response cache.
var responses *sql.DB

func openResponses() (*sql.DB, error) {
	if err := os.MkdirAll(".locomo", 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:.locomo/responses.sqlite?_pragma=busy_timeout(30000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("CREATE TABLE IF NOT EXISTS responses (key TEXT PRIMARY KEY, value BLOB NOT NULL) WITHOUT ROWID"); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func readResponse(path string) ([]byte, error) {
	if responses != nil {
		var value []byte
		err := responses.QueryRow("SELECT value FROM responses WHERE key=?", strings.TrimSuffix(filepath.Base(path), ".json")).Scan(&value)
		if !errors.Is(err, sql.ErrNoRows) {
			return value, err
		}
	}
	return os.ReadFile(path)
}

func writeResponse(path string, value []byte) error {
	if responses == nil {
		return os.WriteFile(path, value, 0600)
	}
	_, err := responses.Exec("INSERT INTO responses(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", strings.TrimSuffix(filepath.Base(path), ".json"), value)
	return err
}
