package db //nolint:testpackage // Tests exercise the package-private span naming helper.

import "testing"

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
