package automations_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func assertConditionDecisionEvidence(t *testing.T, decision automations.ConditionDecision) {
	t.Helper()
	evidence, err := automations.EncodePreparedConditionDecisionEvidence(decision)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(evidence, []byte(`"snapshot"`)) {
		t.Fatalf("configuration repeated in evidence: %s", evidence)
	}
	snapshot := decision.DecisionSnapshot()
	if decision == automations.NotConfiguredDecision() &&
		(snapshot != nil || string(evidence) != `{"mode":"not_configured","bypass_requested":false}`) {
		t.Fatalf("unexpected unconfigured evidence: %s, snapshot: %#v", evidence, snapshot)
	}
	assembled, err := automations.DecodeConditionDecisionEvidence(evidence, snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot == nil && (assembled.DecisionMode() != automations.ConditionDecisionNotConfigured ||
		assembled.DecisionSnapshot() != nil) {
		t.Fatalf("unexpected unconfigured decision: %#v", assembled)
	}
	if !reflect.DeepEqual(assembled, decision) {
		t.Fatalf("evidence assembly = %#v, want %#v", assembled, decision)
	}
}

func TestConditionDecisionEvidenceRejectsMalformedConfiguration(t *testing.T) {
	t.Parallel()
	tree, _ := conditionTreeAndEvaluation(t, automations.ConditionTrue)
	for _, testCase := range []struct {
		raw        string
		conditions *automations.Condition
	}{
		{`{"mode":"not_configured","bypass_requested":false}`, &tree},
		{`{"mode":"evaluated","bypass_requested":false,"evaluation":` + missingEntityEvaluationJSON + `}`, nil},
		{`{"mode":"evaluated","bypass_requested":false,"evaluation":{}}`, &tree},
		{`{"mode":"bypassed","bypass_requested":true}`, nil},
		{`{"mode":"not_evaluated","bypass_requested":false}`, nil},
		{`{"mode":"not_configured","bypass_requested":false,"snapshot":{}}`, nil},
		{`{"mode":"not_configured","bypass_requested":false,"evaluation":null}`, nil},
		{`{"mode":"not_configured","bypass_requested":true}`, nil},
		{`{}`, nil},
	} {
		_, err := automations.DecodeConditionDecisionEvidence(json.RawMessage(testCase.raw), testCase.conditions)
		if !errors.Is(err, automations.ErrInvalidAutomation) {
			t.Errorf("%s: error = %v, want ErrInvalidAutomation", testCase.raw, err)
		}
	}
}
