// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"sync"

	"github.com/xiam/to"
)

const (
	PermissionRead          = "pr" // The characteristic can only be read by paired controllers.
	PermissionWrite         = "pw" // The characteristic can only be written by paired controllers.
	PermissionTimedWrite    = "tw" // The characteristic allows only timed write procedure.
	PermissionEvents        = "ev" // The characteristic supports events.
	PermissionHidden        = "hd" // The characteristic is hidden from the user.
	PermissionWriteResponse = "wr" // The characteristic supports write response.
)

const (
	UnitPercentage              = "percentage" // %
	UnitArcDegrees              = "arcdegrees" // °
	UnitCelsius                 = "celsius"    // °C
	UnitLux                     = "lux"        // lux
	UnitSeconds                 = "seconds"    // sec
	UnitPPM                     = "ppm"        // ppm
	UnitMicrogramsPerCubicMeter = "micrograms/m^3"
)

const (
	maxPercentage       = 100
	maxPollutantDensity = 1000
	maxTiltDegrees      = 90
	temperatureStep     = 0.1
	maxDurationSeconds  = 3600
)

const (
	FormatString = "string"
	FormatBool   = "bool"
	FormatFloat  = "float"
	FormatUInt8  = "uint8"
	FormatUInt16 = "uint16"
	FormatUInt32 = "uint32"
	FormatInt32  = "int32"
	FormatUInt64 = "uint64"
	FormatData   = "data"
	FormatTLV8   = "tlv8"
)

// ValueUpdateFunc is the value updated function for a characteristic.
type ValueUpdateFunc func(c *C, next, old any, req *http.Request)

// C is a characteristic.
type C struct {
	// ID is the unique identifier
	ID uint64

	// Type is the characteristic type (ex. "8" for brightness)
	Type string

	// Permissions are the permissions
	Permissions []string

	// Description is a custom description
	Description string

	// Val is the stored value
	Val any

	// Format is the value format (FormatString, FormatBool, ...)
	Format string

	// Unit is the value unit (UnitPercentage, UnitArcDegrees, ...)
	Unit string

	// MaxLen is the maximum length of Val (maximum characters if the format is "string")
	MaxLen int

	// MaxVal is the maximum value of Val (only for integers and floats)
	MaxVal any

	// MinVal is the minimum value of Val (only for integers and floats)
	MinVal any

	// StepVal is the step value of Val (only for integers and floats)
	StepVal any

	// ValidVals are the valid values for integer characteristics.
	ValidVals []int

	// ValidRange is a 2 element array the valid range start and end.
	ValidRange []int

	// ValueRequestFunc is called when the value of C is requested by a
	// paired controller via an HTTP request.
	// If the value of C represents the state of a remote object, you can use
	// this function to communicate with that object (ex. over the network).
	// On failure, return a nonzero HAP status code (HAP-R2 6.7.1.4).
	// The server reports it for this characteristic in an HTTP 207 response.
	ValueRequestFunc func(request *http.Request) (value any, code int)

	// SetValueRequestFunc is called when the value of C is updated by an
	// HTTP request coming from a paired controller.
	// If the value of C represents the state of a remote object, you can use
	// this function to communicate with that object (ex. over the network).
	// On failure, return a nonzero HAP status code (HAP-R2 6.7.1.4).
	// The server reports it for this characteristic in an HTTP 207 response.
	SetValueRequestFunc func(value any, request *http.Request) (response any, code int)

	// ManagedSetValueRequestFunc handles remote writes without changing the cached
	// value or emitting an update. It receives the decoded request value before
	// conversion, clamping, equality checks, or validation; the caller must
	// validate it and return a HAP status. It takes precedence over
	// SetValueRequestFunc. Configure it before serving requests.
	ManagedSetValueRequestFunc func(value any, request *http.Request) (response any, code int)

	// A list of update value functions.
	// There are called when the value of the characteristic is updated.
	valUpdateFuncs []ValueUpdateFunc

	// Flag indicating if the value should be updated even
	// when the new value is the same as the old value.
	// This flag is only used for programmable switch events.
	updateOnSameValue bool

	// Stores which connected client has events enabled for this characteristic.
	events map[string]bool

	m sync.Mutex
}

// New returns a new characteristic.
func New() *C {
	return &C{
		events:         make(map[string]bool),
		valUpdateFuncs: make([]ValueUpdateFunc, 0),
	}
}

