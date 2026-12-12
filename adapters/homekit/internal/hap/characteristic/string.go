// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

type String struct {
	*C
}

func NewString(typ string) *String {
	return &String{newFormatted(typ, FormatString)}
}

// SetValue sets the value of c to v.
func (c *String) SetValue(v string) {
	c.setValue(v, nil)
}

// Value returns the value of c as string.
func (c *String) Value() string {
	return mustValue[string](c.C.Value())
}

// OnSetRemoteValue sets c.SetValueRequestFunc and calls fn.
// If the function returns an error, the code -70402 is
// included in the HTTP response.
func (c *String) OnSetRemoteValue(fn func(string) error) {
	onSetRemoteValue(c.C, fn)
}

// OnValueUpdate calls fn when the value of the characteristic was updated.
// If the provided http request is not nil, the value was updated by a paired controller (ex. iOS device).
func (c *String) OnValueUpdate(fn valueUpdate[string]) {
	onValueUpdate(c.C, fn)
}

// OnValueRemoteUpdate calls fn when the value of the C was updated by a paired controller (ex. iOS device).
func (c *String) OnValueRemoteUpdate(fn func(string)) {
	onValueRemoteUpdate(c.C, fn)
}
