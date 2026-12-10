package automations

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

func decodeStrictDTO(raw []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}

type observationComparisonJSON struct {
	ValuePointer string             `json:"value_pointer"`
	Operator     ComparisonOperator `json:"operator"`
	Operand      json.RawMessage    `json:"operand"`
}

type automationStepJSON struct{ body stepJSONBody }

//sumtype:decl
type stepJSONBody interface{ isStepJSONBody() }
type subAutomationStepJSON struct {
	ID           StepID       `json:"id"`
	Kind         StepKind     `json:"kind"`
	AutomationID AutomationID `json:"automation_id"`
}
type functionStepJSON struct {
	ID                  StepID                       `json:"id"`
	Kind                StepKind                     `json:"kind"`
	AdapterID           string                       `json:"adapter_id"`
	FunctionKey         adapters.FunctionKey         `json:"function_key"`
	ContractFingerprint adapters.ContractFingerprint `json:"contract_fingerprint"`
	Arguments           json.RawMessage              `json:"arguments,omitempty"`
	ArgumentsExpr       *string                      `json:"arguments_expr,omitempty"`
}
type notificationStepJSON struct {
	ID            StepID                      `json:"id"`
	Kind          StepKind                    `json:"kind"`
	DestinationID notifications.DestinationID `json:"destination_id"`
	Title         json.RawMessage             `json:"title,omitempty"`
	TitleExpr     *string                     `json:"title_expr,omitempty"`
	Message       json.RawMessage             `json:"message,omitempty"`
	MessageExpr   *string                     `json:"message_expr,omitempty"`
}
type commandStepJSON struct {
	ID             StepID                `json:"id"`
	Kind           StepKind              `json:"kind"`
	EntityID       devices.EntityID      `json:"entity_id"`
	Operation      devices.OperationName `json:"operation"`
	Parameters     json.RawMessage       `json:"parameters,omitempty"`
	ParametersExpr *string               `json:"parameters_expr,omitempty"`
}
type ifStepJSON struct {
	ID         StepID                  `json:"id"`
	Kind       StepKind                `json:"kind"`
	Conditions automationConditionJSON `json:"conditions"`
	Then       []automationStepJSON    `json:"then"`
	Else       []automationStepJSON    `json:"else,omitempty"`
}
type chooseStepJSON struct {
	ID       StepID                       `json:"id"`
	Kind     StepKind                     `json:"kind"`
	Branches []automationChooseBranchJSON `json:"branches"`
	Default  []automationStepJSON         `json:"default,omitempty"`
}
type automationChooseBranchJSON struct {
	ID         BranchID                `json:"id"`
	Conditions automationConditionJSON `json:"conditions"`
	Steps      []automationStepJSON    `json:"steps"`
}

type delayStepJSON struct {
	ID         StepID   `json:"id"`
	Kind       StepKind `json:"kind"`
	DurationMS int64    `json:"duration_ms"`
}
type setVariablesStepJSON struct {
	ID              StepID                           `json:"id"`
	Kind            StepKind                         `json:"kind"`
	Assignments     map[VariableName]json.RawMessage `json:"assignments,omitempty"`
	AssignmentsExpr map[VariableName]string          `json:"assignments_expr,omitempty"`
}
type readStateStepJSON struct {
	ID            StepID                  `json:"id"`
	Kind          StepKind                `json:"kind"`
	EntityID      devices.EntityID        `json:"entity_id"`
	Pointer       string                  `json:"value_pointer"`
	MaxAgeSeconds *int64                  `json:"max_age_seconds,omitempty"`
	OnUnusable    ReadStateUnusablePolicy `json:"on_unusable,omitempty"`
}

func (setVariablesStepJSON) isStepJSONBody()  {}
func (subAutomationStepJSON) isStepJSONBody() {}
func (readStateStepJSON) isStepJSONBody()     {}