func newFormatted(typ, format string) *C {
	c := New()
	c.Type = typ
	c.Format = format
	return c
}

// OnCValueUpdate register the given function which is called
// when the value of the characteristic is updated.
func (c *C) OnCValueUpdate(fn ValueUpdateFunc) {
	c.m.Lock()
	c.valUpdateFuncs = append(c.valUpdateFuncs, fn)
	c.m.Unlock()
}

// NotifyValue emits an update with the current cached value without changing it.
// The nil request makes the update eligible for every subscribed controller.
func (c *C) NotifyValue() {
	c.m.Lock()
	value := c.Val
	funcs := append([]ValueUpdateFunc(nil), c.valUpdateFuncs...)
	c.m.Unlock()
	for _, fn := range funcs {
		fn(c, value, value, nil)
	}
}

// SetValueRequest sets the value of c to val and returns a status code.
// The server invokes this function when the value is updated by an http request.
func (c *C) SetValueRequest(val any, req *http.Request) (any, int) {
	// check write permission
	if req != nil && !c.IsWritable() {
		return val, -70404
	}

	if req != nil && c.ManagedSetValueRequestFunc != nil {
		return c.ManagedSetValueRequestFunc(val, req)
	}

	return c.setValue(val, req)
}

func (c *C) setValue(v any, req *http.Request) (any, int) {
	newVal := c.convert(v)
	response := newVal
	// Value must be within min and max
	switch c.Format {
	case FormatFloat:
		newVal = c.clampFloat(mustValue[float64](newVal))
	case FormatUInt8, FormatUInt16, FormatUInt32, FormatUInt64, FormatInt32:
		newVal = c.clampInt(mustValue[int](newVal))
	}

	c.m.Lock()
	// reference old value
	oldVal := c.Val
	c.m.Unlock()

	// ignore the same newVal
	if oldVal == newVal && !c.updateOnSameValue {
		// no error
		return nil, 0
	}

	if !c.validVal(newVal) {
		return nil, -70410
	}

	if c.SetValueRequestFunc != nil && req != nil {
		result, code := c.SetValueRequestFunc(newVal, req)
		if code != 0 {
			return result, code
		}

		if result != nil {
			response = result
		}
	}

	c.m.Lock()
	// update to new value
	c.Val = newVal
	funcs := c.valUpdateFuncs
	c.m.Unlock()

	// call update funcs
	for _, fn := range funcs {
		fn(c, newVal, oldVal, req)
	}

	return response, 0
}

// ValueRequest returns the value of C and a status code.
// If the value of c cannot be read (because it is writeonly),
// the status code -70405 is returned.
func (c *C) ValueRequest(req *http.Request) (any, int) {
	if !c.IsReadable() {
		// A denied read requires a request, as in the original HAP handler.
		_ = req.RemoteAddr

		return nil, -70405
	}

	if c.ValueRequestFunc != nil {
		return c.ValueRequestFunc(req)
	}

	return c.Value(), 0
}

// Value returns the value of C.
func (c *C) Value() any {
	c.m.Lock()
	defer c.m.Unlock()
	return c.Val
}

func (c *C) SetEvent(remoteAddr string, enable bool) {
	c.m.Lock()
	defer c.m.Unlock()
	c.events[remoteAddr] = enable
}

func (c *C) HasEventsEnabled(remoteAddr string) bool {
	c.m.Lock()
	defer c.m.Unlock()

	ev, ok := c.events[remoteAddr]
	if ok {
		return ev
	}
	return false
}

// IsWritable returns true if clients are allowed
// to update the value of the characteristic.
func (c *C) IsWritable() bool {
	return slices.Contains(c.Permissions, PermissionWrite)
}

// IsReadable returns true if clients are allowed
// to read the value of the characteristic.
func (c *C) IsReadable() bool {
	return slices.Contains(c.Permissions, PermissionRead)
}

// RequiresTimedWrite returns true if the value can
// only be set with a timed write procedure.
func (c *C) RequiresTimedWrite() bool {
	return slices.Contains(c.Permissions, PermissionTimedWrite)
}

// IsWriteResponse returns true if the value can
// return a response on write.
func (c *C) IsWriteResponse() bool {
	return slices.Contains(c.Permissions, PermissionWriteResponse)
}

// IsObservable returns true if clients are allowed
// to observe the value of the characteristic.
func (c *C) IsObservable() bool {
	return slices.Contains(c.Permissions, PermissionEvents)
}

