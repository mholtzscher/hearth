package db //nolint:testpackage // Tests exercise package-private span helpers.

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"testing"
)

// This test protects SQLite span names: sqlc statements are named by their
// query, and other SQL falls back to the database/sql method.
func TestSQLCQueryName(t *testing.T) {
	t.Parallel()
	tests := []struct {
		query string
		want  string
	}{
		{query: "-- name: CreateCommand :exec\nINSERT INTO commands (id) VALUES (?)", want: "CreateCommand"},
		{query: "\n  -- name: GetEntity :one\nSELECT 1", want: "GetEntity"},
		{query: "SELECT id FROM entities WHERE id = ?", want: ""},
		{query: "-- a handwritten comment\nSELECT 1", want: ""},
	}
	for _, test := range tests {
		if got := sqlcQueryName(test.query); got != test.want {
			t.Errorf("sqlcQueryName(%q) = %q, want %q", test.query, got, test.want)
		}
	}
}

// This test protects failed-statement spans: SQLite failures get a fixed
// error.type naming their class, and a skipped driver path records nothing.
func TestSpanErrorAttributesNameSQLiteFailures(t *testing.T) {
	t.Parallel()
	conn, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err = conn.ExecContext(
		t.Context(),
		"CREATE TABLE t (x INTEGER UNIQUE); INSERT INTO t VALUES (1)",
	); err != nil {
		t.Fatal(err)
	}
	_, constraintErr := conn.ExecContext(t.Context(), "INSERT INTO t VALUES (1)")
	_, syntaxErr := conn.ExecContext(t.Context(), "NOT SQL")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{constraintErr, "sqlite_constraint"},
		{syntaxErr, "sqlite_error"},
		{context.Canceled, "canceled"},
		{driver.ErrSkip, ""},
	} {
		got := ""
		if attrs := spanErrorAttributes(tc.err); len(attrs) == 1 {
			got = attrs[0].Value.AsString()
		}
		if got != tc.want {
			t.Errorf("spanErrorAttributes(%T) = %q, want %q", tc.err, got, tc.want)
		}
	}
}
