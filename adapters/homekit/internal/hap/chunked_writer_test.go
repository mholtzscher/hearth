// Modified by Hearth; see HEARTH.md in the HAP source root.

package hap_test

import (
	"bytes"
	"testing"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap"
)

func TestChunkedWriter(t *testing.T) {
	t.Parallel()

	var b bytes.Buffer
	wr := hap.NewChunkedWriter(&b, 2)
	n, err := wr.Write([]byte("Hello World"))
	if err != nil {
		t.Fatal(err)
	}
	if is, want := n, 11; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
	if is, want := b.String(), "Hello World"; is != want {
		t.Fatalf("is=%v want=%v", is, want)
	}
}
