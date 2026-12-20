//go:build integration

package db_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/platform/db"
)

func TestOpenConfiguresWALWithNormalSync(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database, err := db.Open(ctx, filepath.Join(t.TempDir(), "hearth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	var journal string
	if err = database.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err != nil {
		t.Fatal(err)
	}
	if journal != "wal" {
		t.Errorf("journal_mode = %q, want wal", journal)
	}
	var synchronous int
	if err = database.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous); err != nil {
		t.Fatal(err)
	}
	if synchronous != 1 {
		t.Errorf("synchronous = %d, want 1 (NORMAL)", synchronous)
	}
}

func BenchmarkSQLiteWALCommit(b *testing.B) {
	for _, mode := range []string{"FULL", "NORMAL"} {
		b.Run(mode, func(b *testing.B) {
			benchmarkWALCommit(b, mode)
		})
	}
}

func benchmarkWALCommit(b *testing.B, mode string) {
	ctx := b.Context()
	database, err := db.Open(ctx, filepath.Join(b.TempDir(), "hearth.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer database.Close()

	conn, err := database.Conn(ctx)
	if err != nil {
		b.Fatal(err)
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "PRAGMA synchronous="+mode); err != nil {
		b.Fatal(err)
	}
	if _, err = conn.ExecContext(ctx, "CREATE TABLE events (id INTEGER PRIMARY KEY)"); err != nil {
		b.Fatal(err)
	}

	for b.Loop() {
		tx, beginErr := conn.BeginTx(ctx, nil)
		if beginErr != nil {
			b.Fatal(beginErr)
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO events DEFAULT VALUES"); err != nil {
			_ = tx.Rollback()
			b.Fatal(err)
		}
		if err = tx.Commit(); err != nil {
			b.Fatal(err)
		}
	}
}

func TestOpenReadOnlyDuringWrite(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "wal.db")
	writer, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err = writer.ExecContext(ctx, "CREATE TABLE sample (id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	reader, err := db.OpenReadOnly(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	var journal string
	if err = reader.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&journal); err != nil || journal != "wal" {
		t.Fatalf("journal_mode = %q, err = %v", journal, err)
	}
	var queryOnly int
	if err = reader.QueryRowContext(ctx, "PRAGMA query_only").Scan(&queryOnly); err != nil || queryOnly != 1 {
		t.Fatalf("query_only = %d, err = %v", queryOnly, err)
	}
	const insert = "INSERT INTO sample VALUES (1)"
	if _, err = reader.ExecContext(ctx, insert); err == nil {
		t.Fatal("reader accepted a write")
	}
	tx, err := writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, insert); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		conn, connErr := reader.Conn(ctx)
		if connErr != nil {
			t.Fatal(connErr)
		}
		t.Cleanup(func() { _ = conn.Close() })
		var count int
		if err = conn.QueryRowContext(ctx, "SELECT count(*) FROM sample").Scan(&count); err != nil || count != 0 {
			t.Fatalf("visible rows = %d, err = %v", count, err)
		}
	}
}

func TestOpenReadOnlyRequiresExistingFile(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "missing.db")
	for _, name := range []string{
		path, ":memory:", " :memory:?cache=shared ", "file::memory:?cache=shared", "file:test?cache=shared&mode=memory",
	} {
		reader, err := db.OpenReadOnly(t.Context(), name)
		if err == nil {
			_ = reader.Close()
			t.Errorf("OpenReadOnly(%q) succeeded", name)
		}
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat missing database: %v, want file not found", err)
	}
}

func TestOpenReadOnlyPreservesPathQuery(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dsn := filepath.Join(t.TempDir(), "query.db") + "?cache=shared"
	writer, err := db.Open(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if _, err = writer.ExecContext(
		ctx,
		"CREATE TABLE sample (id INTEGER); INSERT INTO sample VALUES (42)",
	); err != nil {
		t.Fatal(err)
	}
	reader, err := db.OpenReadOnly(ctx, dsn)
	if err != nil {
		t.Fatalf("OpenReadOnly(%q): %v", dsn, err)
	}
	defer reader.Close()
	var id int
	if err = reader.QueryRowContext(ctx, "SELECT id FROM sample").Scan(&id); err != nil || id != 42 {
		t.Fatalf("id = %d, err = %v", id, err)
	}
}
