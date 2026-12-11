package sqlite_test

import (
	"strings"
	"testing"

	notificationssqlite "github.com/mholtzscher/hearth/internal/modules/notifications/sqlite"
)

// A nil completion hook is a wiring mistake, not a disabled feature: the
// constructor rejects it before any Attempt can commit unreported.
func TestNewRepositoryRequiresAttemptCompleted(t *testing.T) {
	t.Parallel()
	defer func() {
		recovered := recover()
		message, ok := recovered.(string)
		if !ok || !strings.Contains(message, "AttemptCompleted hook is required") {
			t.Fatalf("panic = %#v, want the required-hook message", recovered)
		}
	}()
	notificationssqlite.NewRepository(nil, nil)
}
