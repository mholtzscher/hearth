package characteristic_test

import (
	"net/http"
	"reflect"
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

func TestHearthManagedWriteAndNotify(t *testing.T) {
	t.Parallel()

	c := characteristic.NewInt("managed")
	c.Format = characteristic.FormatInt32
	c.Permissions = []string{characteristic.PermissionRead, characteristic.PermissionWrite}
	c.MinVal, c.MaxVal = 0, 100
	if err := c.SetValue(10); err != nil {
		t.Fatal(err)
	}
	req := &http.Request{}
	var writes []any
	var notices [][]any
	c.ManagedSetValueRequestFunc = func(value any, request *http.Request) (any, int) {
		if request != req {
			t.Fatal("request was not preserved")
		}
		writes = append(writes, value)
		if value == float64(101) {
			return nil, -70410
		}
		return "accepted", 0
	}
	c.SetValueRequestFunc = func(any, *http.Request) (any, int) {
		t.Fatal("legacy callback called for managed write")
		return nil, 0
	}
	c.OnCValueUpdate(func(_ *characteristic.C, value, old any, request *http.Request) {
		notices = append(notices, []any{value, old, request})
	})

	for _, tc := range []struct {
		value    float64
		response any
		status   int
	}{
		{10, "accepted", 0}, {20, "accepted", 0}, {101, nil, -70410},
	} {
		response, status := c.SetValueRequest(tc.value, req)
		if status != tc.status || response != tc.response {
			t.Fatalf("write %v: response=%v status=%d", tc.value, response, status)
		}
	}
	if !reflect.DeepEqual(writes, []any{float64(10), float64(20), float64(101)}) {
		t.Fatalf("raw writes = %#v", writes)
	}
	if c.Value() != 10 || len(notices) != 0 {
		t.Fatalf("managed writes changed cache or notified: value=%v notices=%v", c.Value(), notices)
	}
	c.NotifyValue()
	if !reflect.DeepEqual(notices, [][]any{{10, 10, (*http.Request)(nil)}}) || c.Value() != 10 {
		t.Fatalf("forced notification: value=%v notices=%#v", c.Value(), notices)
	}
	c.Permissions = []string{characteristic.PermissionRead}
	_, status := c.SetValueRequest(float64(30), req)
	if status != -70404 || len(writes) != 3 {
		t.Fatalf("non-writable request: status=%d writes=%v", status, writes)
	}
	if err := c.SetValue(33); err != nil || c.Value() != 33 || len(notices) != 2 {
		t.Fatalf("local write: error=%v value=%v notices=%v", err, c.Value(), notices)
	}
}
