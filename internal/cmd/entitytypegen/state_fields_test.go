package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func fieldSchema(t *testing.T, raw string) schemaNode {
	t.Helper()
	var node schemaNode
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		t.Fatal(err)
	}
	return node
}

func TestStateFieldsDeriveScalarsAndPresenceWithoutAllowlist(t *testing.T) {
	t.Parallel()
	state := fieldSchema(t, `{"type":"object","required":["group","mode"],"properties":{
 "group":{"type":"object","required":["zero"],"properties":{"zero":{"type":"number"},"flag":{"type":"boolean"}}},
 "mode":{"type":"string","enum":["value","choice"]},"value":{"type":"number"},"choice":{"type":"string"}},
 "oneOf":[{"required":["value"],"not":{"required":["choice"]},"properties":{"mode":{"const":"value"}}},
 {"required":["choice"],"not":{"required":["value"]},"properties":{"mode":{"const":"choice"}}}]}`)
	fields, err := deriveStateFields(repoRoot(t), state, schemaNode{}, false)
	if err != nil {
		t.Fatal(err)
	}
	want := []stateFieldModel{
		{Path: "/choice", ValueType: "string", Presence: "sometimes"},
		{Path: "/group/flag", ValueType: "boolean", Presence: "sometimes"},
		{Path: "/group/zero", ValueType: "number", Presence: "always", Quantity: &quantityModel{Unit: "1"}},
		{Path: "/mode", ValueType: "string", Presence: "always", Enum: []string{"value", "choice"}},
		{Path: "/value", ValueType: "number", Presence: "sometimes", Quantity: &quantityModel{Unit: "1"}},
	}
	if !reflect.DeepEqual(fields, want) {
		t.Fatalf("fields = %#v, want %#v", fields, want)
	}
}

func TestStateFieldAnnotationsRejectInvalidShapesAndReferences(t *testing.T) {
	t.Parallel()
	support := `{"type":"object","required":["state"],"properties":{"state":{"type":"object","required":["maximum","unit"],"properties":{"maximum":{"type":"number","minimum":1},"unit":{"type":"string","minLength":1},"optional":{"type":"number","minimum":1},"zero":{"type":"number","minimum":0},"negative":{"type":"number","minimum":-1}}}}}`
	tests := []struct{ name, state, want string }{
		{"unknown key", `{"type":"number","hearth":{"units":"V"}}`, "invalid hearth"},
		{"old kind key", `{"type":"number","hearth":{"unit":"%","kind":"brightness"}}`, "invalid hearth"},
		{"null annotation", `{"type":"number","hearth":null}`, "invalid hearth"},
		{"empty unit", `{"type":"number","hearth":{"unit":""}}`, "invalid hearth"},
		{"unknown kind", `{"type":"number","hearth":{"unit":"%","quantity_kind":"unknown"}}`, "invalid quantity kind"},
		{
			"incompatible kind",
			`{"type":"number","hearth":{"unit":"V","quantity_kind":"brightness"}}`,
			"invalid quantity kind",
		},
		{"kind without unit", `{"type":"number","hearth":{"quantity_kind":"brightness"}}`, "invalid quantity kind"},
		{
			"fixed kind dynamic unit",
			`{"type":"number","hearth":{"quantity_kind":"brightness","unit":{"root":"support","path":"/state/unit"}}}`,
			"fixed kind requires a fixed unit",
		},
		{
			"same reference in both roles",
			`{"type":"number","hearth":{"quantity_kind":{"root":"support","path":"/state/unit"},"unit":{"root":"support","path":"/state/unit"}}}`,
			"cannot be both unit and quantity kind",
		},
		{"wrong unit", `{"type":"number","hearth":{"unit":42}}`, "invalid hearth"},
		{
			"unknown reference key",
			`{"type":"number","hearth":{"unit":{"root":"support","path":"/state/unit","typo":true}}}`,
			"invalid hearth",
		},
		{"wrong root", `{"type":"number","hearth":{"unit":{"root":"state","path":"/unit"}}}`, "invalid hearth"},
		{"bad path", `{"type":"number","hearth":{"unit":{"root":"support","path":"/state/Unit"}}}`, "invalid hearth"},
		{
			"missing reference",
			`{"type":"number","hearth":{"unit":{"root":"support","path":"/state/missing"}}}`,
			"unresolved",
		},
		{
			"numeric unit",
			`{"type":"number","hearth":{"unit":{"root":"support","path":"/state/maximum"}}}`,
			"string support",
		},
		{"string annotation", `{"type":"string","hearth":{"unit":"1"}}`, "numeric scalar"},
		{"boolean annotation", `{"type":"boolean","hearth":{}}`, "requires binary_kind"},
		{"container annotation", `{"type":"object","hearth":{}}`, "numeric scalar"},
		{"array annotation", `{"type":"array","items":{"type":"number","hearth":{"unit":"1"}}}`, "array paths"},
		{
			"removed percent_of is an unknown key",
			`{"type":"number","hearth":{"percent_of":{"root":"support","path":"/state/maximum"}}}`,
			"invalid hearth",
		},
		{
			"conflicting branch",
			`{"type":"object","properties":{"value":{"type":"number"}},"oneOf":[{"properties":{"value":{"type":"integer","hearth":{"unit":"V"}}}}]}`,
			"ambiguous",
		},
		{"reference schema", `{"type":"number","$ref":"#/$defs/value"}`, "unsupported semantic"},
		{
			"hidden annotation",
			`{"type":"object","patternProperties":{".*":{"type":"number","hearth":{"unit":"V"}}}}`,
			"unsupported hearth",
		},
		{"unsupported allOf", `{"type":"number","allOf":[{"hearth":{"unit":"V"}}]}`, "unsupported semantic"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			_, err := deriveStateFields(repoRoot(t), fieldSchema(t, test.state), fieldSchema(t, support), false)
			if err == nil || !strings.Contains(err.Error(), test.want) ||
				(!strings.Contains(err.Error(), `field ""`) && test.name != "same reference in both roles") {
				t.Fatalf("error = %v, want field context and %q", err, test.want)
			}
		})
	}
}

