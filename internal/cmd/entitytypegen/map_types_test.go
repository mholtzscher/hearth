package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func mapSchema(t *testing.T, raw string) schemaNode {
	t.Helper()
	var node schemaNode
	if err := json.Unmarshal([]byte(raw), &node); err != nil {
		t.Fatal(err)
	}
	return node
}

// TestMapObjectsBindToGoMaps pins the one open object form the generator
// accepts: no properties and a scalar additionalProperties schema, as a daily
// outlook's values keyed by series.
func TestMapObjectsBindToGoMaps(t *testing.T) {
	t.Parallel()
	emitter := &typeEmitter{declarations: make(map[string]string)}
	schema := mapSchema(t, `{"type":"object","additionalProperties":false,"required":["values"],"properties":{
		"values":{"type":"object","propertyNames":{"pattern":"^[a-z]+$"},"additionalProperties":{"type":"number"}}}}`)
	if err := emitter.define("State", schema); err != nil {
		t.Fatal(err)
	}
	if got := emitter.declarations["StateValues"]; got != "type StateValues map[string]float64\n" {
		t.Fatalf("map declaration = %q", got)
	}
	if schemaComparable(schema) {
		t.Fatal("a State holding a map must not compare with ==")
	}
}

func TestMapObjectsRejectAmbiguousShapes(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		schema  string
		wantErr string
	}{
		"properties beside the map": {
			schema:  `{"type":"object","properties":{"a":{"type":"number"}},"additionalProperties":{"type":"number"}}`,
			wantErr: "cannot also declare properties",
		},
		"object values": {
			schema:  `{"type":"object","additionalProperties":{"type":"object","additionalProperties":false}}`,
			wantErr: "map values must be scalar",
		},
		"open object": {
			schema:  `{"type":"object","additionalProperties":true}`,
			wantErr: "must set additionalProperties to false",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			emitter := &typeEmitter{declarations: make(map[string]string)}
			err := emitter.define("Value", mapSchema(t, test.schema))
			if err == nil || !strings.Contains(err.Error(), test.wantErr) {
				t.Fatalf("error = %v, want it to mention %q", err, test.wantErr)
			}
		})
	}
}
