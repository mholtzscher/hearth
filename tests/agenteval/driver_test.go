package agenteval //nolint:testpackage // Checks the private worker path selection used by comparisons.

import (
	"os"
	"path/filepath"
	"testing"
)

// Historical comparisons build workers from old revisions. Prefer the current
// location when a checkout has it and fall back to the original command path
// otherwise, so both new and pre-move refs remain comparable.
func TestWorkerPackagePathPrefersCurrentLayoutAndFallsBack(t *testing.T) {
	t.Parallel()
	checkout := t.TempDir()
	if got := workerPackagePath(checkout); got != "./internal/cmd/agenteval" {
		t.Fatalf("legacy checkout worker path = %q", got)
	}
	current := filepath.Join(checkout, "tests", "agenteval", "cmd", "agenteval")
	if err := os.MkdirAll(current, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := workerPackagePath(checkout); got != "./tests/agenteval/cmd/agenteval" {
		t.Fatalf("current checkout worker path = %q", got)
	}
}
