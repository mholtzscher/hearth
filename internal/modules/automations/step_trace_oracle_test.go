package automations_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

type stepTraceWorkload struct {
	definition   automations.Definition
	selected     map[string][]string
	commandOrder []string
	commands     []string
	unselected   []string
	want         stepTraceEffects
}

type stepTraceEffects struct {
	Commands      int `json:"commands"`
	Delays        int `json:"delays"`
	Notifications int `json:"notifications"`
	Functions     int `json:"functions"`
	Branches      int `json:"branches"`
}

type stepTraceEvidenceRow struct {
	table  string
	values map[string]string
	bytes  int64
}

func hasUnifiedStepTraceEvidence(rows []stepTraceEvidenceRow) bool {
	for _, row := range rows {
		if row.table == "automation_step_executions" {
			return true
		}
	}
	return false
}

func stepTraceEvidenceKind(row stepTraceEvidenceRow, unified bool) string {
	if unified {
		kind := row.values["kind"]
		if kind == "if" || kind == "choose" {
			return "branch"
		}
		return kind
	}
	switch row.table {
	case "automation_run_steps":
		return "command"
	case "automation_run_delays":
		return "delay"
	case "automation_run_notifications":
		return "notification"
	case "automation_run_functions":
		return "function"
	case "automation_run_branch_decisions":
		return "branch"
	default:
		return ""
	}
}

func verifyStepTraceExternalCalls(
	workload stepTraceWorkload,
	rows []stepTraceEvidenceRow,
	commands []devices.CommandInput,
	functions []adapters.ReservedInvokeInput,
	attempts []notifications.Attempt,
) error {
	steps, err := stepTraceDefinitionSteps(workload.definition.Steps)
	if err != nil {
		return err
	}
	evidence, err := stepTraceRowsByKind(rows)
	if err != nil {
		return err
	}
	if commandErr := verifyStepTraceCommands(workload, steps, evidence, commands); commandErr != nil {
		return commandErr
	}
	if notificationErr := verifyStepTraceNotifications(workload, steps, evidence, attempts); notificationErr != nil {
		return notificationErr
	}
	return verifyStepTraceFunctions(workload, steps, evidence, functions)
}

func stepTraceDefinitionSteps(steps []automations.Step) (map[string]automations.Step, error) {
	result := make(map[string]automations.Step)
	if err := addStepTraceDefinitionSteps(result, steps); err != nil {
		return nil, err
	}
	return result, nil
}

func addStepTraceDefinitionSteps(result map[string]automations.Step, steps []automations.Step) error {
	for _, step := range steps {
		id := string(step.ID)
		if _, exists := result[id]; exists {
			return fmt.Errorf("duplicate definition Step %q", id)
		}
		result[id] = step
		for _, nested := range stepTraceNestedSequences(step) {
			if err := addStepTraceDefinitionSteps(result, nested); err != nil {
				return err
			}
		}
	}
	return nil
}

func stepTraceNestedSequences(step automations.Step) [][]automations.Step {
	switch body := step.Body.(type) {
	case automations.IfStep:
		return [][]automations.Step{body.Then, body.Else}
	case automations.ChooseStep:
		sequences := make([][]automations.Step, 0, len(body.Branches)+1)
		for _, branch := range body.Branches {
			sequences = append(sequences, branch.Steps)
		}
		return append(sequences, body.Default)
	case automations.CommandStep, automations.DelayStep, automations.FunctionStep, automations.NotificationStep,
		automations.ReadStateStep, automations.SetVariablesStep, automations.SubAutomationStep:
		return nil
	}
	panic("unreachable: exhaustive StepBody switch")
}

func stepTraceRowsByKind(rows []stepTraceEvidenceRow) (map[string]map[string]stepTraceEvidenceRow, error) {
	result := map[string]map[string]stepTraceEvidenceRow{
		"command": {}, "notification": {}, "function": {},
	}
	unified := hasUnifiedStepTraceEvidence(rows)
	for _, row := range rows {
		kind := stepTraceEvidenceKind(row, unified)
		if _, relevant := result[kind]; !relevant {
			continue
		}
		stepID := row.values["step_id"]
		if _, exists := result[kind][stepID]; exists {
			return nil, fmt.Errorf("duplicate retained %s evidence for Step %q", kind, stepID)
		}
		result[kind][stepID] = row
	}
	return result, nil
}

