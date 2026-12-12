package adaptertest_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest"
)

func TestRejectionRefusesFurtherResponsesButRecordsAttempts(t *testing.T) {
	t.Parallel()
	var recorder adaptertest.Responder
	var responder adapter.Responder = &recorder
	if err := responder.Reject("invalid"); err != nil {
		t.Fatal(err)
	}
	if evidence, err := responder.Accept(); !errors.Is(err, adapter.ErrAlreadyResponded) || evidence != nil {
		t.Fatalf("Accept after rejection = (%v, %v), want no evidence and ErrAlreadyResponded", evidence, err)
	}
	if err := responder.RejectUnavailable("offline"); !errors.Is(err, adapter.ErrAlreadyResponded) {
		t.Fatalf("RejectUnavailable after rejection = %v, want ErrAlreadyResponded", err)
	}
	want := []adaptertest.ResponseAttempt{
		{Kind: adaptertest.Rejected, Message: "invalid"},
		{Kind: adaptertest.Accepted},
		{Kind: adaptertest.Unavailable, Message: "offline"},
	}
	if got := recorder.Attempts(); !slices.Equal(got, want) {
		t.Fatalf("attempts = %+v, want %+v", got, want)
	}
}

func TestAcceptanceRetainsLinkedEvidenceAfterDuplicate(t *testing.T) {
	t.Parallel()
	var recorder adaptertest.Responder
	evidence, acceptErr := recorder.Accept()
	if acceptErr != nil {
		t.Fatal(acceptErr)
	}
	if err := recorder.Reject("late"); !errors.Is(err, adapter.ErrAlreadyResponded) {
		t.Fatalf("Reject after acceptance = %v, want ErrAlreadyResponded", err)
	}
	updated := "2026-01-01T00:00:00Z"
	observation := adapter.Observation{EntityID: "ent_power", Value: json.RawMessage("1"), SourceUpdatedAt: &updated}
	if _, err := evidence.PublishObservation(t.Context(), observation); err != nil {
		t.Fatal(err)
	}
	observation.Value[0] = '2'
	updated = "changed"
	got := recorder.Observations()
	if len(got) != 1 || got[0].EntityID != "ent_power" || string(got[0].Value) != "1" ||
		got[0].SourceUpdatedAt == nil || *got[0].SourceUpdatedAt != "2026-01-01T00:00:00Z" {
		t.Fatalf("linked evidence = %+v, want original observation", got)
	}
}
