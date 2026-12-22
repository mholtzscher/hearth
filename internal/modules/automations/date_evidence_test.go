package automations_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestDateTimeAdmissionClockChanges(t *testing.T) {
	t.Parallel()
	zone, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		instant, start, end, local string
		offset                     int
		matched                    bool
		reason                     automations.SkipReason
	}{
		{"2026-11-01T05:30:00Z", "01:30", "01:31", "2026-11-01T01:30", -14400, true, ""},
		{"2026-11-01T06:30:59.123Z", "01:30", "01:31", "2026-11-01T01:30", -18000, true, ""},
		{"2026-03-08T06:59:59Z", "02:00", "03:00", "2026-03-08T01:59", -18000, false, automations.SkipConditionsFalse},
		{"2026-03-08T07:00:00Z", "02:00", "03:00", "2026-03-08T03:00", -14400, false, automations.SkipConditionsFalse},
	} {
		at, parseErr := time.Parse(time.RFC3339, tc.instant)
		if parseErr != nil {
			t.Fatal(parseErr)
		}
		root := automations.Condition{ID: "clock", Body: automations.DateTimeCondition{
			Time: &automations.DateTimeRange{Start: tc.start, End: tc.end},
		}}
		decision, reason, evalErr := automations.DecideConditions(&root, devices.EntityStateSnapshot{}, at, zone)
		if evalErr != nil || reason != tc.reason {
			t.Fatalf("%s: reason %q, error %v", tc.instant, reason, evalErr)
		}
		evaluation := decision.DecisionEvaluation()
		want := automations.DateTimeEvidence{
			LocalTime: tc.local, Timezone: "America/New_York", OffsetSeconds: tc.offset, Matched: tc.matched,
		}
		if evaluation.EvaluatedAt != at || len(evaluation.Nodes) != 1 || evaluation.Nodes[0].Evidence != want {
			t.Fatalf("%s: evaluation = %+v, want %+v", tc.instant, evaluation, want)
		}
		assertConditionDecisionEvidence(t, decision)
	}
}

func TestDateTimeEvidenceRequiresConsistentReadingAndRevision(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.December, 22, 15, 0, 1, 123, time.UTC)
	root := automations.Condition{ID: "evening", Body: automations.DateTimeCondition{
		Time:   &automations.DateTimeRange{Start: "15:00", End: "21:00"},
		Months: []int{12},
	}}
	if _, err := automations.EvaluateConditions(root, devices.EntityStateSnapshot{}, at, nil); err == nil {
		t.Fatal("missing household location accepted")
	}
	decision, _, err := automations.DecideConditions(&root, devices.EntityStateSnapshot{}, at, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := automations.EncodePreparedConditionDecisionEvidence(decision)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := automations.DecodeConditionDecisionEvidence(raw, &root)
	if err != nil || !reflect.DeepEqual(decoded, decision) {
		t.Fatalf("retained UTC decision: %s, %v", raw, err)
	}
	for _, change := range [][2]string{
		{`"offset_seconds":0`, `"offset_seconds":null`},
		{`"offset_seconds":0`, `"offset_seconds":3600`},
		{`,"offset_seconds":0`, ``},
		{`"timezone":"UTC"`, `"timezone":""`},
		{`"timezone":"UTC"`, `"timezone":" UTC"`},
		{`"timezone":"UTC"`, `"timezone":"U TC"`},
		{`"timezone":"UTC"`, `"timezone":"UTC\u00a0"`},
		{`"timezone":"UTC"`, `"timezone":"UTC","matched":true`},
		{`"local_time":"2026-12-22T15:00"`, `"local_time":"2026-12-22T15:01"`},
		{`"result":"true"`, `"result":"unknown"`},
		{`"result":"true"`, `"result":"false"`},
		{`"id":"evening"`, `"id":"other"`},
		{`"result":"true","nodes"`, `"result":"false","nodes"`},
	} {
		bad := strings.ReplaceAll(string(raw), change[0], change[1])
		if bad == string(raw) {
			t.Fatalf("fixture lacks %s: %s", change[0], raw)
		}
		_, err = automations.DecodeConditionDecisionEvidence([]byte(bad), &root)
		if !errors.Is(err, automations.ErrInvalidAutomation) {
			t.Errorf("corrupt decision %s: %v", bad, err)
		}
	}
	root.Body = automations.DateTimeCondition{Months: []int{1}}
	_, err = automations.DecodeConditionDecisionEvidence(raw, &root)
	if !errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("accepted evidence from another revision: %v", err)
	}
}

