package zwavejs //nolint:testpackage // Tests the package-private diagnostic label mapping.

import "testing"

// This test protects log safety: the Z-Wave JS Event source is upstream text,
// so diagnostics carry only the known labels and "unknown" otherwise.
func TestEventSourceLabelAllowsOnlyKnownSources(t *testing.T) {
	t.Parallel()
	for source, want := range map[string]string{
		"controller": "controller", "node": "node", "driver": "driver", "zniffer": "zniffer",
		"Bedroom Lamp": "unknown", "": "unknown",
	} {
		if got := eventSourceLabel(source); got != want {
			t.Errorf("eventSourceLabel(%q) = %q, want %q", source, got, want)
		}
	}
}
