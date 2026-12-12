// Modified by Hearth; see HEARTH.md in the HAP source root.

package tlv8

import "reflect"

func Marshal(v any) ([]byte, error) {
	value := reflect.ValueOf(v)
	if value.Kind() == reflect.Slice {
		return slicePayload(value)
	}
	return structPayload(interfaceOf(value))
}