func TestDateTimeEvidenceSharesOneClockPerDecision(t *testing.T) {
	t.Parallel()
	_, decision := branchDecisionFixture(t)
	alternatives := decision.Body.(automations.ChooseDecision).Result.(automations.ChooseSelected).Evaluations
	first := automations.DateTimeEvidence{LocalTime: "2026-10-03T12:00", Timezone: "Retained/Zone"}
	alternatives[0].Evaluation.Nodes[0].Evidence = first
	root := automations.Condition{ID: "both", Body: automations.AllCondition{Children: []automations.Condition{
		{ID: "first", Body: automations.DateTimeCondition{Months: []int{1}}},
		{ID: "second", Body: automations.DateTimeCondition{Months: []int{10}}},
	}}}
	for _, tc := range []struct {
		zone, local string
		offset      int
		valid       bool
	}{
		{"Retained/Zone", "2026-10-03T12:00", 0, true},
		{"Other/Zone", "2026-10-03T12:00", 0, false},
		{"Retained/Zone", "2026-10-03T13:00", 3600, false},
	} {
		second := automations.DateTimeEvidence{
			Timezone: tc.zone, LocalTime: tc.local, OffsetSeconds: tc.offset, Matched: true,
		}
		evaluation := automations.ConditionEvaluation{
			EvaluatedAt: decision.EvaluatedAt, Result: automations.ConditionFalse,
			Nodes: []automations.ConditionNodeResult{{ID: "first", Evidence: first}, {ID: "second", Evidence: second}},
		}
		_, treeErr := automations.EncodeConditionDecision(automations.EvaluatedDecision(root, evaluation))
		alternatives[1].Evaluation.Nodes[0].Evidence = second
		_, chooseErr := automations.EncodeStepExecutionDetails(automations.BranchExecutionDetails{Decision: decision})
		for boundary, err := range map[string]error{"tree": treeErr, "choose": chooseErr} {
			if (tc.valid && err != nil) || (!tc.valid && !errors.Is(err, automations.ErrInvalidAutomation)) {
				t.Errorf("%s with %+v: error = %v, want valid = %v", boundary, tc, err, tc.valid)
			}
		}
	}
}

func TestDateTimeEvidenceLocalYearBounds(t *testing.T) {
	t.Parallel()
	root := automations.Condition{ID: "clock", Body: automations.DateTimeCondition{Months: []int{1, 12}}}
	for _, tc := range []struct {
		instant string
		offset  int
		valid   bool
	}{
		{"0001-01-01T00:30:00Z", -3600, false},
		{"0001-01-01T00:30:00Z", -1800, true},
		{"9999-12-31T23:30:00Z", 1740, true},
		{"9999-12-31T23:30:00Z", 1800, false},
	} {
		at, err := time.Parse(time.RFC3339, tc.instant)
		if err != nil {
			t.Fatal(err)
		}
		zone := time.FixedZone("Retained/Zone", tc.offset)
		decision, _, err := automations.DecideConditions(&root, devices.EntityStateSnapshot{}, at, zone)
		if err != nil {
			t.Fatal(err)
		}
		_, err = automations.EncodeConditionDecision(decision)
		if (tc.valid && err != nil) || (!tc.valid && !errors.Is(err, automations.ErrInvalidAutomation)) {
			t.Errorf("%s offset %d: error = %v, want valid = %v", tc.instant, tc.offset, err, tc.valid)
		}
	}
}
