package automations_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func sequenceDefinition(t *testing.T, count int) automations.Definition {
	t.Helper()
	definition := validDomainDefinition(t)
	stage := automations.SequenceStage{
		EntityID:   newEntityID(t),
		ForSeconds: 1,
		Comparisons: []automations.ObservationComparison{
			{Operator: automations.ComparisonEqual, Operand: []byte("true")},
		},
	}
	trigger := automations.SequenceTrigger{Stages: slices.Repeat([]automations.SequenceStage{stage}, count)}
	if count == 2 {
		trigger.WithinSeconds = new(int64(10))
	}
	definition.Triggers = []automations.Trigger{{ID: "dryer", Body: trigger}}
	return definition
}

func TestSequenceDefinitionAndSnapshotOwnership(t *testing.T) {
	t.Parallel()
	for _, count := range []int{1, 2, 8} {
		definition := sequenceDefinition(t, count)
		raw, err := automations.EncodeDefinition(definition)
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := automations.DecodeDefinition(raw)
		if err != nil || !reflect.DeepEqual(decoded.Triggers, definition.Triggers) {
			t.Fatalf("decoded triggers = %#v, %v", decoded.Triggers, err)
		}
		trigger := decoded.Triggers[0]
		if trigger.Kind() != automations.TriggerKindSequence || trigger.EntityID() != "" {
			t.Fatalf("sequence identity = %#v", trigger)
		}
		snapshots, err := automations.MatchedTriggerSnapshots(decoded, []automations.TriggerID{"dryer"})
		if err != nil {
			t.Fatal(err)
		}
		body := trigger.Body.(automations.SequenceTrigger)
		body.Stages[0].Comparisons[0].Operand[0] = 'x'
		body.Stages[0].ForSeconds = 99
		if body.WithinSeconds != nil {
			*body.WithinSeconds = 99
		}
		encoded, err := automations.EncodeMatchedTriggers(snapshots)
		if err != nil {
			t.Fatal(err)
		}
		retained, err := automations.DecodeMatchedTriggers(encoded)
		if err != nil || !reflect.DeepEqual(retained, definition.Triggers) {
			t.Fatalf("retained triggers = %#v, %v", retained, err)
		}
	}
}

func TestSequenceDefinitionLimits(t *testing.T) {
	t.Parallel()
	definition := sequenceDefinition(t, 8)
	trigger := definition.Triggers[0]
	definition.Triggers = slices.Repeat([]automations.Trigger{trigger}, 32)
	for i := range definition.Triggers {
		definition.Triggers[i].ID = automations.TriggerID(fmt.Sprintf("sequence-%d", i))
	}
	if _, err := automations.EncodeDefinition(definition); err != nil {
		t.Fatalf("32 sequences must count as 32 triggers: %v", err)
	}
	body := trigger.Body.(automations.SequenceTrigger)
	for i := range body.Stages {
		body.Stages[i].Comparisons[0].Pointer = "/appliance/active"
		body.Stages[i].Comparisons = slices.Repeat(body.Stages[i].Comparisons, 8)
	}
	if _, err := automations.EncodeDefinition(definition); !errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("oversized sequence definition: %v", err)
	}
}

func TestSequenceDefinitionRejectsInvalidStagesAndWindow(t *testing.T) {
	t.Parallel()
	for _, count := range []int{0, 9} {
		_, err := automations.EncodeDefinition(sequenceDefinition(t, count))
		if !errors.Is(err, automations.ErrInvalidAutomation) {
			t.Fatalf("stage count %d: %v", count, err)
		}
	}
	raw, err := automations.EncodeDefinition(sequenceDefinition(t, 2))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ field, replacement, path string }{
		{`"for_seconds":1`, `"for_seconds":1,"kind":"held_state"`, "stages/0"},
		{`"for_seconds":1`, `"for_seconds":1,"kind":"sequence"`, "stages/0"},
		{`"for_seconds":1`, `"for_seconds":1,"id":"nested"`, "stages/0"},
		{`"for_seconds":1`, `"for_seconds":1,"dispositions":[]`, "stages/0"},
		{`"for_seconds":1`, `"for_seconds":1,"previous_comparisons":[]`, "stages/0"},
		{`"for_seconds":1`, `"for_seconds":1,"unknown":1`, "stages/0"},
		{`"for_seconds":1`, `"for_seconds":1.5`, "stages/0/for_seconds"},
		{`"for_seconds":1`, `"for_seconds":0`, "stages/0/for_seconds"},
		{`"for_seconds":1`, `"for_seconds":2592001`, "stages/0/for_seconds"},
		{`"within_seconds":10`, `"within_seconds":null`, "within_seconds"},
		{`"within_seconds":10`, `"within_seconds":0`, "within_seconds"},
		{`"within_seconds":10`, `"within_seconds":1.5`, "within_seconds"},
		{`"within_seconds":10`, `"within_seconds":2592001`, "within_seconds"},
	} {
		invalid := strings.Replace(string(raw), test.field, test.replacement, 1)
		_, err = automations.DecodeDefinition([]byte(invalid))
		failure, ok := errors.AsType[*automations.DefinitionError](err)
		if !ok || len(failure.Issues) != 1 || failure.Issues[0].Path != "/triggers/0/"+test.path {
			t.Errorf("%s: got %#v, want %s", test.replacement, err, test.path)
		}
	}
}