func (commandStepJSON) isStepJSONBody()                       {}
func (notificationStepJSON) isStepJSONBody()                  {}
func (functionStepJSON) isStepJSONBody()                      {}
func (ifStepJSON) isStepJSONBody()                            {}
func (chooseStepJSON) isStepJSONBody()                        {}
func (delayStepJSON) isStepJSONBody()                         {}
func (value automationStepJSON) MarshalJSON() ([]byte, error) { return json.Marshal(value.body) }

//nolint:funlen // Explicit dispatch keeps the closed wire variants visible.
func (value *automationStepJSON) UnmarshalJSON(raw []byte) error {
	var label struct {
		Kind StepKind `json:"kind"`
	}
	if err := json.Unmarshal(raw, &label); err != nil {
		return err
	}
	switch label.Kind {
	case StepKindSubAutomation:
		var body subAutomationStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case StepKindSetVariables:
		var body setVariablesStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case StepKindReadState:
		var body readStateStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case StepKindFunction:
		var body functionStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case StepKindNotification:
		var body notificationStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case StepKindCommand:
		var body commandStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case StepKindIf:
		var body ifStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case StepKindChoose:
		var body chooseStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case StepKindDelay:
		var body delayStepJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	default:
		return fmt.Errorf("%w: unsupported Step kind", ErrInvalidAutomation)
	}
	return nil
}

