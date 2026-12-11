package sqlite_test

import (
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
)

// A nil completion hook is a wiring mistake, not a disabled feature: the
// constructor rejects it before any Run can commit unreported.
func TestNewAutomationRepositoryRequiresRunCompleted(t *testing.T) {
	t.Parallel()
	defer func() {
		recovered := recover()
		message, ok := recovered.(string)
		if !ok || !strings.Contains(message, "RunCompleted hook is required") {
			t.Fatalf("panic = %#v, want the required-hook message", recovered)
		}
	}()
	automationssqlite.NewAutomationRepository(nil, automations.Dependencies{}, nil)
}
