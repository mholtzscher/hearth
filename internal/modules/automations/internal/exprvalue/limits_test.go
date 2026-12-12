package exprvalue_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations/internal/exprvalue"
)

func TestEvaluatedArrayBounds(t *testing.T) {
	t.Parallel()
	for _, count := range []int{128, 129} {
		array := "[" + strings.Repeat("0,", count-1) + "0]"
		program, compileErr := exprvalue.Compile(array)
		if compileErr != nil {
			t.Fatal(compileErr)
		}
		value, outputErr := exprvalue.Evaluate(program, exprvalue.Environment{})
		if count == 128 && (outputErr != nil || string(value.JSON) != array) {
			t.Fatalf("128 elements: %s, %v", value.JSON, outputErr)
		} else if count == 129 {
			failureCode(t, outputErr, "expression_limit")
		}
	}
}

func TestEnvironmentEnvelopesPreserveValueBounds(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("x", 65534)
	deep := any(int64(1))
	for range 15 {
		deep = []any{deep}
	}
	for source, env := range map[string]exprvalue.Environment{
		`vars.value`:         {Vars: map[string]any{"value": large}},
		`vars.deep`:          {Vars: map[string]any{"deep": deep}},
		`steps.state.output`: {Steps: map[string]any{"state": map[string]any{"output": large}}},
	} {
		program, err := exprvalue.Compile(source)
		if err != nil {
			t.Fatal(err)
		}
		value, evalErr := exprvalue.Evaluate(program, env)
		if evalErr != nil {
			t.Fatalf("context envelope consumed fragment allowance: %v", evalErr)
		}
		if source != `vars.deep` && len(value.JSON) != 65536 {
			t.Fatalf("value bytes = %d", len(value.JSON))
		}
	}
	program, err := exprvalue.Compile(`true`)
	if err != nil {
		t.Fatal(err)
	}
	root := map[string]any{"x": strings.Repeat("x", 65519)}
	env := exprvalue.Environment{Run: root, Trigger: root, Vars: root, Steps: root}
	encoded, err := json.Marshal(map[string]any{"run": root, "trigger": root, "vars": root, "steps": root})
	if err != nil || len(encoded) != 262144 {
		t.Fatalf("bad exact-bound fixture: %d %v", len(encoded), err)
	}
	if _, evalErr := exprvalue.Evaluate(program, env); evalErr != nil {
		t.Fatal(evalErr)
	}
	env.Vars = map[string]any{"x": strings.Repeat("x", 65520)}
	_, err = exprvalue.Evaluate(program, env)
	failureCode(t, err, "expression_limit")
}

func TestOutputBoundsNotIntermediateGuards(t *testing.T) {
	t.Parallel()
	vars := map[string]any{"a": strings.Repeat("x", 32760), "b": strings.Repeat("x", 32760)}
	for source, want := range map[string]string{
		`len(vars.a + vars.b + "xxxxxxxxxxxxxxxx")`:                              `65536`,
		`len(join([vars.a, vars.b], "xxxxxxxxxxxxxxxx"))`:                        `65536`,
		`all([1], {len([vars.a, vars.b, "xxxxxxxxxxxxxxxx"]) == 3})`:             `true`,
		`filter([1], {len({x: vars.a, y: vars.b, z: "xxxxxxxxxxxxxxxx"}) == 3})`: `[1]`,
	} {
		if got := string(evaluate(t, source, vars).JSON); got != want {
			t.Fatalf("%s = %s; want %s", source, got, want)
		}
	}
	program, err := exprvalue.Compile(`len(vars.a + vars.a)`)
	if err != nil {
		t.Fatal(err)
	}
	value, err := exprvalue.Evaluate(
		program,
		exprvalue.Environment{Vars: map[string]any{"a": strings.Repeat("<", 6000)}},
	)
	if err != nil || value.Data != int64(12000) {
		t.Fatalf("native len = %v, %v", value.Data, err)
	}
	// Predicate intermediates do not enter the live context either.
	program, err = exprvalue.Compile(`len(filter([1], {len(map(vars.items, {[#, #]})) == 128}))`)
	if err != nil {
		t.Fatal(err)
	}
	items := make([]any, 128)
	for i := range items {
		items[i] = strings.Repeat("x", 256)
	}
	value, err = exprvalue.Evaluate(program, exprvalue.Environment{Vars: map[string]any{"items": items}})
	if err != nil || value.Data != int64(1) {
		t.Fatalf("native predicate = %v, %v", value.Data, err)
	}
}

func TestEnvironmentVariableBounds(t *testing.T) {
	t.Parallel()
	program, err := exprvalue.Compile(`true`)
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]any{}
	for i := range 64 {
		vars[strconv.Itoa(i)] = int64(0)
	}
	env := exprvalue.Environment{Vars: vars}
	if validationErr := exprvalue.ValidateEnvironment(env); validationErr != nil {
		t.Fatal(validationErr)
	}
	if _, evalErr := exprvalue.Evaluate(program, env); evalErr != nil {
		t.Fatal(evalErr)
	}
	vars["65"] = int64(0)
	failureCode(t, exprvalue.ValidateEnvironment(env), "expression_limit")
	_, err = exprvalue.Evaluate(program, env)
	failureCode(t, err, "expression_limit")
}

func TestEncodedOutputBounds(t *testing.T) {
	t.Parallel()
	for _, source := range []string{`vars.a + vars.b`, `join(["", "", ""], vars.a)`, `string(vars.a) + vars.b`} {
		for _, length := range []int{32767, 32768} {
			program, err := exprvalue.Compile(source)
			if err != nil {
				t.Fatal(err)
			}
			value, err := exprvalue.Evaluate(
				program,
				exprvalue.Environment{
					Vars: map[string]any{"a": strings.Repeat("x", length), "b": strings.Repeat("x", length)},
				},
			)
			if length == 32767 {
				if err != nil || len(value.JSON) != 65536 {
					t.Fatalf("exact bound %s: %d %+v", source, len(value.JSON), err)
				}
			} else {
				failureCode(t, err, "expression_limit")
			}
		}
	}
}