func TestSingleStageSequenceRejectsWindowAndDeadline(t *testing.T) {
	t.Parallel()
	definition := sequenceDefinition(t, 1)
	raw, err := automations.EncodeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	invalid := strings.Replace(string(raw), `"stages":`, `"within_seconds":10,"stages":`, 1)
	_, err = automations.DecodeDefinition([]byte(invalid))
	failure, ok := errors.AsType[*automations.DefinitionError](err)
	if !ok || len(failure.Issues) != 1 || failure.Issues[0].Path != "/triggers/0/within_seconds" {
		t.Fatalf("single-stage window diagnostic = %#v", err)
	}
	at := time.Unix(60, 0).UTC()
	cause := automations.SequenceCause{Evidence: automations.SequenceEvidence{
		TriggerID: "dryer",
		Stages: []automations.StageEvidence{{
			StartedAt: at, DueAt: at.Add(time.Second), ConfirmedAt: at.Add(2 * time.Second),
		}},
	}}
	if err = automations.ValidateAdmissionCause(cause, definition.Triggers); err != nil {
		t.Fatal(err)
	}
	cause.Evidence.Deadline = new(at.Add(12 * time.Second))
	err = automations.ValidateAdmissionCause(cause, definition.Triggers)
	if !errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("single-stage deadline = %v", err)
	}
	body := definition.Triggers[0].Body.(automations.SequenceTrigger)
	body.WithinSeconds = new(int64(10))
	definition.Triggers[0].Body = body
	if _, err = automations.NormalizeDefinition(definition); !errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("typed single-stage window = %v", err)
	}
}

func TestSequenceStageReportsFirstValidationFailure(t *testing.T) {
	t.Parallel()
	definition := sequenceDefinition(t, 2)
	body := definition.Triggers[0].Body.(automations.SequenceTrigger)
	entity := body.Stages[1].EntityID
	for _, test := range []struct {
		stage automations.SequenceStage
		field string
		want  string
	}{
		{automations.SequenceStage{}, "entity_id", "sequence stage entity"},
		{automations.SequenceStage{EntityID: entity}, "comparisons", "sequence stage needs 1 to 8 comparisons"},
		{automations.SequenceStage{
			EntityID: entity, Comparisons: []automations.ObservationComparison{{}},
		}, "for_seconds", "sequence duration must be between 1 and 2592000 seconds"},
	} {
		body.Stages[1] = test.stage
		_, err := automations.NormalizeDefinition(definition)
		failure, ok := errors.AsType[*automations.DefinitionError](err)
		if !ok || len(failure.Issues) != 1 || failure.Issues[0].Path != "/triggers/0/stages/1/"+test.field {
			t.Errorf("stage field %s: got %#v", test.field, err)
		}
		_, err = automations.MatchSequenceStage(test.stage, devices.Value("true"))
		if !errors.Is(err, automations.ErrInvalidAutomation) || !strings.Contains(err.Error(), test.want) {
			t.Errorf("stage match: got %v, want %s", err, test.want)
		}
	}
}

func TestSequenceReferencesAndMatchExclusions(t *testing.T) {
	t.Parallel()
	definition := sequenceDefinition(t, 2)
	body := definition.Triggers[0].Body.(automations.SequenceTrigger)
	body.Stages[1].EntityID = newEntityID(t)
	body.Stages[1].Comparisons = slices.Clone(body.Stages[1].Comparisons)
	body.Stages[1].Comparisons[0].Pointer = "/active"
	stub := &stubAutomationDevices{observationValue: devices.Value("21600")}
	repository := &referenceValidationWrites{}
	service := automations.NewService(repository, stub, automations.Dependencies{})
	_, err := service.CreateAutomation(t.Context(), definition)
	failure, ok := errors.AsType[*automations.DefinitionError](err)
	if !ok || failure.Issues[0].Path != "/triggers/0/stages/1/entity_id" ||
		!errors.Is(err, devices.ErrAutomationTriggerSource) || repository.writes != 0 ||
		!slices.Equal(stub.observationCalls, []devices.EntityID{body.Stages[0].EntityID, body.Stages[1].EntityID}) {
		t.Fatalf("reference validation = %#v, calls = %v, writes = %d", err, stub.observationCalls, repository.writes)
	}
	fact := automations.ObservationFact{EntityID: body.Stages[0].EntityID, Value: devices.Value("true")}
	ids, err := automations.MatchTriggers(fact, definition)
	if err != nil || len(ids) != 0 {
		t.Fatalf("immediate match = %v, %v", ids, err)
	}
	minute := time.Unix(60, 0).UTC()
	ids, err = automations.ValidateAndMatchScheduledTriggers(definition, minute, time.UTC)
	if err != nil || len(ids) != 0 {
		t.Fatalf("scheduled match = %v, %v", ids, err)
	}
}