func verifyStepTraceCommands(
	workload stepTraceWorkload,
	steps map[string]automations.Step,
	evidence map[string]map[string]stepTraceEvidenceRow,
	calls []devices.CommandInput,
) error {
	if len(calls) != len(workload.commandOrder) {
		return fmt.Errorf("observed %d Command calls, want %d", len(calls), len(workload.commandOrder))
	}
	seenIDs := make(map[devices.CommandID]struct{}, len(calls))
	for index, stepID := range workload.commandOrder {
		actual := calls[index]
		if _, duplicate := seenIDs[actual.ID]; duplicate {
			return fmt.Errorf("observed duplicate Command call identity %q", actual.ID)
		}
		seenIDs[actual.ID] = struct{}{}
		if err := verifyStepTraceCommandAt(stepID, steps, evidence, actual); err != nil {
			return err
		}
	}
	return nil
}

func verifyStepTraceCommandAt(
	stepID string,
	steps map[string]automations.Step,
	evidence map[string]map[string]stepTraceEvidenceRow,
	actual devices.CommandInput,
) error {
	step, exists := steps[stepID]
	if !exists {
		return fmt.Errorf("selected Command Step %q is absent from definition", stepID)
	}
	expected, ok := step.Body.(automations.CommandStep)
	if !ok {
		return fmt.Errorf("selected Step %q is %T, want CommandStep", stepID, step.Body)
	}
	row, exists := evidence["command"][stepID]
	if !exists {
		return fmt.Errorf("retained Command evidence missing for Step %q", stepID)
	}
	commandID, err := stepTraceEvidenceValue(row, "command_id", "reserved_command_id")
	if err != nil {
		return fmt.Errorf("Step %q Command ID: %w", stepID, err)
	}
	verifiedID, err := stepTraceEvidenceValue(row, "verified_command_id")
	if err != nil {
		return fmt.Errorf("Step %q verified Command ID: %w", stepID, err)
	}
	correlationID, err := stepTraceEvidenceValue(row, "correlation_id", "reserved_correlation_id")
	if err != nil {
		return fmt.Errorf("Step %q correlation ID: %w", stepID, err)
	}
	if string(actual.ID) != commandID || verifiedID != string(actual.ID) {
		return fmt.Errorf("Step %q retained Command identity does not match observed call %q", stepID, actual.ID)
	}
	if correlationID != string(actual.CorrelationID) {
		return fmt.Errorf("Step %q retained correlation %q, observed %q", stepID, correlationID, actual.CorrelationID)
	}
	if actual.EntityID != expected.EntityID || actual.OperationName != expected.OperationName {
		return fmt.Errorf("Step %q Command entity/operation does not match definition", stepID)
	}
	matches, err := stepTraceJSONEqual(literalBytes(expected.Parameters), []byte(actual.Parameters))
	if err != nil {
		return fmt.Errorf("Step %q Command parameters are invalid JSON: %w", stepID, err)
	}
	if !matches {
		return fmt.Errorf("Step %q Command parameters do not match definition", stepID)
	}
	return nil
}

