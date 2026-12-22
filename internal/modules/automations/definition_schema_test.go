package automations_test

import (
	"bytes"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

func TestDateTimeConditionSchema(t *testing.T) {
	t.Parallel()
	compiler := historySchemaCompiler(t)
	const leaf = `{"id":"when","kind":"date_time"`
	for _, union := range []string{"condition", "branchCondition"} {
		schema, err := compiler.Compile("urn:hearth:schema:automation-definition:v1#/$defs/" + union)
		if err != nil {
			t.Fatal(err)
		}
		for _, test := range []struct {
			name, fields string
			valid        bool
		}{
			{"all constraints", `,"time":{"start":"22:00","end":"06:00"},"weekdays":["mon","sun"],"date":{"start":"2028-02-29","end":"2028-02-29"},"annual":{"start":"12-01","end":"02-29"},"months":[1,2,12]`, true},
			{"no constraints", "", false},
			{"missing end", `,"time":{"start":"10:00"}`, false},
			{"invalid minute", `,"time":{"start":"12:60","end":"14:00"}`, false},
			{"invalid month day", `,"annual":{"start":"04-31","end":"05-01"}`, false},
			{"first year", `,"date":{"start":"0001-01-01","end":"0001-01-01"}`, true},
			{"year zero", `,"date":{"start":"0000-12-31","end":"0001-01-01"}`, false},
			{"null date", `,"date":null`, false},
			{"duplicate weekdays", `,"weekdays":["mon","mon"]`, false},
			{"empty months", `,"months":[]`, false},
			{"invalid month", `,"months":[13]`, false},
			{"timezone override", `,"months":[1],"timezone":"UTC"`, false},
		} {
			t.Run(union+"/"+test.name, func(t *testing.T) {
				t.Parallel()
				value, decodeErr := jsonschema.UnmarshalJSON(bytes.NewBufferString(leaf + test.fields + "}"))
				if decodeErr != nil {
					t.Fatal(decodeErr)
				}
				if validation := schema.Validate(value); (validation == nil) != test.valid {
					t.Fatalf("valid = %v, want %v: %v", validation == nil, test.valid, validation)
				}
			})
		}
	}
}