func encodeAutomationSteps(steps []Step) []automationStepJSON {
	if steps == nil {
		return nil
	}
	encoded := make([]automationStepJSON, 0, len(steps))
	for _, step := range steps {
		encoded = append(encoded, encodeAutomationStep(step))
	}
	return encoded
}
func encodeAutomationStep(step Step) automationStepJSON {
	switch body := step.Body.(type) {
	case SubAutomationStep:
		return automationStepJSON{
			body: subAutomationStepJSON{ID: step.ID, Kind: StepKindSubAutomation, AutomationID: body.AutomationID},
		}
	case SetVariablesStep:
		literals, expressions := encodeVariableFields(body.Assignments)
		return automationStepJSON{
			body: setVariablesStepJSON{
				ID:              step.ID,
				Kind:            StepKindSetVariables,
				Assignments:     literals,
				AssignmentsExpr: expressions,
			},
		}
	case ReadStateStep:
		return automationStepJSON{body: readStateStepJSON{ID: step.ID, Kind: StepKindReadState, EntityID: body.EntityID,
			Pointer: body.Pointer, MaxAgeSeconds: body.MaxAgeSeconds, OnUnusable: body.OnUnusable}}
	case FunctionStep:
		literal, source := encodeValueFields(body.Arguments)
		return automationStepJSON{body: functionStepJSON{ID: step.ID, Kind: StepKindFunction,
			AdapterID: body.AdapterID, FunctionKey: body.FunctionKey,
			ContractFingerprint: body.ContractFingerprint, Arguments: literal, ArgumentsExpr: source}}
	case NotificationStep:
		title, titleExpr := encodeValueFields(body.Title)
		message, messageExpr := encodeValueFields(body.Message)
		return automationStepJSON{body: notificationStepJSON{
			ID:            step.ID,
			Kind:          StepKindNotification,
			DestinationID: body.DestinationID,
			Title:         title,
			TitleExpr:     titleExpr,
			Message:       message,
			MessageExpr:   messageExpr,
		}}
	case CommandStep:
		literal, source := encodeValueFields(body.Parameters)
		return automationStepJSON{
			body: commandStepJSON{
				ID:             step.ID,
				Kind:           StepKindCommand,
				EntityID:       body.EntityID,
				Operation:      body.OperationName,
				Parameters:     literal,
				ParametersExpr: source,
			},
		}
	case IfStep:
		return automationStepJSON{
			body: ifStepJSON{
				ID:         step.ID,
				Kind:       StepKindIf,
				Conditions: encodeAutomationCondition(body.Conditions),
				Then:       encodeAutomationSteps(body.Then),
				Else:       encodeAutomationSteps(body.Else),
			},
		}
	case ChooseStep:
		branches := make([]automationChooseBranchJSON, 0, len(body.Branches))
		for _, branch := range body.Branches {
			branches = append(
				branches,
				automationChooseBranchJSON{
					ID:         branch.ID,
					Conditions: encodeAutomationCondition(branch.Conditions),
					Steps:      encodeAutomationSteps(branch.Steps),
				},
			)
		}
		return automationStepJSON{
			body: chooseStepJSON{
				ID:       step.ID,
				Kind:     StepKindChoose,
				Branches: branches,
				Default:  encodeAutomationSteps(body.Default),
			},
		}
	case DelayStep:
		return automationStepJSON{body: delayStepJSON{ID: step.ID, Kind: StepKindDelay, DurationMS: body.DurationMS}}
	default:
		panic("invalid normalized Step body")
	}
}
func decodeAutomationSteps(steps []automationStepJSON) []Step {
	if steps == nil {
		return nil
	}
	decoded := make([]Step, 0, len(steps))
	for _, value := range steps {
		decoded = append(decoded, automationStepFromJSON(value))
	}
	return decoded
}
func automationStepFromJSON(value automationStepJSON) Step {
	switch body := value.body.(type) {
	case subAutomationStepJSON:
		return Step{ID: body.ID, Body: SubAutomationStep{AutomationID: body.AutomationID}}
	case setVariablesStepJSON:
		return Step{
			ID:   body.ID,
			Body: SetVariablesStep{Assignments: decodeVariableFields(body.Assignments, body.AssignmentsExpr)},
		}
	case readStateStepJSON:
		return Step{
			ID: body.ID,
			Body: ReadStateStep{
				EntityID:      body.EntityID,
				Pointer:       body.Pointer,
				MaxAgeSeconds: body.MaxAgeSeconds,
				OnUnusable:    body.OnUnusable,
			},
		}
	case functionStepJSON:
		return Step{ID: body.ID, Body: FunctionStep{
			AdapterID:           body.AdapterID,
			FunctionKey:         body.FunctionKey,
			ContractFingerprint: body.ContractFingerprint,
			Arguments:           decodeValueFields(body.Arguments, body.ArgumentsExpr),
		}}
	case notificationStepJSON:
		return Step{
			ID: body.ID,
			Body: NotificationStep{
				DestinationID: body.DestinationID,
				Title:         decodeValueFields(body.Title, body.TitleExpr),
				Message:       decodeValueFields(body.Message, body.MessageExpr),
			},
		}
	case commandStepJSON:
		return Step{
			ID: body.ID,
			Body: CommandStep{
				EntityID:      body.EntityID,
				OperationName: body.Operation,
				Parameters:    decodeValueFields(body.Parameters, body.ParametersExpr),
			},
		}
	case ifStepJSON:
		return Step{
			ID: body.ID,
			Body: IfStep{
				Conditions: automationConditionFromJSON(body.Conditions),
				Then:       decodeAutomationSteps(body.Then),
				Else:       decodeAutomationSteps(body.Else),
			},
		}
	case chooseStepJSON:
		branches := make([]ChooseBranch, 0, len(body.Branches))
		for _, branch := range body.Branches {
			branches = append(
				branches,
				ChooseBranch{
					ID:         branch.ID,
					Conditions: automationConditionFromJSON(branch.Conditions),
					Steps:      decodeAutomationSteps(branch.Steps),
				},
			)
		}
		return Step{ID: body.ID, Body: ChooseStep{Branches: branches, Default: decodeAutomationSteps(body.Default)}}
	case delayStepJSON:
		return Step{ID: body.ID, Body: DelayStep{DurationMS: body.DurationMS}}
	default:
		panic("invalid validated Step DTO")
	}
}

type automationTriggerJSON struct{ body triggerJSONBody }