func TestInterpretationReferenceRolesCannotConflictAcrossFields(t *testing.T) {
	t.Parallel()
	state := fieldSchema(
		t,
		`{"type":"object","properties":{"a":{"type":"number","hearth":{"unit":{"root":"support","path":"/state/shared"}}},"b":{"type":"number","hearth":{"quantity_kind":{"root":"support","path":"/state/shared"},"unit":"%"}}}}`,
	)
	support := fieldSchema(
		t,
		`{"type":"object","properties":{"state":{"type":"object","properties":{"shared":{"type":"string"}}}}}`,
	)
	_, err := deriveStateFields(repoRoot(t), state, support, false)
	if err == nil || !strings.Contains(err.Error(), "cannot be both unit and quantity kind") {
		t.Fatalf("cross-field conflict = %v", err)
	}
}

//nolint:gocognit // The table compares fixed and optional schema interpretations.
func TestStateFieldsDeriveRequiredAndOptionalInterpretation(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"numericsensor", "numericsetting", "brightness"} {
		model, err := loadModel(filepath.Join(repoRoot(t), "sdk", "entitytypes", name+"v1", "entitytype.json"))
		if err != nil {
			t.Fatal(err)
		}
		var numeric *quantityModel
		for _, field := range model.StateFields {
			if field.Quantity != nil {
				numeric = field.Quantity
			}
		}
		if numeric == nil {
			t.Fatalf("%s missing numeric field", name)
		}
		if numeric.UnitOptional != (name == "numericsetting") {
			t.Fatalf("%s optional = %v", name, numeric.UnitOptional)
		}
		if name == "brightness" && numeric.Unit != "%" {
			t.Fatalf("brightness unit = %v", numeric.Unit)
		}
		if name == "brightness" && numeric.Kind != "brightness" {
			t.Fatalf("brightness kind = %v", numeric.Kind)
		}
		if name != "brightness" {
			kind, ok := numeric.Kind.(referenceManifest)
			if !ok || kind.Path != "/state/quantity_kind" || !numeric.KindOptional {
				t.Fatalf("%s kind reference = %+v, optional %v", name, numeric.Kind, numeric.KindOptional)
			}
			behavior := string(renderBehavior(model).content)
			if !strings.Contains(
				behavior,
				`quantitykind.ValidateSupport(support, "/state/quantity_kind", "/state/unit", "")`,
			) {
				t.Fatalf("%s missing generated kind validation: %s", name, behavior)
			}
		}
	}
}

