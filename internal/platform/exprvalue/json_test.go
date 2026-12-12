package exprvalue_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/platform/exprvalue"
)

func TestDecoderBounds(t *testing.T) {
	t.Parallel()
	for extra, boundary := range []string{"at", "beyond"} {
		members := make([]string, 128+extra)
		for i := range members {
			members[i] = fmt.Sprintf(`"k%d":0`, i)
		}
		// Root plus 64 arrays and 8127 leaves gives exactly 8192 nodes.
		groups := make([][]int, 64)
		for i := range groups {
			groups[i] = make([]int, 128)
		}
		groups[63] = groups[63][:63+extra]
		nodes, err := json.Marshal(groups)
		if err != nil {
			t.Fatal(err)
		}
		for name, raw := range map[string]string{
			"array":  `[` + strings.Repeat(`0,`, 127+extra) + `0]`,
			"object": `{` + strings.Join(members, ",") + `}`,
			"depth":  strings.Repeat(`[`, 15+extra) + `0` + strings.Repeat(`]`, 15+extra),
			"string": `"` + strings.Repeat("x", 65534+extra) + `"`,
			"raw":    "0" + strings.Repeat(" ", 65535+extra),
			"nodes":  string(nodes),
		} {
			t.Run(name+"/"+boundary, func(t *testing.T) {
				t.Parallel()
				_, ingressErr := exprvalue.DecodeValue(json.RawMessage(raw))
				_, evidenceErr := exprvalue.NormalizeEvidence(json.RawMessage(raw))
				if extra == 1 {
					failureCode(t, ingressErr, "expression_limit")
					failureCode(t, evidenceErr, "expression_limit")
				} else if ingressErr != nil || evidenceErr != nil {
					t.Fatalf("at limit: DecodeValue = %v, NormalizeEvidence = %v", ingressErr, evidenceErr)
				}
			})
		}
	}
}

func TestDecodersRejectMalformedValues(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{`{"x":1,"x":2}`, `1 2`, `1e309`, `1e-400`, `1e-1000000000`, `NaN`, "\"\xff\""} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			_, err := exprvalue.DecodeValue(json.RawMessage(raw))
			failureCode(t, err, "expression_value_invalid")
			_, err = exprvalue.NormalizeEvidence(json.RawMessage(raw))
			failureCode(t, err, "expression_value_invalid")
		})
	}
}
