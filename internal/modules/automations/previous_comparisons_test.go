package automations_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestPreviousComparisonDefinitionRoundTripAndOwnership(t *testing.T) {
	t.Parallel()
	definition := runtimeDefinition(t, 1)
	operand := json.RawMessage(`{"x":1}`)
	observationBody := definition.Triggers[0].Body.(automations.ObservationTrigger)
	observationBody.PreviousComparisons = []automations.ObservationComparison{{
		Pointer: "/state", Operator: automations.ComparisonEqual, Operand: operand,
	}}
	observationBody.Comparisons = []automations.ObservationComparison{
		comparison("/level", automations.ComparisonGreaterThan, "25"),
	}
	definition.Triggers[0].Body = observationBody

	normalized, err := automations.NormalizeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	operand[2] = 'y'
	if string(
		normalized.Triggers[0].Body.(automations.ObservationTrigger).PreviousComparisons[0].Operand,
	) != `{"x":1}` {
		t.Fatalf(
			"normalized operand aliased input: %s",
			normalized.Triggers[0].Body.(automations.ObservationTrigger).PreviousComparisons[0].Operand,
		)
	}
	encoded, err := automations.EncodeDefinition(normalized)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := automations.DecodeDefinition(encoded)
	if err != nil {
		t.Fatal(err)
	}
	got := decoded.Triggers[0].Body.(automations.ObservationTrigger)
	if !reflect.DeepEqual(got.PreviousComparisons, []automations.ObservationComparison{
		comparison("/state", automations.ComparisonEqual, `{"x":1}`),
	}) || !reflect.DeepEqual(got.Comparisons, []automations.ObservationComparison{
		comparison("/level", automations.ComparisonGreaterThan, "25"),
	}) {
		t.Fatalf("round-trip previous=%+v current=%+v", got.PreviousComparisons, got.Comparisons)
	}
}

func TestPreviousComparisonsHaveIndependentEightEntryLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ previous, current int }{{8, 8}, {9, 8}, {8, 9}} {
		definition := runtimeDefinition(t, 1)
		body := definition.Triggers[0].Body.(automations.ObservationTrigger)
		one := []automations.ObservationComparison{comparison("", automations.ComparisonEqual, "1")}
		body.PreviousComparisons = slices.Repeat(one, tc.previous)
		body.Comparisons = slices.Repeat(one, tc.current)
		definition.Triggers[0].Body = body
		_, err := automations.NormalizeDefinition(definition)
		if tc.previous == 8 && tc.current == 8 {
			if err != nil {
				t.Fatalf("8 previous and 8 current rejected: %v", err)
			}
		} else if !errors.Is(err, automations.ErrInvalidAutomation) {
			t.Fatalf("%d previous and %d current: %v", tc.previous, tc.current, err)
		}
	}
}

func TestPreviousComparisonsRequirePredecessorAndTreatNullAsPresent(t *testing.T) {
	t.Parallel()
	entityID, _ := devices.ParseEntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	triggerID, _ := automations.ParseTriggerID("has-previous-null")
	factID, err := devices.NewDeviceFactID()
	if err != nil {
		t.Fatal(err)
	}
	observationID, err := devices.NewObservationID()
	if err != nil {
		t.Fatal(err)
	}
	definition := automations.Definition{
		Triggers: []automations.Trigger{{ID: triggerID, Body: automations.ObservationTrigger{
			EntityID: entityID, Dispositions: []devices.ObservationDisposition{devices.DispositionUnchanged},
			PreviousComparisons: []automations.ObservationComparison{{
				Pointer: "", Operator: automations.ComparisonEqual, Operand: json.RawMessage("null"),
			}},
		}}},
	}
	fact := automations.ObservationFact{
		FactID:        factID,
		ObservationID: observationID,
		EntityID:      entityID, Disposition: devices.DispositionUnchanged,
		Value: devices.Value("null"), EmittedAt: time.Now(),
	}
	matched, err := automations.MatchTriggers(fact, definition)
	if err != nil || len(matched) != 0 {
		t.Fatalf("absent predecessor matched=%v err=%v, want no match", matched, err)
	}
	fact.PreviousValue = devices.Value("null")
	matched, err = automations.MatchTriggers(fact, definition)
	if err != nil || len(matched) != 1 {
		t.Fatalf("JSON-null predecessor matched=%v err=%v, want one match", matched, err)
	}
}

