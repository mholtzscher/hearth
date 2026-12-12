// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

import (
	"encoding/base64"
	"net/http"
)

type Bytes struct {
	*C
}

func NewBytes(t string) *Bytes {
	return &Bytes{newFormatted(t, FormatTLV8)}
}

func (c *Bytes) SetValue(v []byte) {
	c.setValue(base64FromBytes(v), nil)
}

// Value returns the value of c as byte array.
func (c *Bytes) Value() []byte {
	str := mustValue[string](c.C.Value())
	b, err := base64.StdEncoding.DecodeString(str)
	if err != nil {
		return []byte{}
	}
	return b
}

// OnSetRemoteValue sets c.SetValueRequestFunc and calls fn.
// If the function returns an error, the code -70402 is
// included in the HTTP response.
func (c *Bytes) OnSetRemoteValue(fn func(v []byte) error) {
	c.SetValueRequestFunc = func(v any, _ *http.Request) (any, int) {
		str, _ := base64.StdEncoding.DecodeString(mustValue[string](v))
		if err := fn(str); err != nil {
			return nil, -70402
		}
		return nil, 0
	}
}

// OnValueRemoteUpdate calls fn when the value of the characteristic was updated.
// If the provided http request is not nil, the value was updated by a paired controller (ex. iOS device).
func (c *Bytes) OnValueRemoteUpdate(fn func(v []byte)) {
	c.OnValueUpdate(func(next, _ []byte, r *http.Request) {
		if r != nil {
			fn(next)
		}
	})
}

// OnValueUpdate calls fn with the updated and previous values.
func (c *Bytes) OnValueUpdate(fn func(next, old []byte, r *http.Request)) {
	c.OnCValueUpdate(func(_ *C, next, old any, r *http.Request) {
		newVal, _ := base64.StdEncoding.DecodeString(mustValue[string](next))
		oldVal, _ := base64.StdEncoding.DecodeString(mustValue[string](old))
		fn(newVal, oldVal, r)
	})
}

func base64FromBytes(v []byte) string {
	return base64.StdEncoding.EncodeToString(v)
}
