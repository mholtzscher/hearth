// Modified by Hearth; see HEARTH.md in the HAP source root.

package tlv8

import (
	"bytes"
	"testing"
)

func TestWriteBytes(t *testing.T) {
	t.Parallel()

	wr := newWriter()

	buf := make([]byte, 256)
	wr.writeBytes(1, buf)

	expected := make([]byte, 260)
	expected[0] = 0x1
	expected[1] = 0xFF
	expected[257] = 0x1
	expected[258] = 0x1

	if is, want := wr.bytes(), expected; !bytes.Equal(is, want) {
		t.Fatalf("%v != %v", is, want)
	}

	rd, err := newReader(bytes.NewBuffer(wr.bytes()))
	if err != nil {
		t.Fatal(err)
	}

	read, err := rd.readBytes(0x1)
	if err != nil {
		t.Fatal(err)
	}
	if is, want := read, buf; !bytes.Equal(is, want) {
		t.Fatalf("%v len(%d) != %v len(%d)", is, len(is), want, len(want))
	}
}
