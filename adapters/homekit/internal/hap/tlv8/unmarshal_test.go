// Modified by Hearth; see HEARTH.md in the HAP source root.

package tlv8_test

import (
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/tlv8"
)

type person struct {
	Name    string  `tlv8:"1"`
	Aliases []alias `tlv8:"-"`
}

type alias struct {
	Name string `tlv8:"3"`
}

func TestUnmarshalPerson(t *testing.T) {
	t.Parallel()

	p := person{"Matthias", []alias{{"brutella"}, {"adsf"}}}
	encoded, err := tlv8.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}

	var pers person
	err = tlv8.Unmarshal(encoded, &pers)
	if err != nil {
		t.Fatal(err)
	}

	if is, want := pers.Name, "Matthias"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := len(pers.Aliases), 2; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := pers.Aliases[0].Name, "brutella"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}

	if is, want := pers.Aliases[1].Name, "adsf"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}
