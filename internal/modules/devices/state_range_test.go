package devices_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestResolveRangeUsesDeclaredBounds(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name          string
		id            devices.EntityTypeID
		path, support string
		want          devices.ResolvedRange
		failed, empty bool
	}{
		{"percent", devices.EntityTypeBrightnessV1, "", `{}`, devices.ResolvedRange{Minimum: 0, Maximum: 100}, false, false},
		{"sensor", devices.EntityTypeNumericsensorV1, "", `{"state":{"minimum":400,"maximum":2000}}`, devices.ResolvedRange{Minimum: 400, Maximum: 2000}, false, false},
		{"equal", devices.EntityTypeNumericsensorV1, "", `{"state":{"minimum":400,"maximum":400}}`, devices.ResolvedRange{}, true, true},
		{"reversed", devices.EntityTypeNumericsensorV1, "", `{"state":{"minimum":500,"maximum":400}}`, devices.ResolvedRange{}, true, false},
		{"missing", devices.EntityTypeNumericsensorV1, "", `{"state":{}}`, devices.ResolvedRange{}, true, false},
		{"string", devices.EntityTypeNumericsensorV1, "", `{"state":{"minimum":400,"maximum":"2000"}}`, devices.ResolvedRange{}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			field, _ := devices.BuiltinStateField(tc.id, tc.path)
			got, err := devices.ResolveRange(field.Value.(devices.NumericField), json.RawMessage(tc.support))
			if (err != nil) != tc.failed || errors.Is(err, devices.ErrEmptyQuantityRange) != tc.empty ||
				errors.Is(err, devices.ErrNoQuantityRange) || got != tc.want {
				t.Fatalf("range = %+v, %v", got, err)
			}
		})
	}
	field, _ := devices.BuiltinStateField(devices.EntityTypeTemperatureV1, "")
	if _, err := devices.ResolveRange(
		field.Value.(devices.NumericField),
		nil,
	); !errors.Is(
		err,
		devices.ErrNoQuantityRange,
	) {
		t.Fatal(err)
	}
}
