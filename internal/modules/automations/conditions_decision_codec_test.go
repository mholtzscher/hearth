package automations_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// conditionTreeAndEvaluation builds one group tree whose leaves produce results,
// returning both the normalized tree and its evaluation.
func conditionTreeAndEvaluation(
	t *testing.T,
	results ...automations.ConditionResult,
) (automations.Condition, automations.ConditionEvaluation) {
	t.Helper()
	children := make([]automations.Condition, 0, len(results))
	entries := make([]devices.EntityStateSnapshotEntry, 0, len(results))
	for index, want := range results {
		entity := conditionEntity(index + 1)
		children = append(children, conditionLeaf(
			"leaf-"+string(rune('a'+index)), entity, "", automations.ComparisonEqual, "true", nil,
		))
		switch want {
		case automations.ConditionTrue:
			entries = append(entries, conditionState(entity, "true", conditionTime()))
		case automations.ConditionFalse:
			entries = append(entries, conditionState(entity, "false", conditionTime()))
		case automations.ConditionUnknown:
			entries = append(entries, conditionMissingState(entity))
		default:
			t.Fatalf("unsupported leaf result %q", want)
		}
	}
	tree := conditionGroup(automations.ConditionAll, children...)
	return tree, mustEvaluateCondition(t, tree, conditionSnapshot(entries...), conditionTime())
}

// Every decision mode round-trips through the strict codec unchanged, including
// an evaluated tree. bypass_requested is derived from the mode, so a bypassed
// decision encodes true and every other mode encodes false.
func TestAutomationConditionDecisionRoundTrip(t *testing.T) {
	t.Parallel()
	trueTree, trueEvaluation := conditionTreeAndEvaluation(
		t,
		automations.ConditionTrue,
		automations.ConditionTrue,
	)
	unknownTree, unknownEvaluation := conditionTreeAndEvaluation(
		t,
		automations.ConditionTrue,
		automations.ConditionUnknown,
	)
	falseTree, falseEvaluation := conditionTreeAndEvaluation(t, automations.ConditionFalse)
	cases := []struct {
		name     string
		decision automations.ConditionDecision
		bypass   bool
	}{
		{"not configured", automations.NotConfiguredDecision(), false},
		{"not evaluated", automations.NotEvaluatedDecision(trueTree), false},
		{"bypassed", automations.BypassedDecision(unknownTree), true},
		{"evaluated true", automations.EvaluatedDecision(trueTree, trueEvaluation), false},
		{"evaluated false", automations.EvaluatedDecision(falseTree, falseEvaluation), false},
		{"evaluated unknown", automations.EvaluatedDecision(unknownTree, unknownEvaluation), false},
	}
	for _, testCase := range cases {
		raw, err := automations.EncodeConditionDecision(testCase.decision)
		if err != nil {
			t.Errorf("%s: encode: %v", testCase.name, err)
			continue
		}
		if testCase.decision.BypassRequested() != testCase.bypass {
			t.Errorf("%s: bypass = %v, want %v", testCase.name, testCase.decision.BypassRequested(), testCase.bypass)
		}
		wantBypassJSON := `"bypass_requested":false`
		if testCase.bypass {
			wantBypassJSON = `"bypass_requested":true`
		}
		if !bytes.Contains(raw, []byte(wantBypassJSON)) {
			t.Errorf("%s: encoded bypass flag = %s, want %s", testCase.name, raw, wantBypassJSON)
		}
		decoded, err := automations.DecodeConditionDecision(raw)
		if err != nil {
			t.Errorf("%s: decode: %v", testCase.name, err)
			continue
		}
		if !reflect.DeepEqual(decoded, testCase.decision) {
			t.Errorf("%s: decoded = %#v, want %#v", testCase.name, decoded, testCase.decision)
		}
		again, err := automations.EncodeConditionDecision(decoded)
		if err != nil || !bytes.Equal(again, raw) {
			t.Errorf("%s: second encoding = %s, %v; want %s", testCase.name, again, err, raw)
		}
		assertConditionDecisionEvidence(t, testCase.decision)
	}
}

const decisionLeafJSON = `{"id":"leaf","kind":"entity_state",` +
	`"entity_id":"ent_01890f47-7a6b-7c4d-8e9f-000000000001","value_pointer":"","operator":"eq","operand":true}`

