//go:build integration

package db //nolint:testpackage // Migration tests require the package-private embedded migration set.

import (
	"context"
	"path/filepath"
	"testing"
)

// TestHoldEvidenceMigrationAddsOptionalJSONObject protects the ADD COLUMN
// migration for kind-specific hold cause evidence: the column is optional, accepts
// one JSON object, and a downgrade removes it without rebuilding history.
func TestHoldEvidenceMigrationAddsOptionalJSONObject(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database, err := Open(ctx, filepath.Join(t.TempDir(), "hearth.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	provider := newGooseProvider(t, database)
	if _, err = provider.UpTo(ctx, 35); err != nil {
		t.Fatal(err)
	}
	assertColumnAbsent(ctx, t, database, "automation_history", "hold_evidence_json")
	if _, err = provider.UpTo(ctx, 37); err != nil {
		t.Fatal(err)
	}
	assertColumnPresent(ctx, t, database, "automation_history", "hold_evidence_json")
	assertNoForeignKeyViolations(ctx, t, database)

	const stamp = "2026-12-09T00:00:00.000000000Z"
	insert := func(id string, evidence any) error {
		_, insertErr := database.ExecContext(ctx, `INSERT INTO automation_history (
			id, automation_id, automation_name, kind, revision, recorded_at,
			skip_matched_triggers_json, skip_reason, skip_source,
			condition_decision_json, hold_evidence_json
		) VALUES (?, 'aut_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'Hold evidence', 'skip', 1, ?,
			'[]', 'conditions_false', 'manual',
			'{"mode":"not_configured","bypass_requested":false}', ?)`, id, stamp, evidence)
		return insertErr
	}
	if err = insert("ask_01890f47-7a6b-7c4d-8e9f-0123456789a1", nil); err != nil {
		t.Fatalf("NULL hold evidence: %v", err)
	}
	if err = insert("ask_01890f47-7a6b-7c4d-8e9f-0123456789a2", `{"kind":"held_baseline"}`); err != nil {
		t.Fatalf("object hold evidence: %v", err)
	}
	for _, rejected := range []any{`[]`, `"scalar"`, `not json`} {
		if err = insert("ask_01890f47-7a6b-7c4d-8e9f-0123456789a3", rejected); err == nil {
			t.Fatalf("hold evidence %v accepted", rejected)
		}
	}
	if _, err = provider.Down(ctx); err != nil {
		t.Fatal(err)
	}
	assertColumnAbsent(ctx, t, database, "automation_history", "hold_evidence_json")
}
