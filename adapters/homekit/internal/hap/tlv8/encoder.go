// Modified by Hearth; see HEARTH.md in the HAP source root.

package tlv8

import (
	"bytes"
	"math"
	"reflect"

	"github.com/xiam/to"
)

func tagByte(raw string) byte {
	return byte(to.Uint64(raw) & math.MaxUint8)
}

func structPayload(v any) ([]byte, error) {
	wr := newWriter()

	vValue := reflect.ValueOf(v)
	vType := reflect.TypeOf(v)

	if vValue.Kind() == reflect.Pointer {
		return nil, &UnexpectedTypeError{vType}
	}

	for i := range vType.NumField() {
		raw, ok := vType.Field(i).Tag.Lookup("tlv8")
		if !ok {
			continue
		}
		if err := wr.writeField(raw, vValue.Field(i).Interface()); err != nil {
			return nil, err
		}
	}
	return wr.bytes(), nil
}

func (wr *writer) writeField(raw string, value any) error {
	tag := tagByte(raw)
	switch v := value.(type) {
	case uint8:
		wr.writeByte(tag, v)
	case []byte:
		wr.writeBytes(tag, v)
	case string:
		wr.writeString(tag, v)
	case uint16:
		wr.writeUint16(tag, v)
	case uint32:
		wr.writeUint32(tag, v)
	case int16:
		wr.writeInt16(tag, v)
	case int32:
		wr.writeInt32(tag, v)
	case float32:
		wr.writeFloat32(tag, v)
	case int64:
		wr.writeInt64(tag, v)
	case uint64:
		wr.writeUint64(tag, v)
	case bool:
		wr.writeBool(tag, v)
	default:
		nested := reflect.ValueOf(v)
		if nested.Kind() == reflect.Slice {
			return wr.writeElements(tag, raw == "-", nested)
		}
		b, err := structPayload(interfaceOf(nested))
		if err != nil {
			return err
		}
		wr.writeBytes(tag, b)
	}
	return nil
}

func (wr *writer) writeElements(tag byte, inline bool, values reflect.Value) error {
	for i := range values.Len() {
		b, err := structPayload(interfaceOf(values.Index(i)))
		if err != nil {
			return err
		}
		if i > 0 {
			wr.write([]byte{0, 0})
		}
		if inline {
			wr.write(b)
		} else {
			wr.writeBytes(tag, b)
		}
	}
	return nil
}

func slicePayload(vValue reflect.Value) ([]byte, error) {
	var buf bytes.Buffer
	for i := range vValue.Len() {
		eValue := vValue.Index(i)

		b, err := structPayload(interfaceOf(eValue))
		if err != nil {
			return nil, err
		}
		buf.Write(b)
	}

	return buf.Bytes(), nil
}

// interfaceOf returns the value of v as an interface.
func interfaceOf(v reflect.Value) any {
	if v.Kind() == reflect.Pointer {
		return v.Elem().Interface()
	}

	return v.Interface()
}

type UnexpectedTypeError struct {
	Type reflect.Type
}

func (e *UnexpectedTypeError) Error() string {
	return "tlv8: " + e.Type.String() + " unexpected type"
}
