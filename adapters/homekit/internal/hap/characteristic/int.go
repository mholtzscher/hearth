// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

import "fmt"

type Int struct {
	*C
}

func NewInt(t string) *Int {
	c := New()
	c.Type = t
	return &Int{c}
}

// SetValue sets a value.
func (c *Int) SetValue(v int) error {
	_, code := c.setValue(v, nil)
	switch code {
	case -70410:
		return fmt.Errorf("invalid value %d", v)
	case 0:
		return nil
	default:
		return fmt.Errorf("c: %d", code)
	}
}

func (c *Int) SetMinValue(v int) {
	c.MinVal = v
}

func (c *Int) SetMaxValue(v int) {
	c.MaxVal = v
}

func (c *Int) SetStepValue(v int) {
	c.StepVal = v
}

// Value returns the value of c as integer.
func (c *Int) Value() int {
	return mustValue[int](c.C.Value())
}

func (c *Int) MinValue() int {
	return mustValue[int](c.MinVal)
}

func (c *Int) MaxValue() int {
	return mustValue[int](c.MaxVal)
}

func (c *Int) StepValue() int {
	return mustValue[int](c.StepVal)
}

// OnSetRemoteValue sets c.SetValueRequestFunc and calls fn.
// If the function returns an error, the code -70402 is
// included in the HTTP response.
func (c *Int) OnSetRemoteValue(fn func(int) error) {
	onSetRemoteValue(c.C, fn)
}

// OnValueUpdate calls fn when the value of the characteristic was updated.
// If the provided http request is not nil, the value was updated by a paired controller (ex. iOS device).
func (c *Int) OnValueUpdate(fn valueUpdate[int]) {
	onValueUpdate(c.C, fn)
}

// OnValueRemoteUpdate calls fn when the value of the C was updated by a paired controller (ex. iOS device).
func (c *Int) OnValueRemoteUpdate(fn func(int)) {
	onValueRemoteUpdate(c.C, fn)
}

// Constructor defaults must satisfy the characteristic's constraints.
func (c *Int) mustSetInitialValue(value int) {
	if err := c.SetValue(value); err != nil {
		panic(err)
	}
}