type transitionMatchCase struct {
	name                string
	previous, current   string
	previousComparisons []automations.ObservationComparison
	comparisons         []automations.ObservationComparison
	disposition         devices.ObservationDisposition
	eligible            []devices.ObservationDisposition
	wantMatch           bool
}

func TestMatchObservationTransitionComparisonGroups(t *testing.T) {
	t.Parallel()
	entityID, err := devices.ParseEntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	if err != nil {
		t.Fatal(err)
	}

	atMost25 := []automations.ObservationComparison{comparison("", automations.ComparisonLessThanOrEqual, "25")}
	above25 := []automations.ObservationComparison{comparison("", automations.ComparisonGreaterThan, "25")}
	tests := []transitionMatchCase{
		{
			name: "whole value crosses threshold", previous: "25", current: "26",
			previousComparisons: atMost25, comparisons: above25, wantMatch: true,
		},
		{
			name: "whole value stays above threshold", previous: "26", current: "26",
			previousComparisons: atMost25, comparisons: above25,
		},
		{
			name: "previous fails second predicate", previous: "21", current: "26",
			previousComparisons: []automations.ObservationComparison{
				comparison("", automations.ComparisonGreaterThanOrEqual, "10"),
				comparison("", automations.ComparisonLessThanOrEqual, "20"),
			},
			comparisons: above25,
		},
		{
			name:     "off to on crossing",
			previous: `{"active":false}`, current: `{"active":true}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/active", Operator: automations.ComparisonEqual, Operand: json.RawMessage("false"),
			}},
			comparisons: []automations.ObservationComparison{{
				Pointer: "/active", Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
			}},
			wantMatch: true,
		},
		{
			name:     "on to off crossing",
			previous: `{"active":true}`, current: `{"active":false}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/active", Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
			}},
			comparisons: []automations.ObservationComparison{{
				Pointer: "/active", Operator: automations.ComparisonEqual, Operand: json.RawMessage("false"),
			}},
			wantMatch: true,
		},
		{
			name:     "numeric upward crossing",
			previous: `{"level":24}`, current: `{"level":26}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonLessThanOrEqual, Operand: json.RawMessage("25"),
			}},
			comparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonGreaterThan, Operand: json.RawMessage("25"),
			}},
			wantMatch: true,
		},
		{
			name:     "numeric downward crossing",
			previous: `{"level":26}`, current: `{"level":24}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonGreaterThanOrEqual, Operand: json.RawMessage("25"),
			}},
			comparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonLessThan, Operand: json.RawMessage("25"),
			}},
			wantMatch: true,
		},
		{
			name:     "range entered",
			previous: `{"level":9}`, current: `{"level":15}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonLessThan, Operand: json.RawMessage("10"),
			}},
			comparisons: []automations.ObservationComparison{
				{Pointer: "/level", Operator: automations.ComparisonGreaterThanOrEqual, Operand: json.RawMessage("10")},
				{Pointer: "/level", Operator: automations.ComparisonLessThanOrEqual, Operand: json.RawMessage("20")},
			},
			wantMatch: true,
		},
		{
			name:     "range upper bound excludes value",
			previous: `{"level":9}`, current: `{"level":21}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonLessThan, Operand: json.RawMessage("10"),
			}},
			comparisons: []automations.ObservationComparison{
				{Pointer: "/level", Operator: automations.ComparisonGreaterThanOrEqual, Operand: json.RawMessage("10")},
				{Pointer: "/level", Operator: automations.ComparisonLessThanOrEqual, Operand: json.RawMessage("20")},
			},
		},
		{
			name:     "previous-only group",
			previous: `{"ready":true}`, current: `null`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/ready", Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
			}},
			wantMatch: true,
		},
		{
			name:     "current-only group",
			previous: `null`, current: `{"ready":true}`,
			comparisons: []automations.ObservationComparison{{
				Pointer: "/ready", Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
			}},
			wantMatch: true,
		},
		{
			name:     "both groups empty",
			previous: `null`, current: `null`,
			wantMatch: true,
		},
		{
			name:     "unchanged disposition remains eligible",
			previous: `{"ready":false}`, current: `{"ready":true}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/ready", Operator: automations.ComparisonEqual, Operand: json.RawMessage("false"),
			}},
			comparisons: []automations.ObservationComparison{{
				Pointer: "/ready", Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
			}},
			disposition: devices.DispositionUnchanged,
			eligible:    []devices.ObservationDisposition{devices.DispositionUnchanged},
			wantMatch:   true,
		},
		{
			name:    "absent previous evidence cannot match",
			current: `{"level":26}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonLessThan, Operand: json.RawMessage("25"),
			}},
		},
		{
			name:     "missing pointer with ne does not match",
			previous: `{"level":24}`, current: `{"other":26}`,
			comparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonNotEqual, Operand: json.RawMessage("25"),
			}},
		},
		{
			name:     "invalid runtime array index does not match",
			previous: `[24]`, current: `[24,26]`,
			comparisons: []automations.ObservationComparison{{
				Pointer: "/01", Operator: automations.ComparisonEqual, Operand: json.RawMessage("26"),
			}},
		},
		{
			name:     "incompatible current type with ne does not match",
			previous: `{"level":24}`, current: `{"level":"26"}`,
			comparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonNotEqual, Operand: json.RawMessage("25"),
			}},
		},
		{
			name:     "incompatible previous type with ne does not match",
			previous: `{"level":"24"}`, current: `{"level":26}`,
			previousComparisons: []automations.ObservationComparison{{
				Pointer: "/level", Operator: automations.ComparisonNotEqual, Operand: json.RawMessage("25"),
			}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if got := matchTransitionCase(t, entityID, test); got != test.wantMatch {
				t.Fatalf("matched = %v, want match %v", got, test.wantMatch)
			}
		})
	}
}

