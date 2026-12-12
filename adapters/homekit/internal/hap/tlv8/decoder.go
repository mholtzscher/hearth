// Modified by Hearth; see HEARTH.md in the HAP source root.

package tlv8

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"
)

type decoder struct {
	r *reader
}

func newDecoder(b []byte) (*decoder, error) {
	r, err := newReader(bytes.NewBuffer(b))
	return &decoder{r}, err
}

func (d *decoder) decodeSlice(v any) error {
	vValue := reflect.ValueOf(v)

	eValue := vValue.Elem()
	e := eValue.Interface()
	eType := reflect.TypeOf(e)

	if eType.Kind() != reflect.Slice {
		return &UnexpectedTypeError{reflect.TypeOf(v)}
	}

	for i := range eValue.Len() {
		if err := d.decode(interfaceOf(eValue.Index(i))); err != nil {
			return err
		}
	}

	return nil
}

func (d *decoder) decode(v any) error {
	vValue := reflect.ValueOf(v)

	if vValue.Kind() != reflect.Pointer || vValue.IsNil() {
		return &InvalidUnmarshalError{reflect.TypeOf(v)}
	}

	eValue := vValue.Elem()
	e := eValue.Interface()
	eType := reflect.TypeOf(e)

	if eType.Kind() == reflect.Slice {
		return d.decodeSlice(v)
	}

	for i := range eValue.NumField() {
		raw, ok := eType.Field(i).Tag.Lookup("tlv8")
		if !ok {
			continue
		}
		values := strings.Split(raw, ",")
		optional := len(values) > 1 && values[1] == "optional"
		if err := d.decodeField(eValue.Field(i), tagByte(values[0]), raw == "-", optional); err != nil {
			return err
		}
	}
	return nil
}

func (d *decoder) decodeField(field reflect.Value, tag byte, inline, optional bool) error {
	var err error
	switch value := field.Interface().(type) {
	case uint8:
		err = decodeScalar(tag, d.r.readByte, func(v byte) { field.SetUint(uint64(v)) })
	case uint16:
		err = decodeScalar(tag, d.r.readUint16, func(v uint16) { field.SetUint(uint64(v)) })
	case int16:
		err = decodeScalar(tag, d.r.readint16, func(v int16) { field.SetInt(int64(v)) })
	case uint32:
		err = decodeScalar(tag, d.r.readUint32, func(v uint32) { field.SetUint(uint64(v)) })
	case int32:
		err = decodeScalar(tag, d.r.readint32, func(v int32) { field.SetInt(int64(v)) })
	case int64:
		err = decodeScalar(tag, d.r.readint64, field.SetInt)
	case uint64:
		err = decodeScalar(tag, d.r.readUint64, field.SetUint)
	case float32:
		err = decodeScalar(tag, d.r.readFloat32, func(v float32) { field.SetFloat(float64(v)) })
	case []byte:
		err = decodeScalar(tag, d.r.readBytes, field.SetBytes)
	case string:
		err = decodeScalar(tag, d.r.readString, field.SetString)
	case bool:
		err = decodeScalar(tag, d.r.readBool, field.SetBool)
	default:
		return d.decodeNested(field, reflect.TypeOf(value), tag, inline)
	}
	if optional && errors.Is(err, io.EOF) {
		return nil
	}
	return err
}

func decodeScalar[T any](tag byte, readValue func(byte) (T, error), set func(T)) error {
	v, err := readValue(tag)
	if err == nil {
		set(v)
	}
	return err
}

func (d *decoder) decodeNested(field reflect.Value, typ reflect.Type, tag byte, inline bool) error {
	if typ.Kind() == reflect.Slice {
		return d.decodeElements(field, typ, tag, inline)
	}
	elem := newValueOf(typ)
	data, err := d.r.readBytes(tag)
	if err == nil {
		err = unmarshal(data, elem.Interface())
	}
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err != nil {
		return err
	}
	if field.Kind() == reflect.Pointer || field.Kind() == reflect.Slice {
		field.Set(elem)
	} else {
		field.Set(elem.Elem())
	}
	return nil
}

func (d *decoder) decodeElements(field reflect.Value, typ reflect.Type, tag byte, inline bool) error {
	slice := reflect.MakeSlice(typ, 0, 0)
	for {
		elem := newValueOf(typ)
		child := d
		if !inline {
			var err error
			child, err = d.taggedDecoder(tag)
			// Missing or truncated tagged elements terminate the slice.
			if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
				break
			}
			if err != nil {
				return err
			}
		}
		err := child.decode(elem.Interface())
		if inline && errors.Is(err, io.EOF) {
			break
		}
		if err == nil || errors.Is(err, io.EOF) {
			slice = reflect.Append(slice, elem.Elem())
		}
		// Exhausting the parent ends the slice even if the last child was incomplete.
		if d.r.eof() {
			break
		}
		if err != nil {
			return err
		}
	}
	field.Set(slice)
	return nil
}

func (d *decoder) taggedDecoder(tag byte) (*decoder, error) {
	data, err := d.r.readBytes(tag)
	if err != nil {
		return nil, err
	}
	return newDecoder(data)
}

func newValueOf(t reflect.Type) reflect.Value {
	if t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice {
		return reflect.New(t.Elem())
	}

	return reflect.New(t)
}

type InvalidUnmarshalError struct {
	Type reflect.Type
}

func (e *InvalidUnmarshalError) Error() string {
	if e.Type == nil {
		return "tlv8: Unmarshal(nil)"
	}
	if e.Type.Kind() != reflect.Pointer {
		return "tlv8: Unmarshal(non-pointer " + e.Type.String() + ")"
	}

	return "tlv8: Unmarshal(nil " + e.Type.String() + ")"
}
