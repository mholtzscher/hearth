package exprvalue_test

import (
	"encoding/json"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations/internal/exprvalue"
)

func TestNormalizeEvidenceDoesNotChangeIngressPolicy(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		`9223372036854776000`:  `9223372036854776000`,
		`9007199254740993`:     `9007199254740993`,
		`9223372036854775807`:  `9223372036854775807`,
		`-9223372036854775808`: `-9223372036854775808`,
		`{"n":1.0}`:            `{"n":1}`,
	} {
		got, err := exprvalue.NormalizeEvidence(json.RawMessage(raw))
		if err != nil || string(got) != want {
			t.Errorf("evidence %s = %s, %v; want %s", raw, got, err, want)
		}
	}
	_, err := exprvalue.DecodeValue(json.RawMessage(`9223372036854776000`))
	failureCode(t, err, "expression_value_invalid")
}