//sumtype:decl
type triggerJSONBody interface{ isTriggerJSONBody() }
type observationTriggerJSON struct {
	ID                  TriggerID                        `json:"id"`
	Kind                TriggerKind                      `json:"kind"`
	EntityID            devices.EntityID                 `json:"entity_id"`
	Dispositions        []devices.ObservationDisposition `json:"dispositions"`
	PreviousComparisons []observationComparisonJSON      `json:"previous_comparisons,omitempty"`
	Comparisons         []observationComparisonJSON      `json:"comparisons"`
}
type entityEventTriggerJSON struct {
	ID        TriggerID               `json:"id"`
	Kind      TriggerKind             `json:"kind"`
	EntityID  devices.EntityID        `json:"entity_id"`
	EventName devices.EntityEventName `json:"event_name"`
}
type heldStateTriggerJSON struct {
	ID          TriggerID                   `json:"id"`
	Kind        TriggerKind                 `json:"kind"`
	EntityID    devices.EntityID            `json:"entity_id"`
	Comparisons []observationComparisonJSON `json:"comparisons"`
	ForSeconds  int64                       `json:"for_seconds"`
}
type heldAvailabilityTriggerJSON struct {
	ID         TriggerID                          `json:"id"`
	Kind       TriggerKind                        `json:"kind"`
	EntityID   devices.EntityID                   `json:"entity_id"`
	Statuses   []devices.EntityAvailabilityStatus `json:"statuses"`
	ForSeconds int64                              `json:"for_seconds"`
}
type heldBaselineTriggerJSON struct {
	ID         TriggerID         `json:"id"`
	Kind       TriggerKind       `json:"kind"`
	EntityID   devices.EntityID  `json:"entity_id"`
	Pointer    string            `json:"value_pointer"`
	Direction  BaselineDirection `json:"direction"`
	Deviations float64           `json:"deviations"`
	ForSeconds int64             `json:"for_seconds"`
}
type cronTriggerJSON struct {
	ID         TriggerID   `json:"id"`
	Kind       TriggerKind `json:"kind"`
	Expression string      `json:"expression"`
}

func (observationTriggerJSON) isTriggerJSONBody()      {}
func (entityEventTriggerJSON) isTriggerJSONBody()      {}
func (heldStateTriggerJSON) isTriggerJSONBody()        {}
func (heldAvailabilityTriggerJSON) isTriggerJSONBody() {}
func (heldBaselineTriggerJSON) isTriggerJSONBody()     {}
func (cronTriggerJSON) isTriggerJSONBody()             {}

func (value automationTriggerJSON) MarshalJSON() ([]byte, error) { return json.Marshal(value.body) }

