package sqlite_test

import (
	"strings"
	"testing"

	adapterssqlite "github.com/mholtzscher/hearth/internal/modules/adapters/sqlite"
)

// A nil completion hook is a wiring mistake, not a disabled feature: the
// constructor rejects it before any Invocation can commit unreported.
func TestNewAdapterRepositoryRequiresInvocationCompleted(t *testing.T) {
	t.Parallel()
	defer func() {
		recovered := recover()
		message, ok := recovered.(string)
		if !ok || !strings.Contains(message, "InvocationCompleted hook is required") {
			t.Fatalf("panic = %#v, want the required-hook message", recovered)
		}
	}()
	adapterssqlite.NewAdapterRepository(nil, nil)
}
