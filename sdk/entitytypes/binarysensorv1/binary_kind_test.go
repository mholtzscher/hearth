package binarysensorv1_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdk "github.com/mholtzscher/hearth/sdk/adapter/binarysensorv1"
	"github.com/mholtzscher/hearth/sdk/entitytypes/binarysensorv1"
)

func TestBinaryKindSupport(t *testing.T) {
	t.Parallel()
	codecs, compileErr := binarysensorv1.Compile()
	if compileErr != nil {
		t.Fatal(compileErr)
	}
	for _, kind := range []string{"", "contact", "vibration"} {
		state := `{}`
		if kind != "" {
			state = `{"binary_kind":"` + kind + `"}`
		}
		raw := json.RawMessage(`{"state":` + state + `,"operations":{}}`)
		support, _, decodeErr := codecs.Support.Decode(raw)
		if decodeErr != nil {
			t.Fatalf("decode %s: %v", raw, decodeErr)
		}
		if err := binarysensorv1.ValidateSupport(support); err != nil {
			t.Fatalf("validate %s: %v", raw, err)
		}
		got := support.State.BinaryKind
		if kind == "" && got != nil || kind != "" && (got == nil || *got != kind) {
			t.Errorf("unexpected binary kind for %s: %v", raw, got)
		}
	}
}

func TestInvalidBinarySensorSupport(t *testing.T) {
	t.Parallel()
	codecs, compileErr := binarysensorv1.Compile()
	if compileErr != nil {
		t.Fatal(compileErr)
	}
	for _, raw := range []string{
		`{"state":{"binary_kind":"motion"},"operations":{}}`,
		`{"state":{"binary_kind":null},"operations":{}}`,
		`{"state":{"binary_kind":""},"operations":{}}`,
		`{"state":{"binary_kind":"` + strings.Repeat("a", 33) + `"},"operations":{}}`,
		`{"state":{"binary_kind":false},"operations":{}}`,
		`{"state":{"binary_kind":"contact","extra":true},"operations":{}}`,
		`{"state":{},"operations":{"extra":true}}`,
		`{"state":{},"operations":{},"extra":true}`,
		`{"state":{}}`,
		`{"operations":{}}`,
	} {
		if _, _, err := codecs.Support.Decode(json.RawMessage(raw)); err == nil {
			t.Errorf("decoded invalid support %s", raw)
		}
	}
}

func TestUnknownBinaryKindRejectedByTypedEntryPoints(t *testing.T) {
	t.Parallel()
	codecs, compileErr := binarysensorv1.Compile()
	if compileErr != nil {
		t.Fatal(compileErr)
	}
	input := sdk.ObservationInput{
		EntityID:          "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		State:             true,
		AdapterReceivedAt: time.Unix(0, 0).UTC(),
	}
	if _, err := sdk.NewObservation(input); err != nil {
		t.Fatalf("generic observation: %v", err)
	}
	kind := "motion"
	input.Support.State.BinaryKind = &kind
	if err := binarysensorv1.ValidateSupport(input.Support); err == nil {
		t.Error("validated unknown binary kind")
	}
	if _, err := codecs.Support.Encode(input.Support); err == nil {
		t.Error("encoded unknown binary kind")
	}
	if _, err := sdk.NewObservation(input); err == nil {
		t.Error("constructed observation with unknown binary kind")
	}
}
