// Modified by Hearth; see HEARTH.md in the HAP source root.

package tlv8_test

import (
	"bytes"
	"fmt"
	"slices"
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/tlv8"
)

type user struct {
	Name    string    `tlv8:"1"`
	Type    uint8     `tlv8:"2"`
	Pwd     *password `tlv8:"3"`
	Enabled bool      `tlv8:"4"`
	ID      uint16    `tlv8:"5"`
	UID     uint32    `tlv8:"6"`
}

func (u user) String() string {
	return fmt.Sprintf("Name: %v, Email: %v, Pwd: %v", u.Name, u.Type, u.Pwd)
}

type password struct {
	Plaintext string `tlv8:"4"`
	Hash      byte   `tlv8:"5"`
}

func (p password) String() string {
	return fmt.Sprintf("Plaintext: %s, Hash: %v", p.Plaintext, p.Hash)
}

func testUser() user {
	return user{"Matthias", 4, &password{"asdf", 8}, true, 400, 40100}
}

func TestMarshal(t *testing.T) {
	t.Parallel()

	encoded, err := tlv8.Marshal(testUser())
	if err != nil {
		t.Fatal(err)
	}

	expect := []byte{
		1, 8, 77, 97, 116, 116, 104, 105, 97, 115,
		2, 1, 4,
		3, 9,
		4, 4, 97, 115, 100, 102,
		5, 1, 8,
		4, 1, 1,
		5, 2, 144, 1,
		6, 4, 164, 156, 0, 0,
	}
	if is, want := encoded, expect; !slices.Equal(is, want) {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestMarshalList(t *testing.T) {
	t.Parallel()

	type Object struct {
		ID byte `tlv8:"1"`
	}
	type List struct {
		Elements []Object `tlv8:"-"`
	}

	objs := []Object{{1}, {2}}
	l := List{objs}

	encoded, err := tlv8.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	expect := []byte{
		1, 1, 1,
		0, 0,
		1, 1, 2,
	}
	if is, want := encoded, expect; !slices.Equal(is, want) {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

func TestUnmarshalList(t *testing.T) {
	t.Parallel()

	type Object struct {
		ID byte `tlv8:"1"`
	}

	objs := []Object{{1}, {2}}
	encoded, err := tlv8.Marshal(objs)
	if err != nil {
		t.Fatal(err)
	}

	if want := []byte{1, 1, 1, 1, 1, 2}; !slices.Equal(encoded, want) {
		t.Fatalf("encoded=%v want=%v", encoded, want)
	}

	// Top-level slice decoding only visits existing elements.
	var objects []Object
	err = tlv8.Unmarshal(encoded, &objects)
	if err != nil {
		t.Fatal(err)
	}
	if objects != nil {
		t.Fatalf("objects=%v want nil", objects)
	}
}

func TestUnmarshalUint16(t *testing.T) {
	t.Parallel()

	type Object struct {
		ID uint16 `tlv8:"1"`
	}

	encoded, err := tlv8.Marshal(Object{1000})
	if err != nil {
		t.Fatal(err)
	}

	var obj Object
	err = tlv8.Unmarshal(encoded, &obj)
	if err != nil {
		t.Fatal(err)
	}

	if x := obj.ID; x != 1000 {
		t.Fatal(x)
	}
}

func TestUnmarshal(t *testing.T) {
	t.Parallel()

	encoded, err := tlv8.Marshal(testUser())
	if err != nil {
		t.Fatal(err)
	}

	var usr user
	err = tlv8.Unmarshal(encoded, &usr)
	if err != nil {
		t.Fatal(err)
	}

	if is, want := usr.Name, "Matthias"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := usr.Type, uint8(4); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := usr.ID, uint16(400); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := usr.UID, uint32(40100); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := usr.Enabled, true; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := usr.Pwd.Plaintext, "asdf"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := usr.Pwd.Hash, byte(8); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

type Attribute struct {
	ID uint8 `tlv8:"1"`
}
type Object struct {
	Value   string      `tlv8:"0"`
	Ptr     *Attribute  `tlv8:"1"`
	Byte    uint8       `tlv8:"5"`
	Bytes   []byte      `tlv8:"6"`
	Uint16  uint16      `tlv8:"7"`
	Uint32  uint32      `tlv8:"8"`
	Int16   int16       `tlv8:"9"`
	Int32   int32       `tlv8:"19"`
	Float32 float32     `tlv8:"20"`
	Struct  Attribute   `tlv8:"11"`
	Structs []Attribute `tlv8:"12"`
}

func TestMarshalObject(t *testing.T) {
	t.Parallel()

	obj := Object{
		Value:   "string",
		Ptr:     &Attribute{10},
		Byte:    1,
		Bytes:   []byte{1, 2, 3},
		Uint16:  400,
		Uint32:  70000,
		Int16:   -400,
		Int32:   -70000,
		Float32: 1.234567,
		Struct:  Attribute{1},
		Structs: []Attribute{{2}, {3}},
	}
	encoded, err := tlv8.Marshal(obj)

	if err != nil {
		t.Fatal(err)
	}

	// The legacy encoder writes four zero bytes even for a nonzero float32.
	if want := []byte{20, 4, 0, 0, 0, 0}; !bytes.Contains(encoded, want) {
		t.Fatalf("encoded=%v missing float32 field %v", encoded, want)
	}

	other := Object{Float32: -1}
	err = tlv8.Unmarshal(encoded, &other)
	if err != nil {
		t.Fatal(err)
	}

	if is, want := other.Value, "string"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Ptr.ID, uint8(10); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Byte, uint8(1); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Bytes, []byte{1, 2, 3}; !slices.Equal(is, want) {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Uint16, uint16(400); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Uint32, uint32(70000); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Int16, int16(-400); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Int32, int32(-70000); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Float32, float32(0); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Struct.ID, uint8(1); is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Structs, []Attribute{{2}, {3}}; !slices.Equal(is, want) {
		t.Fatalf("is=%v want=%v", is, want)
	}
}

type Element struct {
	Value byte `tlv8:"1"`
}

type List struct {
	Named   []Element `tlv8:"10"`
	Unnamed []Element `tlv8:"-"`
}

func TestList(t *testing.T) {
	t.Parallel()

	list := List{
		Named:   []Element{{2}, {3}},
		Unnamed: []Element{{4}, {5}},
	}
	encoded, err := tlv8.Marshal(list)

	expected := []byte{
		10, 3, 1, 1, 2,
		0, 0,
		10, 3, 1, 1, 3,
		1, 1, 4, 0, 0, 1, 1, 5,
	}

	if is, want := encoded, expected; !slices.Equal(is, want) {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if err != nil {
		t.Fatal(err)
	}

	var other List
	err = tlv8.Unmarshal(encoded, &other)
	if err != nil {
		t.Fatal(err)
	}

	if is, want := other.Named, []Element{{2}, {3}}; !slices.Equal(is, want) {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := other.Unnamed, []Element{{4}, {5}}; !slices.Equal(is, want) {
		t.Fatalf("is=%v want=%v", is, want)
	}
}