func TestSequenceCauseRequiresOrderedConfirmationsBeforeDeadline(t *testing.T) {
	t.Parallel()
	definition := sequenceDefinition(t, 2)
	at := func(second int64) time.Time { return time.Unix(second, 0).UTC() }
	evidence := automations.SequenceEvidence{
		TriggerID: "dryer", Deadline: new(at(13)),
		Stages: []automations.StageEvidence{
			{StartedAt: at(1), DueAt: at(2), ConfirmedAt: at(3)},
			{StartedAt: at(4), DueAt: at(5), ConfirmedAt: at(5)},
		},
	}
	cause := automations.SequenceCause{Evidence: evidence}
	if err := automations.ValidateAdmissionCause(cause, definition.Triggers); err != nil {
		t.Fatal(err)
	}
	if automations.CauseSource(cause) != automations.RunSourceSequence {
		t.Fatal("wrong source")
	}
	run := automations.NewRunSnapshot(automations.Record{Definition: definition}, "", cause,
		[]automations.TriggerID{"dryer"}, automations.NotConfiguredDecision(), at(5))
	for name, change := range map[string]func(*automations.SequenceEvidence){
		"wrong ID":       func(e *automations.SequenceEvidence) { e.TriggerID = "another" },
		"missing stage":  func(e *automations.SequenceEvidence) { e.Stages = e.Stages[:1] },
		"wrong duration": func(e *automations.SequenceEvidence) { e.Stages[0].DueAt = at(3) },
		"early":          func(e *automations.SequenceEvidence) { e.Stages[0].ConfirmedAt = at(1) },
		"overlap":        func(e *automations.SequenceEvidence) { e.Stages[1].StartedAt, e.Stages[1].DueAt = at(3), at(4) },
		"no deadline":    func(e *automations.SequenceEvidence) { e.Deadline = nil },
		"wrong deadline": func(e *automations.SequenceEvidence) { e.Deadline = new(at(12)) },
		"expired":        func(e *automations.SequenceEvidence) { e.Stages[1].ConfirmedAt = at(13) },
	} {
		bad := evidence
		bad.Stages = slices.Clone(evidence.Stages)
		change(&bad)
		err := automations.ValidateAdmissionCause(automations.SequenceCause{Evidence: bad}, definition.Triggers)
		if !errors.Is(err, automations.ErrInvalidAutomation) {
			t.Errorf("%s: %v", name, err)
		}
	}
	unbounded := sequenceDefinition(t, 2)
	body := unbounded.Triggers[0].Body.(automations.SequenceTrigger)
	body.WithinSeconds = nil
	unbounded.Triggers[0].Body = body
	if err := automations.ValidateAdmissionCause(
		cause,
		unbounded.Triggers,
	); !errors.Is(
		err,
		automations.ErrInvalidAutomation,
	) {
		t.Fatalf("unexpected deadline: %v", err)
	}
	cause.Evidence.Deadline = nil
	if err := automations.ValidateAdmissionCause(cause, unbounded.Triggers); err != nil {
		t.Fatal(err)
	}
	evidence.Stages[0].DueAt = at(99)
	*evidence.Deadline = at(99)
	if err := automations.ValidateAdmissionCause(run.Cause, run.Snapshot.Triggers); err != nil {
		t.Fatalf("snapshot retained mutable evidence: %v", err)
	}
}

