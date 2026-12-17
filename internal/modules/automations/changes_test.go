package automations_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	automationsv1 "github.com/mholtzscher/hearth/contracts/automations/v1"
	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestApplyChanges(t *testing.T) {
	t.Parallel()
	var cases []struct {
		Name    string              `json:"name"`
		Base    json.RawMessage     `json:"base"`
		Changes automations.Changes `json:"changes"`
		Expect  struct {
			Definition any                      `json:"definition"`
			Error      *automations.ChangeError `json:"error"`
		} `json:"expect"`
	}
	if err := json.Unmarshal(automationsv1.Changes, &cases); err != nil {
		t.Fatal(err)
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()
			if _, err := automations.DecodeDefinition(tc.Base); err != nil {
				t.Fatal(err)
			}
			raw, err := automations.ApplyChanges(tc.Base, tc.Changes)
			if tc.Expect.Error != nil {
				checkChangeFailure(t, tc.Expect.Error, raw, err, len(tc.Changes))
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if _, err = automations.DecodeDefinition(raw); err != nil {
				t.Fatal(err)
			}
			var got any
			if json.Unmarshal(raw, &got) != nil || !reflect.DeepEqual(got, tc.Expect.Definition) {
				t.Fatalf("got %s, want %v", raw, tc.Expect.Definition)
			}
		})
	}
}

func checkChangeFailure(t *testing.T, want *automations.ChangeError, raw []byte, err error, count int) {
	t.Helper()
	if want.Code == "invalid_definition" {
		if err != nil || want.Change != count-1 {
			t.Fatalf("expected validation after last change, got %v", err)
		}
		if _, validation := automations.DecodeDefinition(raw); validation == nil {
			t.Fatalf("accepted %s", raw)
		}
		return
	}
	failure, ok := errors.AsType[*automations.ChangeError](err)
	if !ok || *failure != *want {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestChangeCount(t *testing.T) {
	t.Parallel()
	changes := make(automations.Changes, 33)
	for i := range changes {
		changes[i] = json.RawMessage(`{"op":"set","target":"automation","pointer":"/name","value":"Changed"}`)
	}
	for _, count := range []int{0, 32, 33} {
		_, err := automations.ApplyChanges(
			[]byte(
				`{"name":"Original","enabled":false,"triggers":[],"steps":[{"kind":"delay","id":"wait","duration_ms":1}]}`,
			),
			changes[:count],
		)
		if (err == nil) != (count == 32) {
			t.Fatalf("%d changes: %v", count, err)
		}
	}
}

func TestRemovePreservesStepShapedDataInsideParameters(t *testing.T) {
	t.Parallel()
	base := []byte(
		`{"steps":[{"id":"send","kind":"command","parameters":{"steps":[{"kind":"choose","default":[1]}]}}]}`,
	)
	raw, err := automations.ApplyChanges(base, automations.Changes{
		json.RawMessage(`{"op":"remove","target":"step:send","pointer":"/parameters/steps/0/default/0"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	expected := `{"steps":[{"id":"send","kind":"command","parameters":{"steps":[{"kind":"choose","default":[]}]}}]}`
	if json.Unmarshal(raw, &got) != nil || json.Unmarshal([]byte(expected), &want) != nil ||
		!reflect.DeepEqual(got, want) {
		t.Fatalf("got %s, want %s", raw, expected)
	}
}
