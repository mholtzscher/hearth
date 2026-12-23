package binarykind_test

import (
	"encoding/json"
	"testing"

	"github.com/mholtzscher/hearth/sdk/entitytypes/binarykind"
)

func TestValidateSupport(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		raw   string
		valid bool
	}{
		{`{"reading":{}}`, true},
		{`{"reading":{"kind":"contact"}}`, true},
		{`{"reading":{"kind":"vibration"}}`, true},
		{`{"reading":{"kind":"Contact"}}`, false},
		{`{"reading":{"kind":"vibration "}}`, false},
		{`{"reading":{"kind":"motion"}}`, false},
		{`{"reading":{"kind":""}}`, false},
		{`{"reading":{"kind":null}}`, false},
		{`{"reading":{"kind":true}}`, false},
		{`{"reading":42}`, false},
	} {
		err := binarykind.ValidateSupport(json.RawMessage(tc.raw), "/reading/kind")
		if (err == nil) != tc.valid {
			t.Errorf("support %s: want valid=%t, got error %v", tc.raw, tc.valid, err)
		}
	}
}
