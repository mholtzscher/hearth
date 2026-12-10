package mcpapi //nolint:testpackage // Exercise the shared public mapping.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestHeldAvailabilityCauseEvidenceMapping(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC)
	cause := automations.HeldAvailabilityCause{Evidence: automations.HeldAvailabilityEvidence{
		TriggerID: "offline", StartedAt: started, DueAt: started.Add(time.Hour),
		Status: devices.EntityAvailabilityUnavailable, ReasonCode: "adapter.unreachable",
	}}
	raw, err := json.Marshal(admissionCauseEvidence(cause))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Kind     string `json:"kind"`
		Evidence struct {
			Status     string `json:"status"`
			ReasonCode string `json:"reason_code"`
		} `json:"evidence"`
	}
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Kind != "held_availability" || decoded.Evidence.Status != "unavailable" ||
		decoded.Evidence.ReasonCode != "adapter.unreachable" {
		t.Fatalf("public availability cause = %s", raw)
	}
}