func TestInterpretationReferencesFollowRequiredAncestors(t *testing.T) {
	t.Parallel()
	state := fieldSchema(t, `{"type":"number","hearth":{"unit":{"root":"support","path":"/state/unit"}}}`)
	for _, test := range []struct {
		name, support string
		optional      bool
	}{
		{"optional ancestor", `{"type":"object","properties":{"state":{"type":"object","required":["unit"],"properties":{"unit":{"type":"string","minLength":1}}}}}`, true},
		{"required ancestors", `{"type":"object","required":["state"],"properties":{"state":{"type":"object","required":["unit"],"properties":{"unit":{"type":"string","minLength":1}}}}}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			fields, err := deriveStateFields(repoRoot(t), state, fieldSchema(t, test.support), false)
			if err != nil || len(fields) != 1 || fields[0].Quantity.UnitOptional != test.optional {
				t.Fatalf("fields=%+v error=%v optional=%v", fields, err, test.optional)
			}
		})
	}
}

func TestStateFieldsJSONIsOwnedAndChecked(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	models := []entityTypeModel{
		{
			Package: "pressurev1",
			TypeID:  "hearth.pressure/v1",
			StateFields: []stateFieldModel{
				{Path: "", ValueType: "number", Presence: "always", Quantity: &quantityModel{Unit: "hPa"}},
			},
		},
	}
	outputs, renderErr := stateFieldOutputs(root, models)
	if renderErr != nil {
		t.Fatal(renderErr)
	}
	generated := outputs[1]
	if !strings.Contains(string(generated.content), `"quantity": {`) ||
		!strings.Contains(string(generated.content), `"unit": "hPa"`) {
		t.Fatalf("JSON = %s", generated.content)
	}
	if err := applyOutputs(root, []output{generated}, true); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing = %v", err)
	}
	if err := applyOutputs(root, []output{generated}, false); err != nil {
		t.Fatal(err)
	}
	if err := applyOutputs(root, []output{generated}, true); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(generated.path, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := applyOutputs(root, []output{generated}, true); err == nil || !strings.Contains(err.Error(), "stale") {
		t.Fatalf("stale = %v", err)
	}
	if err := applyOutputs(root, nil, true); err == nil || !strings.Contains(err.Error(), "orphaned") {
		t.Fatalf("orphan = %v", err)
	}
}

func TestStateFieldsCatalogQuantityKindNames(t *testing.T) {
	t.Parallel()
	model, err := loadModel(filepath.Join(repoRoot(t), "sdk", "entitytypes", "numericsensorv1", "entitytype.json"))
	if err != nil {
		t.Fatal(err)
	}
	outputs, err := stateFieldOutputs(t.TempDir(), []entityTypeModel{model})
	if err != nil {
		t.Fatal(err)
	}
	var document struct {
		Types map[string]map[string]struct {
			Quantity map[string]any `json:"quantity"`
		} `json:"types"`
	}
	if decodeErr := json.Unmarshal(outputs[1].content, &document); decodeErr != nil {
		t.Fatal(decodeErr)
	}
	quantity := document.Types[model.TypeID][""].Quantity
	if _, ok := quantity["quantity_kind"]; !ok {
		t.Fatalf("missing quantity_kind: %v", quantity)
	}
	if quantity["quantity_kind_optional"] != true {
		t.Fatalf("missing optional declaration: %v", quantity)
	}
	if _, ok := quantity["kind"]; ok {
		t.Fatalf("old kind key present: %v", quantity)
	}
	if _, ok := quantity["kind_optional"]; ok {
		t.Fatalf("old optional key present: %v", quantity)
	}
}

func TestRangeAnnotationsRequireNumericRequiredBounds(t *testing.T) {
	t.Parallel()
	support := fieldSchema(
		t,
		`{"type":"object","required":["minimum","maximum","text"],"properties":{"minimum":{"type":"number"},"maximum":{"type":"integer"},"optional":{"type":"number"},"text":{"type":"string"}}}`,
	)
	for _, tc := range []struct {
		name, rangeJSON string
		valid           bool
	}{
		{"literal", `{"minimum":0,"maximum":100}`, true},
		{"support", `{"minimum":{"root":"support","path":"/minimum"},"maximum":{"root":"support","path":"/maximum"}}`, true},
		{"equal", `{"minimum":100,"maximum":100}`, false},
		{"reversed", `{"minimum":100,"maximum":0}`, false},
		{"optional", `{"minimum":0,"maximum":{"root":"support","path":"/optional"}}`, false},
		{"text", `{"minimum":0,"maximum":{"root":"support","path":"/text"}}`, false},
		{"missing", `{"minimum":0}`, false},
		{"extra", `{"minimum":0,"maximum":100,"guess":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := fieldSchema(t, `{"type":"number","hearth":{"range":`+tc.rangeJSON+`}}`)
			fields, err := deriveStateFields(repoRoot(t), state, support, false)
			if (err == nil) != tc.valid {
				t.Fatalf("derive = %v", err)
			}
			if tc.valid && fields[0].Quantity.Range == nil {
				t.Fatal("range missing")
			}
		})
	}
}

func TestScaleAnnotationsRequireOptionalSupportObjectAndRange(t *testing.T) {
	t.Parallel()
	support := fieldSchema(
		t,
		`{"type":"object","required":["minimum","maximum","fixed"],"properties":{"minimum":{"type":"number"},"maximum":{"type":"number"},"scale":{"type":"object","additionalProperties":false,"properties":{"standard":{"type":"string"}}},"fixed":{"type":"object","additionalProperties":false,"properties":{"standard":{"type":"string"}}},"text":{"type":"string"}}}`,
	)
	bounded := `"range":{"minimum":{"root":"support","path":"/minimum"},"maximum":{"root":"support","path":"/maximum"}},`
	for _, tc := range []struct {
		name, annotation, want string
	}{
		{"optional object", bounded + `"scale":{"root":"support","path":"/scale"}`, ""},
		{"without a range", `"scale":{"root":"support","path":"/scale"}`, "requires a declared range"},
		{"required object", bounded + `"scale":{"root":"support","path":"/fixed"}`, "optional support property"},
		{"not an object", bounded + `"scale":{"root":"support","path":"/text"}`, "support object"},
		{"missing", bounded + `"scale":{"root":"support","path":"/absent"}`, "unresolved"},
		{"literal", bounded + `"scale":"us_aqi"`, "invalid hearth"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			state := fieldSchema(t, `{"type":"number","hearth":{`+tc.annotation+`}}`)
			fields, err := deriveStateFields(repoRoot(t), state, support, false)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("derive = %v", err)
				}
				if fields[0].Quantity.Scale != (referenceManifest{Root: "support", Path: "/scale"}) {
					t.Fatalf("scale = %#v", fields[0].Quantity.Scale)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("derive = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestBinaryKindRequiresOptionalStringReferenceOnBoolean(t *testing.T) {
	t.Parallel()
	const ref = `{"root":"support","path":"/meaning"}`
	const state = `{"type":"boolean","hearth":{"binary_kind":` + ref + `}}`
	const support = `{"type":"object","properties":{"meaning":{"type":"string"}}}`
	fields, err := deriveStateFields(repoRoot(t), fieldSchema(t, state), fieldSchema(t, support), false)
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(fields)
	if err != nil || string(data) != `[{"value_type":"boolean","presence":"always","binary_kind":`+ref+`}]` {
		t.Fatalf("boolean field = %s, %v", data, err)
	}
	behavior := renderBehavior(entityTypeModel{Package: "fixture", StateFields: fields})
	if !strings.Contains(string(behavior.content), `binarykind.ValidateSupport(support, "/meaning")`) {
		t.Fatalf("missing binary kind validation: %s", behavior.content)
	}
	for _, tc := range []struct{ name, state, support string }{
		{"numeric", strings.Replace(state, "boolean", "number", 1), support},
		{"fixed", strings.Replace(state, ref, `"contact"`, 1), support},
		{"mixed", strings.Replace(state, `"binary_kind"`, `"unit":"1","binary_kind"`, 1), support},
		{"missing", state, `{"type":"object"}`},
		{"required", state, strings.Replace(support, `"properties"`, `"required":["meaning"],"properties"`, 1)},
		{"wrong type", state, strings.Replace(support, "string", "number", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, deriveErr := deriveStateFields(repoRoot(t), fieldSchema(t, tc.state), fieldSchema(t, tc.support), false)
			if deriveErr == nil {
				t.Fatal("accepted invalid binary kind annotation")
			}
		})
	}
}

func TestBinaryKindCannotShareNumericInterpretationPaths(t *testing.T) {
	t.Parallel()
	support := fieldSchema(t, `{"type":"object","properties":{"shared":{"type":"string"}}}`)
	for _, tc := range []struct{ key, role string }{
		{"unit", "unit"},
		{"quantity_kind", "quantity kind"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			t.Parallel()
			state := fieldSchema(t, `{"type":"object","properties":{
				"flag":{"type":"boolean","hearth":{"binary_kind":{"root":"support","path":"/shared"}}},
				"value":{"type":"number","hearth":{"`+tc.key+`":{"root":"support","path":"/shared"}}}
			}}`)
			_, err := deriveStateFields(repoRoot(t), state, support, false)
			want := `support reference "/shared" cannot be both ` + tc.role + " and binary kind"
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("error = %v, want %q", err, want)
			}
		})
	}
}

func TestOnlyBinaryKindCodecsValidateSupport(t *testing.T) {
	t.Parallel()
	model := entityTypeModel{Package: "fixture", StateFields: []stateFieldModel{{ValueType: "boolean"}}}
	if strings.Contains(string(renderCodecs(model).content), "ValidateSupport") {
		t.Error("plain boolean codec gained support validation")
	}
	model.StateFields[0].BinaryKind = &referenceManifest{Root: "support", Path: "/meaning"}
	if !strings.Contains(string(renderCodecs(model).content), "json.RawMessage(raw), ValidateSupport)") {
		t.Error("binary kind codec lacks support validation")
	}
}
