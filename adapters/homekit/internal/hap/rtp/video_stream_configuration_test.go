// Modified by Hearth; see HEARTH.md in the HAP source root.

package rtp_test

import (
	"reflect"
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/rtp"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/tlv8"
)

func TestMarhsalUnmarshalDefaultVideoStreamConfiguration(t *testing.T) {
	t.Parallel()

	want := rtp.DefaultVideoStreamConfiguration()
	buf, err := tlv8.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}

	var is rtp.VideoStreamConfiguration
	err = tlv8.Unmarshal(buf, &is)
	if err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(is, want) {
		t.Fatalf("is=%+v want=%+v", is, want)
	}
}
