// Modified by Hearth; see HEARTH.md in the HAP source root.

package tlv8

import "io"

func UnmarshalReader(r io.Reader, v any) error {
	b, err := io.ReadAll(r)
	if err != nil {
		return err
	}

	return unmarshal(b, v)
}

func Unmarshal(data []byte, v any) error {
	return unmarshal(data, v)
}

func unmarshal(data []byte, v any) error {
	d, err := newDecoder(data)
	if err != nil {
		return err
	}

	return d.decode(v)
}