func TestSingleStageDefinitionRoundTripAndStrictValidation(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	raw := json.RawMessage(fmt.Sprintf(
		`{"name":"Light sequence","enabled":true,"triggers":[{"id":"sequence","kind":"sequence",`+
			`"stages":[{"entity_id":%[1]q,"comparisons":[{"value_pointer":"/active","operator":"eq","operand":true}],`+
			`"for_seconds":60}]}],"steps":[{"kind":"command", "id":"step","entity_id":%[1]q,`+
			`"operation":"set","parameters":{}}]}`,
		entity,
	))
	definition, err := automations.DecodeDefinition(raw)
	if err != nil {
		t.Fatal(err)
	}
	checkTrigger := func(trigger automations.Trigger) {
		t.Helper()
		body, ok := trigger.Body.(automations.SequenceTrigger)
		if !ok || trigger.Kind() != automations.TriggerKindSequence || len(body.Stages) != 1 ||
			body.WithinSeconds != nil {
			t.Fatalf("single stage sequence = %#v", trigger)
		}
		got := body.Stages[0]
		if got.EntityID != entity ||
			got.ForSeconds != 60 || len(got.Comparisons) != 1 {
			t.Fatalf("sequence stage = %#v", trigger)
		}
		comparison := got.Comparisons[0]
		if comparison.Pointer != "/active" || comparison.Operator != automations.ComparisonEqual ||
			string(comparison.Operand) != "true" {
			t.Fatalf("stage comparison = %#v", comparison)
		}
	}
	checkTrigger(definition.Triggers[0])
	encoded, err := automations.EncodeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := automations.DecodeDefinition(encoded)
	if err != nil {
		t.Fatal(err)
	}
	checkTrigger(decoded.Triggers[0])
	for _, invalid := range []string{
		`"for_seconds":1.5`, `"for_seconds":0`, `"for_seconds":2592001`,
		`"for_seconds":60,"event_name":"press"`, `"comparisons":[]`,
		`"unknown":true`, `"comparisons":[{"value_pointer":"bad","operator":"eq","operand":true}]`,
		"MISSING_COMPARISONS",
	} {
		bad := string(raw)
		switch invalid {
		case `"for_seconds":1.5`, `"for_seconds":0`, `"for_seconds":2592001`:
			bad = replaceStageField(bad, `"for_seconds":60`, invalid)
		case `"for_seconds":60,"event_name":"press"`:
			bad = replaceStageField(bad, `"for_seconds":60`, invalid)
		case `"comparisons":[]`:
			bad = replaceStageField(
				bad,
				`"comparisons":[{"value_pointer":"/active","operator":"eq","operand":true}]`,
				invalid,
			)
		case `"unknown":true`:
			bad = replaceStageField(bad, `"for_seconds":60`, `"for_seconds":60,"unknown":true`)
		case `"comparisons":[{"value_pointer":"bad","operator":"eq","operand":true}]`:
			bad = replaceStageField(bad, `"value_pointer":"/active"`, `"value_pointer":"bad"`)
		case "MISSING_COMPARISONS":
			bad = replaceStageField(
				bad,
				`,"comparisons":[{"value_pointer":"/active","operator":"eq","operand":true}]`,
				"",
			)
		}
		if _, err = automations.DecodeDefinition(json.RawMessage(bad)); err == nil {
			t.Errorf("DecodeDefinition accepted invalid sequence stage %s", bad)
		}
	}
}

func replaceStageField(source, old, replacement string) string {
	for i := 0; i+len(old) <= len(source); i++ {
		if source[i:i+len(old)] == old {
			return source[:i] + replacement + source[i+len(old):]
		}
	}
	return source
}

func TestSequenceStageMatchAndImmediateAdmissionAreDistinct(t *testing.T) {
	t.Parallel()
	comparison := automations.ObservationComparison{
		Pointer: "/on", Operator: automations.ComparisonEqual, Operand: json.RawMessage(`true`),
	}
	stage := automations.SequenceStage{
		EntityID: newEntityID(t), Comparisons: []automations.ObservationComparison{comparison}, ForSeconds: 10,
	}
	matched, err := automations.MatchSequenceStage(stage, devices.Value(`{"on":true}`))
	if err != nil || !matched {
		t.Fatalf("MatchSequenceStage = %v, %v", matched, err)
	}
	matched, err = automations.MatchSequenceStage(stage, devices.Value(`{"on":false}`))
	if err != nil || matched {
		t.Fatalf("nonmatching State = %v, %v", matched, err)
	}
	definition := automations.Definition{
		Triggers: []automations.Trigger{
			{ID: "sequence", Body: automations.SequenceTrigger{Stages: []automations.SequenceStage{stage}}},
		},
	}
	fact := automations.ObservationFact{
		FactID:        "dfc_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		ObservationID: "obs_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		EntityID:      stage.EntityID,
		Disposition:   devices.DispositionApplied,
		Value:         devices.Value(`{"on":true}`),
		EmittedAt:     time.Now(),
	}
	ids, err := automations.MatchTriggers(fact, definition)
	if err != nil || len(ids) != 0 {
		t.Fatalf("immediate matches = %v, %v", ids, err)
	}
	duration, durationErr := automations.SequenceDuration(2_592_000)
	if durationErr != nil || duration != 30*24*time.Hour {
		t.Fatalf("maximum duration = %v, %v", duration, durationErr)
	}
}
