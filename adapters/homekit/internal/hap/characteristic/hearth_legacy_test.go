package characteristic_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

// These cases document v0.0.35 behavior retained for non-managed users.
func TestHearthUpstreamLegacyWriteBehavior(t *testing.T) {
	t.Parallel()

	c := characteristic.NewInt("legacy")
	c.Format = characteristic.FormatInt32
	c.Permissions = []string{characteristic.PermissionRead, characteristic.PermissionWrite}
	c.MinVal, c.MaxVal = 0, 100
	if err := c.SetValue(10); err != nil {
		t.Fatal(err)
	}
	var writes []any
	var notifications []any
	c.SetValueRequestFunc = func(v any, _ *http.Request) (any, int) {
		writes = append(writes, v)
		return 42, 0
	}
	c.OnCValueUpdate(func(_ *characteristic.C, v, _ any, _ *http.Request) {
		notifications = append(notifications, v)
	})
	req := &http.Request{}
	if _, status := c.SetValueRequest(float64(10), req); status != 0 || len(writes) != 0 {
		t.Fatalf("equal write: status=%d writes=%v", status, writes)
	}
	response, status := c.SetValueRequest(float64(101), req)
	if status != 0 || response != 42 || !reflect.DeepEqual(writes, []any{100}) ||
		c.Value() != 100 || !reflect.DeepEqual(notifications, []any{100}) {
		t.Fatalf("clamped write: status=%d response=%v writes=%v cache=%v notifications=%v",
			status, response, writes, c.Value(), notifications)
	}
}
