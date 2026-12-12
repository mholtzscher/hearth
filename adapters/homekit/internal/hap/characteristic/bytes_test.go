// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic_test

import (
	"encoding/base64"
	"reflect"
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

func TestBytesEncoding(t *testing.T) {
	t.Parallel()

	val := []byte{0xFA, 0xAA}
	b := characteristic.NewBytes(characteristic.TypeLogs)
	b.Permissions = []string{characteristic.PermissionWrite, characteristic.PermissionRead}
	b.SetValue(val)

	expect := base64.StdEncoding.EncodeToString(val)
	if x := b.Val; !reflect.DeepEqual(x, expect) {
		t.Fatal(x)
	}

	if x := b.Value(); !reflect.DeepEqual(x, val) {
		t.Fatal(x)
	}
}