//nolint:gocognit // Cross-checks selected immutable configuration, retained links and observed calls in one performance-workload oracle.
func verifyStepTraceNotifications(
	workload stepTraceWorkload,
	steps map[string]automations.Step,
	evidence map[string]map[string]stepTraceEvidenceRow,
	calls []notifications.Attempt,
) error {
	want := workload.selected["notification"]
	if len(calls) != len(want) {
		return fmt.Errorf("observed %d Notification calls, want %d", len(calls), len(want))
	}
	byID := make(map[notifications.AttemptID]notifications.Attempt, len(calls))
	for _, call := range calls {
		if _, exists := byID[call.ID]; exists {
			return fmt.Errorf("observed duplicate Notification Attempt ID %q", call.ID)
		}
		byID[call.ID] = call
	}
	used := make(map[notifications.AttemptID]struct{}, len(want))
	for _, stepID := range want {
		step, exists := steps[stepID]
		if !exists {
			return fmt.Errorf("selected Notification Step %q is absent from definition", stepID)
		}
		expected, ok := step.Body.(automations.NotificationStep)
		if !ok {
			return fmt.Errorf("selected Step %q is %T, want NotificationStep", stepID, step.Body)
		}
		row, exists := evidence["notification"][stepID]
		if !exists {
			return fmt.Errorf("retained Notification evidence missing for Step %q", stepID)
		}
		attemptID, err := stepTraceEvidenceValue(row, "attempt_id")
		if err != nil {
			return fmt.Errorf("Step %q Attempt ID: %w", stepID, err)
		}
		call, exists := byID[notifications.AttemptID(attemptID)]
		if !exists {
			return fmt.Errorf("Step %q retained Attempt ID %q has no observed Notification call", stepID, attemptID)
		}
		var title, message string
		if json.Unmarshal(literalBytes(expected.Title), &title) != nil ||
			json.Unmarshal(literalBytes(expected.Message), &message) != nil {
			return fmt.Errorf("Step %q notification literal is invalid", stepID)
		}
		if call.DestinationID != expected.DestinationID || call.Message.Title != title ||
			call.Message.Text != message {
			return fmt.Errorf("Step %q Notification destination/message does not match definition", stepID)
		}
		used[call.ID] = struct{}{}
	}
	if len(used) != len(calls) {
		return fmt.Errorf("%d observed Notification calls were not linked to selected Steps", len(calls)-len(used))
	}
	return nil
}

func verifyStepTraceFunctions(
	workload stepTraceWorkload,
	steps map[string]automations.Step,
	evidence map[string]map[string]stepTraceEvidenceRow,
	calls []adapters.ReservedInvokeInput,
) error {
	want := workload.selected["function"]
	if len(calls) != len(want) {
		return fmt.Errorf("observed %d Function calls, want %d", len(calls), len(want))
	}
	byID := make(map[adapters.InvocationID]adapters.ReservedInvokeInput, len(calls))
	for _, call := range calls {
		if _, exists := byID[call.InvocationID]; exists {
			return fmt.Errorf("observed duplicate Function Invocation ID %q", call.InvocationID)
		}
		byID[call.InvocationID] = call
	}
	used := make(map[adapters.InvocationID]struct{}, len(want))
	for _, stepID := range want {
		invocationID, err := verifyStepTraceFunctionAt(stepID, steps, evidence, byID)
		if err != nil {
			return err
		}
		used[invocationID] = struct{}{}
	}
	if len(used) != len(calls) {
		return fmt.Errorf("%d observed Function calls were not linked to selected Steps", len(calls)-len(used))
	}
	return nil
}

func verifyStepTraceFunctionAt(
	stepID string,
	steps map[string]automations.Step,
	evidence map[string]map[string]stepTraceEvidenceRow,
	calls map[adapters.InvocationID]adapters.ReservedInvokeInput,
) (adapters.InvocationID, error) {
	step, exists := steps[stepID]
	if !exists {
		return "", fmt.Errorf("selected Function Step %q is absent from definition", stepID)
	}
	expected, ok := step.Body.(automations.FunctionStep)
	if !ok {
		return "", fmt.Errorf("selected Step %q is %T, want FunctionStep", stepID, step.Body)
	}
	row, exists := evidence["function"][stepID]
	if !exists {
		return "", fmt.Errorf("retained Function evidence missing for Step %q", stepID)
	}
	textID, err := stepTraceEvidenceValue(row, "invocation_id")
	if err != nil {
		return "", fmt.Errorf("Step %q Invocation ID: %w", stepID, err)
	}
	id := adapters.InvocationID(textID)
	call, exists := calls[id]
	if !exists {
		return "", fmt.Errorf("Step %q retained Invocation ID %q has no observed Function call", stepID, textID)
	}
	contract := call.ContractInput
	if contract.AdapterID != expected.AdapterID || contract.FunctionKey != expected.FunctionKey ||
		contract.ContractFingerprint != expected.ContractFingerprint {
		return "", fmt.Errorf("Step %q Function route/fingerprint does not match definition", stepID)
	}
	matches, err := stepTraceJSONEqual(literalBytes(expected.Arguments), contract.Arguments)
	if err != nil {
		return "", fmt.Errorf("Step %q Function arguments are invalid JSON: %w", stepID, err)
	}
	if !matches {
		return "", fmt.Errorf("Step %q Function arguments do not match definition", stepID)
	}
	return id, nil
}