// IsWriteOnly returns true if the value of the
// characteristic can only be updated, but not read.
func (c *C) IsWriteOnly() bool {
	return len(c.Permissions) == 1 && c.Permissions[0] == PermissionWrite
}

func (c *C) MarshalJSON() ([]byte, error) {
	d := struct {
		ID          uint64   `json:"iid"` // managed by accessory
		Type        string   `json:"type"`
		Permissions []string `json:"perms"`
		Format      string   `json:"format"`

		Value       *V     `json:"value,omitempty"`
		Description string `json:"description,omitempty"` // manufacturer description (optional)
		Unit        string `json:"unit,omitempty"`
		MaxLen      int    `json:"maxLen,omitempty"`
		MaxValue    any    `json:"maxValue,omitempty"`
		MinValue    any    `json:"minValue,omitempty"`
		StepValue   any    `json:"minStep,omitempty"`
		ValidValues []int  `json:"valid-values,omitempty"`
		ValidRange  []int  `json:"valid-values-range,omitempty"`
	}{
		ID:          c.ID,
		Type:        c.Type,
		Permissions: c.Permissions,
		Description: c.Description,
		Format:      c.Format,
		Unit:        c.Unit,
		MaxLen:      c.MaxLen,
		MaxValue:    c.MaxVal,
		MinValue:    c.MinVal,
		StepValue:   c.StepVal,
		ValidValues: c.ValidVals,
		ValidRange:  c.ValidRange,
	}

	// If the characteristic is readable, the value
	// must be present in the json representation.
	if c.IsReadable() {
		// 2022-03-21 (mah) FIXME provide a http request instead of nil
		if v, s := c.ValueRequest(nil); s == 0 {
			d.Value = &V{v}
		} else {
			d.Value = &V{c.Value()} // dummy "zero" value
		}
	}

	return json.Marshal(&d)
}

type V struct {
	Value any
}

func (v V) MarshalJSON() ([]byte, error) {
	return json.Marshal(v.Value)
}

func (c *C) clampFloat(value float64) any {
	minimum, minOK := c.MinVal.(float64)
	maximum, maxOK := c.MaxVal.(float64)
	if maxOK && value > maximum {
		value = maximum
	} else if minOK && value < minimum {
		value = minimum
	}

	return value
}

func (c *C) clampInt(value int) any {
	minimum, minOK := c.MinVal.(int)
	maximum, maxOK := c.MaxVal.(int)
	if maxOK && value > maximum {
		value = maximum
	} else if minOK && value < minimum {
		value = minimum
	}

	return value
}

func (c *C) convert(v any) any {
	switch c.Format {
	case FormatFloat:
		return to.Float64(v)
	case FormatUInt8, FormatUInt16, FormatUInt32, FormatInt32:
		return int(to.Uint64(v)) //nolint:gosec // Keep native int wraparound for signed HAP values.
	case FormatUInt64:
		return to.Uint64(v)
	case FormatBool:
		return to.Bool(v)
	default:
		return v
	}
}

func (c *C) validVal(v any) bool {
	iv, ok := v.(int)
	if !ok {
		return true
	}

	if len(c.ValidVals) > 0 {
		return slices.Contains(c.ValidVals, iv)
	}

	const rangeEndpoints = 2
	if len(c.ValidRange) == rangeEndpoints {
		return c.ValidRange[0] <= iv && c.ValidRange[1] >= iv
	}

	return true
}

// mustValue enforces the stored type expected by a typed characteristic.
func mustValue[T any](value any) T {
	typed, ok := value.(T)
	if !ok {
		panic(fmt.Sprintf("characteristic: got %T, want %T", value, typed))
	}
	return typed
}

func onSetRemoteValue[T any](c *C, fn func(T) error) {
	c.SetValueRequestFunc = func(v any, _ *http.Request) (any, int) {
		if err := fn(mustValue[T](v)); err != nil {
			return nil, -70402
		}
		return nil, 0
	}
}

type valueUpdate[T any] = func(next, old T, req *http.Request)

func onValueUpdate[T any](c *C, fn valueUpdate[T]) {
	c.OnCValueUpdate(func(_ *C, next, old any, r *http.Request) {
		fn(mustValue[T](next), mustValue[T](old), r)
	})
}

func onValueRemoteUpdate[T any](c *C, fn func(T)) {
	c.OnCValueUpdate(func(_ *C, next, _ any, r *http.Request) {
		if r != nil {
			fn(mustValue[T](next))
		}
	})
}
