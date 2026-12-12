package mcpapi //nolint:testpackage // Tests exercise package-private argument decoders.

import (
	"encoding/json"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// TestMCPArgumentDecodersAcceptEveryValidScalar proves the range and identity
// checks reject only what the Huma route would reject: the accepted boundary
// values still decode, and an omitted limit keeps the default page size.
func TestMCPArgumentDecodersAcceptEveryValidScalar(t *testing.T) {
	t.Parallel()
	automation, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	run, err := automations.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	skip, err := automations.NewSkipID()
	if err != nil {
		t.Fatal(err)
	}
	assertDecodedScalar(t, `"`+string(automation)+`"`, automationID(automation))
	assertDecodedScalar(t, `"`+string(run)+`"`, entryID(run))
	assertDecodedScalar(t, `"`+string(skip)+`"`, entryID(skip))
	assertDecodedScalar(t, "1", pageLimit(1))
	assertDecodedScalar(t, "200", pageLimit(200))
	assertDecodedScalar(t, "1e0", pageLimit(1))
	assertDecodedScalar(t, "1.0", expectedRevision(1))
	assertDecodedScalar(t, "1", expectedRevision(1))
	assertDecodedScalar(t, "9007199254740993", expectedRevision(9007199254740993))

	var omitted pageLimit
	if size := omitted.pageSize(); size != pageDefaultLimit {
		t.Fatalf("omitted limit page size = %d, want %d", size, pageDefaultLimit)
	}
}

func assertDecodedScalar[T comparable](t *testing.T, raw string, want T) {
	t.Helper()
	var got T
	if err := json.Unmarshal([]byte(raw), &got); err != nil || got != want {
		t.Fatalf("decode %s as %T = %v, %v; want %v", raw, want, got, err, want)
	}
}
