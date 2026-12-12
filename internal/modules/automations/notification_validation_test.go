package automations_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

// Lookup outages must retain their operational identity and never become invalid input;
// neither create nor replace may persist a definition whose references could not be checked.
func TestServiceNotificationLookupErrorsPreserveClassificationBeforeWrites(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		err     error
		invalid bool
	}{
		{"missing destination", fmt.Errorf("lookup: %w", notifications.ErrDestinationNotFound), true},
		{"invalid destination", fmt.Errorf("lookup: %w", notifications.ErrInvalidInput), true},
		{"storage outage", errors.New("storage unavailable"), false},
		{"canceled lookup", context.Canceled, false},
		{"lookup deadline", context.DeadlineExceeded, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			repository := &referenceValidationWrites{}
			dependencies := runtimeTestDependencies()
			dependencies.Notifications = &definitionNotifications{lookupErr: test.err}
			service := automations.NewService(repository, newScriptedDevices(), dependencies)
			definition := branchingFixture(t)
			definition.Steps = []automations.Step{notificationNode("notify")}
			_, createErr := service.CreateAutomation(t.Context(), definition)
			_, replaceErr := service.ReplaceAutomation(
				t.Context(),
				"aut_01980000-0000-7000-8000-000000000001",
				1,
				definition,
			)
			for _, err := range []error{createErr, replaceErr} {
				if !errors.Is(err, test.err) || errors.Is(err, automations.ErrInvalidAutomation) != test.invalid {
					t.Fatalf("lookup error classification = %v; invalid = %t", err, test.invalid)
				}
			}
			if repository.writes != 0 {
				t.Fatal("failed lookup reached persistence")
			}
		})
	}
}