//nolint:dupl // The closed Trigger and Condition discriminators stay explicit.
func (value *automationTriggerJSON) UnmarshalJSON(raw []byte) error {
	var label struct {
		Kind TriggerKind `json:"kind"`
	}
	if err := json.Unmarshal(raw, &label); err != nil {
		return err
	}
	switch label.Kind {
	case TriggerKindObservation:
		var body observationTriggerJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case TriggerKindEntityEvent:
		var body entityEventTriggerJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case TriggerKindHeldState:
		var body heldStateTriggerJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case TriggerKindHeldAvailability:
		var body heldAvailabilityTriggerJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case TriggerKindHeldBaseline:
		var body heldBaselineTriggerJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	case TriggerKindCron:
		var body cronTriggerJSON
		if err := decodeStrictDTO(raw, &body); err != nil {
			return err
		}
		value.body = body
	default:
		return fmt.Errorf("%w: unsupported Trigger kind", ErrInvalidAutomation)
	}
	return nil
}
func encodeComparisons(comparisons []ObservationComparison) []observationComparisonJSON {
	encoded := make([]observationComparisonJSON, 0, len(comparisons))
	for _, comparison := range comparisons {
		encoded = append(
			encoded,
			observationComparisonJSON{
				ValuePointer: comparison.Pointer,
				Operator:     comparison.Operator,
				Operand:      comparison.Operand,
			},
		)
	}
	return encoded
}
func decodeComparisons(comparisons []observationComparisonJSON) []ObservationComparison {
	decoded := make([]ObservationComparison, 0, len(comparisons))
	for _, comparison := range comparisons {
		decoded = append(
			decoded,
			ObservationComparison{
				Pointer:  comparison.ValuePointer,
				Operator: comparison.Operator,
				Operand:  comparison.Operand,
			},
		)
	}
	return decoded
}
func encodeAutomationTrigger(trigger Trigger) automationTriggerJSON {
	switch body := trigger.Body.(type) {
	case ObservationTrigger:
		return automationTriggerJSON{
			body: observationTriggerJSON{
				ID:                  trigger.ID,
				Kind:                TriggerKindObservation,
				EntityID:            body.EntityID,
				Dispositions:        body.Dispositions,
				PreviousComparisons: encodeComparisons(body.PreviousComparisons),
				Comparisons:         encodeComparisons(body.Comparisons),
			},
		}
	case EntityEventTrigger:
		return automationTriggerJSON{
			body: entityEventTriggerJSON{
				ID:        trigger.ID,
				Kind:      TriggerKindEntityEvent,
				EntityID:  body.EntityID,
				EventName: body.EventName,
			},
		}
	case HeldStateTrigger:
		return automationTriggerJSON{
			body: heldStateTriggerJSON{
				ID:          trigger.ID,
				Kind:        TriggerKindHeldState,
				EntityID:    body.EntityID,
				Comparisons: encodeComparisons(body.Comparisons),
				ForSeconds:  body.ForSeconds,
			},
		}
	case HeldAvailabilityTrigger:
		return automationTriggerJSON{
			body: heldAvailabilityTriggerJSON{
				ID:         trigger.ID,
				Kind:       TriggerKindHeldAvailability,
				EntityID:   body.EntityID,
				Statuses:   body.Statuses,
				ForSeconds: body.ForSeconds,
			},
		}
	case HeldBaselineTrigger:
		return automationTriggerJSON{
			body: heldBaselineTriggerJSON{
				ID:         trigger.ID,
				Kind:       TriggerKindHeldBaseline,
				EntityID:   body.EntityID,
				Pointer:    body.Pointer,
				Direction:  body.Direction,
				Deviations: body.Deviations,
				ForSeconds: body.ForSeconds,
			},
		}
	case CronTrigger:
		return automationTriggerJSON{
			body: cronTriggerJSON{ID: trigger.ID, Kind: TriggerKindCron, Expression: body.Expression},
		}
	default:
		panic("invalid normalized Trigger body")
	}
}
func automationTriggerFromJSON(value automationTriggerJSON) Trigger {
	switch body := value.body.(type) {
	case observationTriggerJSON:
		return Trigger{
			ID: body.ID,
			Body: ObservationTrigger{
				EntityID:            body.EntityID,
				Dispositions:        body.Dispositions,
				PreviousComparisons: decodeComparisons(body.PreviousComparisons),
				Comparisons:         decodeComparisons(body.Comparisons),
			},
		}
	case entityEventTriggerJSON:
		return Trigger{ID: body.ID, Body: EntityEventTrigger{EntityID: body.EntityID, EventName: body.EventName}}
	case heldStateTriggerJSON:
		return Trigger{
			ID: body.ID,
			Body: HeldStateTrigger{
				EntityID:    body.EntityID,
				Comparisons: decodeComparisons(body.Comparisons),
				ForSeconds:  body.ForSeconds,
			},
		}
	case heldAvailabilityTriggerJSON:
		return Trigger{
			ID: body.ID,
			Body: HeldAvailabilityTrigger{
				EntityID:   body.EntityID,
				Statuses:   body.Statuses,
				ForSeconds: body.ForSeconds,
			},
		}
	case heldBaselineTriggerJSON:
		return Trigger{
			ID: body.ID,
			Body: HeldBaselineTrigger{
				EntityID:   body.EntityID,
				Pointer:    body.Pointer,
				Direction:  body.Direction,
				Deviations: body.Deviations,
				ForSeconds: body.ForSeconds,
			},
		}
	case cronTriggerJSON:
		return Trigger{ID: body.ID, Body: CronTrigger{Expression: body.Expression}}
	default:
		panic("invalid validated Trigger DTO")
	}
}
