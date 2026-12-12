// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

type Float struct {
	*C
}

func NewFloat(t string) *Float {
	c := New()
	c.Type = t
	return &Float{c}
}

// SetValue sets a value.
func (c *Float) SetValue(v float64) {
	c.setValue(v, nil)
}

func (c *Float) SetMinValue(v float64) {
	c.MinVal = v
}

func (c *Float) SetMaxValue(v float64) {
	c.MaxVal = v
}

func (c *Float) SetStepValue(v float64) {
	c.StepVal = v
}

// Value returns the value of c as float64.
func (c *Float) Value() float64 {
	return mustValue[float64](c.C.Value())
}

func (c *Float) MinValue() float64 {
	return mustValue[float64](c.MinVal)
}

func (c *Float) MaxValue() float64 {
	return mustValue[float64](c.MaxVal)
}

func (c *Float) StepValue() float64 {
	return mustValue[float64](c.StepVal)
}

// OnSetRemoteValue sets c.SetValueRequestFunc and calls fn.
// If the function returns an error, the code -70402 is
// included in the HTTP response.
func (c *Float) OnSetRemoteValue(fn func(float64) error) {
	onSetRemoteValue(c.C, fn)
}

// OnValueUpdate calls fn when the value of the characteristic was updated.
// If the provided http request is not nil, the value was updated by a paired controller (ex. iOS device).
func (c *Float) OnValueUpdate(fn valueUpdate[float64]) {
	onValueUpdate(c.C, fn)
}

// OnValueRemoteUpdate calls fn when the value of the C was updated by a paired controller (ex. iOS device).
func (c *Float) OnValueRemoteUpdate(fn func(float64)) {
	onValueRemoteUpdate(c.C, fn)
}
