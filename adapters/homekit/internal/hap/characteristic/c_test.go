// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

func TestCharacteristicSetValue(t *testing.T) {
	t.Parallel()

	req := &http.Request{}
	c := characteristic.NewBrightness()
	c.Val = 0

	n := 0
	c.OnValueUpdate(func(_, _ int, r *http.Request) {
		if r != req {
			t.Fatal(r)
		}
		n++
	})

	c.SetValueRequest(10, req)
	if is, want := c.Value(), 10; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	c.SetValueRequest(20, req)
	if is, want := c.Value(), 20; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := n, 2; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestCharacteristicValueTypeConversion(t *testing.T) {
	t.Parallel()

	c := characteristic.NewBrightness()
	c.Val = 5
	c.SetValueRequest(float64(20.5), nil)

	if is, want := c.Val, 20; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	c.SetValueRequest("91", nil)

	if is, want := c.Val, 91; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	c.SetValueRequest(true, nil)

	if is, want := c.Val, 1; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestCharacteristicOnValueUpdate(t *testing.T) {
	t.Parallel()

	c := characteristic.NewBrightness()
	c.Val = 5

	d := false
	c.OnValueUpdate(func(next, old int, r *http.Request) {
		if r != nil {
			t.Fatal(r)
		}

		if is, want := old, 5; is != want {
			t.Fatalf("%v != %v", is, want)
		}

		if is, want := next, 6; is != want {
			t.Fatalf("%v != %v", is, want)
		}
		d = true
	})

	if err := c.SetValue(6); err != nil {
		t.Fatal(err)
	}

	if is, want := d, true; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestValueChange(t *testing.T) {
	t.Parallel()

	c := characteristic.NewProgrammableSwitchEvent()
	c.Val = characteristic.ProgrammableSwitchEventSinglePress

	changed := false
	c.OnValueUpdate(func(int, int, *http.Request) {
		changed = true
	})

	if err := c.SetValue(characteristic.ProgrammableSwitchEventSinglePress); err != nil {
		t.Fatal(err)
	}

	if is, want := changed, true; is != want {
		t.Fatalf("%v != %v", is, want)
	}
}

func TestValueIngoreValueUpdate(t *testing.T) {
	t.Parallel()

	c := characteristic.NewBrightness()
	c.Val = 5

	c.OnValueUpdate(func(next, old int, _ *http.Request) {
		t.Fatalf("Update value from %v to %v is unexpected", old, next)
	})

	if err := c.SetValue(5); err != nil {
		t.Fatal(err)
	}
}

func TestReadOnly(t *testing.T) {
	t.Parallel()

	c := characteristic.NewName()

	c.SetValue("Matthias")
	c.SetValueRequest("Gottfried", &http.Request{})

	if is, want := c.Value(), "Matthias"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	c.SetValueRequest("Gottfried", nil)
	if is, want := c.Value(), "Gottfried"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestSetValueRequestFuncError(t *testing.T) {
	t.Parallel()

	c := characteristic.NewBrightness()

	if err := c.SetValue(100); err != nil {
		t.Fatal(err)
	}
	c.SetValueRequestFunc = func(_ any, r *http.Request) (any, int) {
		if r != nil {
			return nil, -70408
		}

		return nil, 0
	}

	_, s := c.SetValueRequest(50, &http.Request{})
	if is, want := s, -70408; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := c.Value(), 100; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestOnSetRemoteValue(t *testing.T) {
	t.Parallel()

	c := characteristic.NewBrightness()

	if err := c.SetValue(100); err != nil {
		t.Fatal(err)
	}
	c.OnSetRemoteValue(func(int) error {
		return nil
	})

	v, s := c.SetValueRequest(50, &http.Request{})
	if is, want := s, 0; is != want {
		t.Fatalf("%v != %v", is, want)
	}

	if is, want := v, 50; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestValidValues(t *testing.T) {
	t.Parallel()

	c := characteristic.NewTargetHeaterCoolerState()
	c.ValidVals = []int{characteristic.TargetHeaterCoolerStateAuto, characteristic.TargetHeaterCoolerStateHeat}

	if err := c.SetValue(characteristic.TargetHeaterCoolerStateCool); err == nil {
		t.Fatal("invalid value error expected")
	}

	if err := c.SetValue(characteristic.TargetHeaterCoolerStateHeat); err != nil {
		t.Fatal("no error expected")
	}
}

func TestValidRange(t *testing.T) {
	t.Parallel()

	c := characteristic.NewTargetHeaterCoolerState()
	c.ValidRange = []int{characteristic.TargetHeaterCoolerStateAuto, characteristic.TargetHeaterCoolerStateHeat}

	if err := c.SetValue(characteristic.TargetHeaterCoolerStateCool); err == nil {
		t.Fatal("invalid value error expected")
	}

	if err := c.SetValue(characteristic.TargetHeaterCoolerStateHeat); err != nil {
		t.Fatal("no error expected")
	}
}

func encodeDecodeJSON(t *testing.T, c *characteristic.C) map[string]any {
	t.Helper()
	j, err := c.MarshalJSON()
	if err != nil {
		t.Fatal("cannot MarshalJSON: ", err)
	}

	var jsonMap map[string]any
	err = json.Unmarshal(j, &jsonMap)
	if err != nil {
		t.Fatal("invalid encoded JSON: ", err)
	}

	return jsonMap
}

func TestCharacteristicJson(t *testing.T) {
	t.Parallel()

	cs := []*characteristic.C{
		characteristic.NewCurrentTemperature().C,  // float
		characteristic.NewCurrentTransport().C,    // bool
		characteristic.NewAccessoryIdentifier().C, // string
	}

	for _, c := range cs {
		jsonMap := encodeDecodeJSON(t, c)

		// verify properties
		if is, want := jsonMap["type"], c.Type; is != want {
			t.Fatalf("marshaled type is wrong: is=%v wanted=%v", is, want)
		}
		if is, want := jsonMap["format"], c.Format; is != want {
			t.Fatalf("marshaled format is wrong: is=%v wanted=%v", is, want)
		}
		if is, want := jsonMap["value"], c.Val; is != want {
			t.Fatalf("marshaled value is wrong: is=%v wanted=%v", is, want)
		}

		// set a ValueRequestFunc that returns an error
		c.ValueRequestFunc = func(*http.Request) (any, int) {
			return nil, -70408
		}

		// re-encode
		jsonMap = encodeDecodeJSON(t, c)

		jv, exists := jsonMap["value"]
		if !exists {
			t.Fatalf("errored characteristic is missing \"value\": %+v", jsonMap)
		}
		if is, want := reflect.TypeOf(jv), reflect.TypeOf(c.Val); is != want {
			t.Fatalf("json-encoded value is of wrong type: is=%v want=%v", is, want)
		}
	}

	// special case /identify must not emit any "value"
	id := characteristic.NewIdentify().C
	jsonMap := encodeDecodeJSON(t, id)

	if _, exists := jsonMap["value"]; exists {
		t.Fatalf("Identify characteristic cannot emit \"value\": %+v", jsonMap)
	}
}
