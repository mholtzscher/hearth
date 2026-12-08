package numericsensorv1_test

import (
	"encoding/json"
	"testing"

	"github.com/mholtzscher/hearth/sdk/adapter"
	sdk "github.com/mholtzscher/hearth/sdk/adapter/numericsensorv1"
)

// The examples cover scales the schema accepts but semantics reject; these are
// shapes the support schema itself rejects before any semantic check.
func TestScaleSupportSchemaRejectsMalformedScales(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ name, scale string }{
		{"standard and kind", "{\"standard\":\"us_aqi\",\"kind\":\"continuous\"}"},
		{"unknown standard", "{\"standard\":\"nz_aqi\"}"},
		{"kind without bands", "{\"kind\":\"category\"}"},
		{"unknown concern", "{\"kind\":\"category\",\"bands\":[{\"from\":1,\"words\":\"Low\",\"concern\":\"warm\"},{\"from\":2,\"words\":\"High\",\"concern\":\"high\"}]}"},
		{"too many bands", "{\"kind\":\"category\",\"bands\":[{\"from\":1,\"words\":\"1\",\"concern\":\"normal\"},{\"from\":2,\"words\":\"2\",\"concern\":\"normal\"},{\"from\":3,\"words\":\"3\",\"concern\":\"normal\"},{\"from\":4,\"words\":\"4\",\"concern\":\"normal\"},{\"from\":5,\"words\":\"5\",\"concern\":\"normal\"},{\"from\":6,\"words\":\"6\",\"concern\":\"normal\"},{\"from\":7,\"words\":\"7\",\"concern\":\"normal\"},{\"from\":8,\"words\":\"8\",\"concern\":\"normal\"},{\"from\":9,\"words\":\"9\",\"concern\":\"normal\"}]}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var support sdk.Support
			raw := "{\"state\":{\"minimum\":0,\"maximum\":500,\"unit\":\"index\",\"scale\":" + tc.scale + "},\"operations\":{}}"
			if err := json.Unmarshal([]byte(raw), &support); err != nil {
				t.Fatal(err)
			}
			_, err := sdk.NewEntityDescriptor(
				adapter.EntityMetadata{Key: "sensor", ExternalID: "sensor", Name: "Sensor"},
				support,
			)
			if err == nil {
				t.Fatal("malformed scale accepted")
			}
		})
	}
}