func stepTraceEvidenceValue(row stepTraceEvidenceRow, field string, legacyFields ...string) (string, error) {
	for _, name := range append([]string{field}, legacyFields...) {
		if value := row.values[name]; value != "" {
			return value, nil
		}
	}
	encoded := row.values["evidence_json"]
	if encoded == "" {
		return "", fmt.Errorf("field %q is missing", field)
	}
	var values map[string]json.RawMessage
	if err := json.Unmarshal([]byte(encoded), &values); err != nil {
		return "", fmt.Errorf("decode evidence JSON: %w", err)
	}
	value, exists := values[field]
	if !exists {
		return "", fmt.Errorf("field %q is missing", field)
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil {
		return "", fmt.Errorf("decode field %q: %w", field, err)
	}
	return text, nil
}

func stepTraceJSONEqual(left, right []byte) (bool, error) {
	decode := func(raw []byte) (any, error) {
		if !json.Valid(raw) {
			return nil, errors.New("expected a single JSON document")
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		return value, nil
	}
	leftValue, err := decode(left)
	if err != nil {
		return false, err
	}
	rightValue, err := decode(right)
	if err != nil {
		return false, err
	}
	return reflect.DeepEqual(leftValue, rightValue), nil
}

func TestStepTraceExternalCallOracleRejectsMismatches(t *testing.T) {
	t.Parallel()
	wantCommand := automations.CommandStep{
		EntityID: "entity", OperationName: "set", Parameters: literalJSON(`{"value":9007199254740993}`),
	}
	workload := stepTraceWorkload{
		definition:   automations.Definition{Steps: []automations.Step{{ID: "selected", Body: wantCommand}}},
		selected:     map[string][]string{"command": {"selected"}},
		commandOrder: []string{"selected"},
	}
	command := devices.CommandInput{
		ID:            "cmd_observed",
		CorrelationID: "cor_observed",
		EntityID:      wantCommand.EntityID,
		OperationName: wantCommand.OperationName,
		Parameters:    append(devices.CommandParameters(nil), literalBytes(wantCommand.Parameters)...),
	}
	row := stepTraceEvidenceRow{
		table: "automation_step_executions",
		values: map[string]string{
			"step_id":       "selected",
			"kind":          "command",
			"evidence_json": `{"command_id":"cmd_observed","correlation_id":"cor_observed","verified_command_id":"cmd_observed"}`,
		},
	}
	if err := verifyStepTraceExternalCalls(
		workload,
		[]stepTraceEvidenceRow{row},
		[]devices.CommandInput{command},
		nil,
		nil,
	); err != nil {
		t.Fatalf("valid command evidence rejected: %v", err)
	}
	for _, test := range []struct {
		name   string
		mutate func(*devices.CommandInput, *stepTraceEvidenceRow)
	}{
		{
			name: "wrong entity",
			mutate: func(input *devices.CommandInput, _ *stepTraceEvidenceRow) {
				input.EntityID = "foreign-entity"
			},
		},
		{
			name: "wrong command arguments",
			mutate: func(input *devices.CommandInput, _ *stepTraceEvidenceRow) {
				input.Parameters = []byte(`{"value":9007199254740992}`)
			},
		},
		{
			name: "second JSON document",
			mutate: func(input *devices.CommandInput, _ *stepTraceEvidenceRow) {
				input.Parameters = []byte(`{"value":9007199254740993} {}`)
			},
		},
		{
			name: "trailing garbage",
			mutate: func(input *devices.CommandInput, _ *stepTraceEvidenceRow) {
				input.Parameters = []byte(`{"value":9007199254740993} junk`)
			},
		},
		{
			name: "foreign retained command link",
			mutate: func(_ *devices.CommandInput, retained *stepTraceEvidenceRow) {
				retained.values["evidence_json"] = `{"command_id":"cmd_foreign","correlation_id":"cor_observed","verified_command_id":"cmd_observed"}`
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			badCommand := command
			badRow := stepTraceEvidenceRow{table: row.table, values: maps.Clone(row.values)}
			test.mutate(&badCommand, &badRow)
			if err := verifyStepTraceExternalCalls(
				workload, []stepTraceEvidenceRow{badRow}, []devices.CommandInput{badCommand}, nil, nil,
			); err == nil {
				t.Fatal("oracle accepted mismatched external-call evidence")
			}
		})
	}
}