func matchTransitionCase(
	t *testing.T,
	entityID devices.EntityID,
	test transitionMatchCase,
) bool {
	t.Helper()
	disposition := test.disposition
	if disposition == "" {
		disposition = devices.DispositionApplied
	}
	eligible := test.eligible
	if eligible == nil {
		eligible = []devices.ObservationDisposition{devices.DispositionApplied}
	}
	triggerID, err := automations.ParseTriggerID("transition")
	if err != nil {
		t.Fatal(err)
	}
	factID, err := devices.NewDeviceFactID()
	if err != nil {
		t.Fatal(err)
	}
	observationID, err := devices.NewObservationID()
	if err != nil {
		t.Fatal(err)
	}
	observation := &automations.ObservationFact{
		FactID: factID, ObservationID: observationID, EntityID: entityID,
		Disposition: disposition, Value: devices.Value(test.current),
		EmittedAt: time.Now(),
	}
	if test.previous != "" {
		observation.PreviousValue = devices.Value(test.previous)
	}
	definition := automations.Definition{
		Triggers: []automations.Trigger{{ID: triggerID, Body: automations.ObservationTrigger{
			EntityID: entityID, Dispositions: eligible,
			PreviousComparisons: test.previousComparisons, Comparisons: test.comparisons,
		}}},
	}
	matched, err := automations.MatchTriggers(*observation, definition)
	if err != nil {
		t.Fatal(err)
	}
	if len(matched) > 0 && (len(matched) != 1 || matched[0] != triggerID) {
		t.Fatalf("matched = %v, want only %s or no match", matched, triggerID)
	}
	return len(matched) == 1
}