const missingEntityNodeJSON = `{"id":"leaf","kind":"entity_state","result":"unknown","unknown_reason":"entity_missing"}`

const missingEntityEvaluationJSON = `{"evaluated_at":"2026-01-02T03:04:05Z","result":"unknown",` +
	`"nodes":[` + missingEntityNodeJSON + `]}`

// The decoder rejects missing or contradictory provenance rather than
// silently deriving a replacement for malformed retained data.
func TestAutomationConditionDecisionRejectsInvalidBypassFlag(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{"mode":"not_configured","bypass_requested":true}`,
		`{"mode":"bypassed","bypass_requested":false,"snapshot":` + decisionLeafJSON + `}`,
		`{"mode":"not_configured"}`,
		`{"mode":"not_configured","bypass_requested":null}`,
	} {
		if _, err := automations.DecodeConditionDecision(
			json.RawMessage(raw),
		); !errors.Is(
			err,
			automations.ErrInvalidAutomation,
		) {
			t.Fatalf("decoded malformed decision %s: %v", raw, err)
		}
	}
}

type unsupportedConditionDecision struct{ automations.ConditionDecision }

func TestConditionDecisionEncoderRejectsUnsupportedRepresentations(t *testing.T) {
	t.Parallel()
	for _, decision := range []automations.ConditionDecision{
		nil, (*unsupportedConditionDecision)(nil), unsupportedConditionDecision{automations.NotConfiguredDecision()},
	} {
		if _, err := automations.EncodeConditionDecision(decision); !errors.Is(err, automations.ErrInvalidAutomation) {
			t.Fatalf("encoded unsupported decision %T: %v", decision, err)
		}
	}
}

// A selected JSON null survives the codec as real evidence, distinct from a
// missing selection on a missing-Entity leaf.
func TestAutomationConditionDecisionSelectedNullIsEvidence(t *testing.T) {
	t.Parallel()
	entity := conditionEntity(1)
	observedAt := conditionTime().Add(-time.Minute)
	nullTree := conditionLeaf("leaf", entity, "/level", automations.ComparisonEqual, "null", nil)
	nullEvaluation := mustEvaluateCondition(
		t, nullTree, conditionSnapshot(conditionState(entity, `{"level":null}`, observedAt)), conditionTime(),
	)
	if len(nullEvaluation.Nodes) != 1 ||
		string(nullEvaluation.Nodes[0].Evidence.(automations.KnownStateEvidence).SelectedValue) != "null" {
		t.Fatalf("selected null evidence = %#v", nullEvaluation.Nodes)
	}
	missingTree := conditionLeaf("leaf", entity, "", automations.ComparisonEqual, "true", nil)
	missingEvaluation := mustEvaluateCondition(
		t, missingTree, conditionSnapshot(conditionAbsent(entity)), conditionTime(),
	)
	nullDecision := automations.EvaluatedDecision(nullTree, nullEvaluation)
	missingDecision := automations.EvaluatedDecision(missingTree, missingEvaluation)
	raw, err := automations.EncodeConditionDecision(nullDecision)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := automations.DecodeConditionDecision(raw)
	if err != nil {
		t.Fatal(err)
	}
	evaluation := decoded.DecisionEvaluation()
	if evaluation.Result != automations.ConditionTrue || len(evaluation.Nodes) != 1 {
		t.Fatalf("decoded evaluation = %#v, want true with one leaf", evaluation)
	}
	leaf := evaluation.Nodes[0].Evidence.(automations.KnownStateEvidence)
	if string(leaf.SelectedValue) != "null" || leaf.Observation.ObservationID != conditionObservationID(entity) ||
		!leaf.Observation.ObservedAt.Equal(observedAt) {
		t.Fatalf("decoded selected null evidence = %#v", leaf)
	}
	raw, err = automations.EncodeConditionDecision(missingDecision)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err = automations.DecodeConditionDecision(raw)
	if err != nil {
		t.Fatal(err)
	}
	node := decoded.DecisionEvaluation().Nodes[0].Evidence.(automations.UnknownStateEvidence)
	if node.SelectedValue != nil || node.Observation != nil {
		t.Fatalf("missing Entity evidence = %#v, want no value or Observation evidence", node)
	}
}

// Malformed decision JSON, including an empty or whitespace-only payload, is a
// permanent invalid-input error. A well-formed decision whose snapshot or
// evidence is merely unusual is deliberately accepted: reads decode the
// retained decision and trust it rather than re-proving it.
func TestDecodeAutomationConditionDecisionRejectsMalformedJSON(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"whitespace only", "   "},
		{"array", `[]`},
		{"unknown field", `{"mode":"not_configured","bypass_requested":false,"extra":1}`},
		{"trailing content", `{"mode":"not_configured","bypass_requested":false} {}`},
		{"mode null", `{"mode":null,"bypass_requested":false}`},
		{"mode missing", `{"bypass_requested":false}`},
		{"snapshot is not an object", `{"mode":"not_evaluated","bypass_requested":false,"snapshot":[]}`},
		{"not_configured with a snapshot", `{"mode":"not_configured","bypass_requested":false,` +
			`"snapshot":` + decisionLeafJSON + `}`},
		{"not_evaluated without a snapshot", `{"mode":"not_evaluated","bypass_requested":false}`},
		{"not_evaluated with an evaluation", `{"mode":"not_evaluated","bypass_requested":false,` +
			`"snapshot":` + decisionLeafJSON + `,"evaluation":` + missingEntityEvaluationJSON + `}`},
		{"evaluated without a snapshot", `{"mode":"evaluated","bypass_requested":false,` +
			`"evaluation":` + missingEntityEvaluationJSON + `}`},
		{"evaluated without an evaluation", `{"mode":"evaluated","bypass_requested":false,` +
			`"snapshot":` + decisionLeafJSON + `}`},
		{"unknown mode", `{"mode":"mystery","bypass_requested":false}`},
	}
	for _, testCase := range cases {
		if _, err := automations.DecodeConditionDecision(json.RawMessage(testCase.raw)); !errors.Is(
			err, automations.ErrInvalidAutomation,
		) {
			t.Errorf("%s: error = %v, want ErrInvalidAutomation", testCase.name, err)
		}
	}
}

// The strict snapshot decoder must still accept a selected empty value_pointer: the
// schema requires the pointer member, not a nonempty value.
func TestDecodeAutomationConditionDecisionAcceptsSelectedEmptyPointer(t *testing.T) {
	t.Parallel()
	raw := `{"mode":"not_evaluated","bypass_requested":false,"snapshot":` +
		`{"id":"root","kind":"all","children":[` +
		`{"id":"leaf","kind":"entity_state","entity_id":"` + string(conditionEntity(1)) +
		`","value_pointer":"","operator":"eq","operand":true}]}}`
	decision, err := automations.DecodeConditionDecision(json.RawMessage(raw))
	if err != nil {
		t.Fatalf("selected empty value_pointer: %v", err)
	}
	leaf := decision.DecisionSnapshot().Body.(automations.AllCondition).Children[0]
	if leaf.Body.(automations.EntityStateCondition).Pointer != "" {
		t.Fatalf("decoded empty pointer = %#v", leaf.Body.(automations.EntityStateCondition))
	}
}

// The strict decision decoder rejects explicit null placeholders for every
// optional pointer member except selected_value, where JSON null is real
// evidence. An absent member stays valid.
func TestDecodeAutomationConditionDecisionRejectsExplicitNullPlaceholders(t *testing.T) {
	t.Parallel()
	entity := string(conditionEntity(1))
	observation := string(conditionObservationID(conditionEntity(1)))
	evaluatedAt := conditionTime().Format(time.RFC3339Nano)
	missing := strings.TrimSuffix(missingEntityNodeJSON, "}")
	nullOperandSnapshot := `{"id":"leaf","kind":"entity_state","entity_id":"` + entity +
		`","value_pointer":"","operator":"eq","operand":null}`
	evaluatedDecision := func(snapshot, result, nodes string) string {
		return `{"mode":"evaluated","bypass_requested":false,"snapshot":` + snapshot +
			`,"evaluation":{"evaluated_at":"` + evaluatedAt + `","result":"` + result + `","nodes":` + nodes + `}}`
	}
	cases := []struct {
		name  string
		raw   string
		valid bool
	}{
		{
			name: "snapshot explicit null",
			raw:  `{"mode":"not_configured","bypass_requested":false,"snapshot":null}`,
		},
		{
			name: "evaluation explicit null",
			raw:  `{"mode":"evaluated","bypass_requested":false,"snapshot":` + decisionLeafJSON + `,"evaluation":null}`,
		},
		{
			name: "node unknown_reason explicit null",
			raw: evaluatedDecision(
				decisionLeafJSON,
				"unknown",
				`[{"id":"leaf","kind":"entity_state","result":"unknown","unknown_reason":null}]`,
			),
		},
		{
			name: "node observation_id explicit null",
			raw: evaluatedDecision(
				decisionLeafJSON, "true",
				`[{"id":"leaf","kind":"entity_state","result":"true","selected_value":true,"observation_id":null,`+
					`"observed_at":"`+evaluatedAt+`"}]`,
			),
		},
		{
			name: "node observed_at explicit null",
			raw: evaluatedDecision(
				decisionLeafJSON,
				"true",
				`[{"id":"leaf","kind":"entity_state","result":"true","selected_value":true,"observation_id":"`+observation+`",`+
					`"observed_at":null}]`,
			),
		},
		{
			name: "selected_value explicit null is evidence",
			raw: evaluatedDecision(
				nullOperandSnapshot,
				"true",
				`[{"id":"leaf","kind":"entity_state","result":"true","selected_value":null,"observation_id":"`+observation+`",`+
					`"observed_at":"`+evaluatedAt+`"}]`,
			),
			valid: true,
		},
		{
			name: "missing Entity with null observation_id",
			raw:  evaluatedDecision(decisionLeafJSON, "unknown", "["+missing+`,"observation_id":null}]`),
		},
		{
			name: "missing Entity with null observed_at",
			raw:  evaluatedDecision(decisionLeafJSON, "unknown", "["+missing+`,"observed_at":null}]`),
		},
		{
			name: "absent optional members remain valid",
			raw: `{"mode":"evaluated","bypass_requested":false,"snapshot":` + decisionLeafJSON +
				`,"evaluation":` + missingEntityEvaluationJSON + `}`,
			valid: true,
		},
	}
	for _, testCase := range cases {
		decision, err := automations.DecodeConditionDecision(json.RawMessage(testCase.raw))
		if testCase.valid {
			if err != nil {
				t.Errorf("%s: %v, want a valid decision", testCase.name, err)
				continue
			}
			if decision.DecisionMode() != automations.ConditionDecisionEvaluated {
				t.Errorf("%s: mode = %q, want evaluated", testCase.name, decision.DecisionMode())
			}
			continue
		}
		if !errors.Is(err, automations.ErrInvalidAutomation) {
			t.Errorf("%s: error = %v, want ErrInvalidAutomation", testCase.name, err)
		}
	}
}

// The codec is deterministic: encoding the same decision twice yields identical
// bytes and never embeds a definition.
func TestEncodeAutomationConditionDecisionIsDeterministic(t *testing.T) {
	t.Parallel()
	tree, evaluation := conditionTreeAndEvaluation(t, automations.ConditionTrue)
	offset := time.FixedZone("offset", 2*60*60)
	evaluation.EvaluatedAt = conditionTime().In(offset)
	leaf := evaluation.Nodes[0].Evidence.(automations.KnownStateEvidence)
	leaf.Observation.ObservedAt = conditionTime().Add(-time.Minute).In(offset)
	evaluation.Nodes[0].Evidence = leaf
	decision := automations.EvaluatedDecision(tree, evaluation)
	first, err := automations.EncodeConditionDecision(decision)
	if err != nil {
		t.Fatal(err)
	}
	second, err := automations.EncodeConditionDecision(decision)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(first, second) {
		t.Fatalf("encoding is not deterministic:\n%s\n%s", first, second)
	}
	if strings.Contains(string(first), `"steps"`) || strings.Contains(string(first), `"triggers"`) {
		t.Fatalf("decision encoding embeds a definition: %s", first)
	}
	if !bytes.Contains(first, []byte(`"evaluated_at":"2026-01-02T03:04:05Z"`)) ||
		!bytes.Contains(first, []byte(`"observed_at":"2026-01-02T03:03:05Z"`)) {
		t.Fatalf("expected UTC evaluation and observation times: %s", first)
	}
}
