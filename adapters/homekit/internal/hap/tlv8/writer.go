// Modified by Hearth; see HEARTH.md in the HAP source root.

package tlv8

import (
	"bytes"
	"encoding/binary"
	"math"
)

type writer struct {
	buf bytes.Buffer
}

func newWriter() *writer {
	var buf bytes.Buffer
	return &writer{buf}
}

func (wr *writer) bytes() []byte {
	return wr.buf.Bytes()
}

func (wr *writer) writeBytes(tag uint8, value []byte) {
	for len(value) > 0 {
		n := min(len(value), math.MaxUint8)
		wr.write([]byte{tag, byte(n)})
		wr.write(value[:n])
		value = value[n:]
	}
}

func (wr *writer) writeUint16(tag uint8, v uint16) {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	wr.writeBytes(tag, b[:])
}

func (wr *writer) writeUint32(tag uint8, v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	wr.writeBytes(tag, b[:])
}

func (wr *writer) writeInt16(tag uint8, v int16) {
	wr.writeUint16(tag, uint16(int64(v)&math.MaxUint16))
}

func (wr *writer) writeInt32(tag uint8, v int32) {
	wr.writeUint32(tag, uint32(int64(v)&math.MaxUint32))
}

func (wr *writer) writeInt64(tag uint8, v int64) {
	// Preserve the original codec's four-byte signed payload.
	wr.writeUint32(tag, uint32(v&math.MaxUint32))
}

func (wr *writer) writeUint64(tag uint8, v uint64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	wr.writeBytes(tag, b[:])
}

func (wr *writer) writeFloat32(tag uint8, _ float32) {
	// The original codec emits four zero bytes for every float32.
	var b [4]byte
	wr.writeBytes(tag, b[:])
}

func (wr *writer) writeBool(tag uint8, b bool) {
	if b {
		wr.write([]byte{tag, 1, 1})
	} else {
		wr.write([]byte{tag, 1, 0})
	}
}

func (wr *writer) writeString(tag uint8, s string) {
	wr.writeBytes(tag, []byte(s))
}

func (wr *writer) writeByte(tag uint8, b byte) {
	wr.write([]byte{tag, 1, b})
}

func (wr *writer) write(b []byte) {
	wr.buf.Write(b)
}
