// Package testdb owns the second SQLite connection used only by regression tests.
package testdb

import (
	"context"
	"database/sql"
	"net/url"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

type Writer struct {
	db   *sql.DB
	conn *sql.Conn
}

func Open(t *testing.T, path string) *Writer {
	t.Helper()
	abs, err := filepath.Abs(path)
	if err != nil {
		t.Fatal(err)
	}
	dsn := (&url.URL{
		Scheme: "file",
		Path:   filepath.ToSlash(abs),
	}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		t.Fatalf("fixture open failed: %v", err)
	}
	db.SetMaxOpenConns(1)
	conn, err := db.Conn(context.Background())
	if err != nil {
		_ = db.Close()
		t.Fatalf("fixture conn failed: %v", err)
	}
	w := &Writer{db: db, conn: conn}
	t.Cleanup(w.Close)
	return w
}

func (w *Writer) Exec(t *testing.T, query string) {
	t.Helper()
	if _, err := w.conn.ExecContext(context.Background(), query); err != nil {
		t.Fatal(err)
	}
}

func (w *Writer) Close() {
	if w.conn != nil {
		_ = w.conn.Close()
		w.conn = nil
	}
	if w.db != nil {
		_ = w.db.Close()
		w.db = nil
	}
}
