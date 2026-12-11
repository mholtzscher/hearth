package sqlite //nolint:testpackage // Tests the package constructor contract.

import (
	"strings"
	"testing"
)

// A nil completion hook is a wiring mistake, not a disabled feature: the
// constructor rejects it before any Command can commit unreported.
func TestNewDeviceRepositoryRequiresCommandCompleted(t *testing.T) {
	t.Parallel()
	defer func() {
		recovered := recover()
		message, ok := recovered.(string)
		if !ok || !strings.Contains(message, "CommandCompleted hook is required") {
			t.Fatalf("panic = %#v, want the required-hook message", recovered)
		}
	}()
	NewDeviceRepository(nil, nil, nil)
}
