package automations_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestDefinitionReferenceFailureClassification(t *testing.T) {
	t.Parallel()
	for _, reference := range []string{
		"observation", "held_state", "sequence", "entity_event", "literal_command", "expression_command",
		"condition", "read_state",
	} {
		for _, failure := range []struct {
			name    string
			cause   error
			invalid bool
		}{
			{"missing", devices.ErrEntityNotFound, true},
			{"unsupported", invalidReferenceClass(reference), true},
			{"read failed", errors.New("private dependency failure"), false},
			{"canceled", context.Canceled, false},
			{"deadline", context.DeadlineExceeded, false},
		} {
			t.Run(reference+"/"+failure.name, func(t *testing.T) {
				t.Parallel()
				checkDefinitionReferenceFailure(t, reference, failure.cause, failure.invalid)
			})
		}
	}
}

func checkDefinitionReferenceFailure(t *testing.T, reference string, cause error, invalid bool) {
	t.Helper()
	for _, operation := range []string{"create", "replace"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			definition, stub := failingReferenceDefinition(t, reference, fmt.Errorf("dependency: %w", cause))
			repository := &referenceValidationWrites{}
			service := automations.NewService(repository, stub, automations.Dependencies{})
			var err error
			if operation == "create" {
				_, err = service.CreateAutomation(t.Context(), definition)
			} else {
				_, err = service.ReplaceAutomation(
					t.Context(),
					"aut_01980000-0000-7000-8000-000000000001",
					1,
					definition,
				)
			}
			if reference == "entity_event" && len(stub.observationCalls) != 1 {
				t.Fatalf("observation validation before event rejection = %v", stub.observationCalls)
			}
			if !errors.Is(err, cause) {
				t.Fatalf("lost dependency error: %v", err)
			}
			if errors.Is(err, automations.ErrInvalidAutomation) != invalid {
				t.Fatalf(
					"invalid classification = %t, want %t: %v",
					errors.Is(err, automations.ErrInvalidAutomation),
					invalid,
					err,
				)
			}
			if repository.writes != 0 {
				t.Fatalf("failed validation reached persistence: %d writes", repository.writes)
			}
		})
	}
}

func invalidReferenceClass(reference string) error {
	switch reference {
	case "literal_command", "expression_command":
		return devices.ErrInvalidCommand
	case "condition", "read_state":
		return devices.ErrAutomationConditionEntity
	default:
		return devices.ErrAutomationTriggerSource
	}
}

func failingReferenceDefinition(
	t *testing.T,
	reference string,
	cause error,
) (automations.Definition, *stubAutomationDevices) {
	t.Helper()
	definition := validDomainDefinition(t)
	stub := &stubAutomationDevices{}
	entityID := newEntityID(t)
	switch reference {
	case "observation":
		stub.observationError = cause
	case "sequence":
		definition = sequenceDefinition(t, 2)
		stub.observationError = cause
	case "held_state":
		definition.Triggers[0].Body = automations.HeldStateTrigger{
			EntityID:   entityID,
			ForSeconds: 1,
			Comparisons: []automations.ObservationComparison{
				{Operator: automations.ComparisonEqual, Operand: []byte("true")},
			},
		}
		stub.observationError = cause
	case "entity_event":
		definition.Triggers = append(definition.Triggers, automations.Trigger{
			ID: "press", Body: automations.EntityEventTrigger{EntityID: entityID, EventName: "pressed"},
		})
		stub.entityEventError = cause
	case "literal_command":
		stub.commandError = cause
	case "expression_command":
		body := definition.Steps[0].Body.(automations.CommandStep)
		body.Parameters = automations.ValueBinding{Body: automations.ExpressionValue{Source: `{"value": true}`}}
		definition.Steps[0].Body = body
		stub.commandError = cause
	case "condition":
		definition.Conditions = &automations.Condition{ID: "ready", Body: automations.EntityStateCondition{
			EntityID: entityID, Operator: automations.ComparisonEqual, Operand: []byte("true"),
		}}
		stub.conditionError = cause
	case "read_state":
		definition.Steps[0].Body = automations.ReadStateStep{EntityID: entityID}
		stub.conditionError = cause
	default:
		t.Fatalf("unknown reference fixture %q", reference)
	}
	return definition, stub
}

type referenceValidationWrites struct {
	automations.Repository

	writes int
}

func (repository *referenceValidationWrites) CreateAutomation(
	context.Context,
	automations.Definition,
) (automations.Record, error) {
	repository.writes++
	return automations.Record{}, errors.New("unexpected definition write")
}

func (repository *referenceValidationWrites) ReplaceAutomation(
	context.Context,
	automations.AutomationID,
	int64,
	automations.Definition,
) (automations.Record, error) {
	repository.writes++
	return automations.Record{}, errors.New("unexpected definition write")
}

func TestServiceCreateAutomationRejectsPointerOutsideCurrentObservationValue(t *testing.T) {
	t.Parallel()
	definition := validDomainDefinition(t)
	observationBody := definition.Triggers[0].Body.(automations.ObservationTrigger)
	observationBody.Comparisons[0].Pointer = "/state/value"
	definition.Triggers[0].Body = observationBody
	stub := &stubAutomationDevices{observationValue: devices.Value(`21600`)}
	repository := &referenceValidationWrites{}
	service := automations.NewService(repository, stub, automations.Dependencies{})

	_, err := service.CreateAutomation(t.Context(), definition)
	if !errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("error = %v, want ErrInvalidAutomation", err)
	}
	if repository.writes != 0 || !slices.Equal(stub.observationPointers, []string{"/state/value"}) {
		t.Fatalf("writes = %d, pointers = %v", repository.writes, stub.observationPointers)
	}
	if !strings.Contains(err.Error(), "use an empty value_pointer for a scalar") {
		t.Fatalf("error = %v, want scalar pointer guidance", err)
	}
}

func TestServiceRequiresDeviceValidation(t *testing.T) {
	t.Parallel()
	repository := &referenceValidationWrites{}
	service := automations.NewService(repository, nil, automations.Dependencies{})
	_, err := service.CreateAutomation(t.Context(), validDomainDefinition(t))
	if err == nil || errors.Is(err, automations.ErrInvalidAutomation) || repository.writes != 0 {
		t.Fatalf(
			"error = %v, writes = %d, want internal configuration failure before persistence",
			err,
			repository.writes,
		)
	}
}

func TestServiceCreateAutomationRejectsInvalidDefinition(t *testing.T) {
	t.Parallel()
	stub := &stubAutomationDevices{}
	for name, validator := range map[string]automations.AutomationDevices{"configured": stub, "missing": nil} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repository := &referenceValidationWrites{}
			service := automations.NewService(repository, validator, automations.Dependencies{})
			definition := validDomainDefinition(t)
			definition.Steps = nil
			_, err := service.CreateAutomation(t.Context(), definition)
			if !errors.Is(err, automations.ErrInvalidAutomation) || repository.writes != 0 {
				t.Fatalf("error = %v, writes = %d, want structural rejection", err, repository.writes)
			}
			if validator != nil && (len(stub.observationCalls)+len(stub.entityEventCalls)+
				len(stub.commandCalls)+len(stub.conditionCalls) != 0) {
				t.Fatalf("invalid definition reached Devices: %+v", stub)
			}
		})
	}
}
