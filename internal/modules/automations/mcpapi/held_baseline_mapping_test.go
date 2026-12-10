package mcpapi //nolint:testpackage // Exercise the shared public mapping.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestHeldBaselineCauseEvidenceMapping(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC)
	cause := automations.HeldBaselineCause{Evidence: automations.HeldBaselineEvidence{
		TriggerID: "baseline", StartedAt: started, DueAt: started.Add(10 * time.Minute),
		Value: 15, Threshold: 12,
		Baseline: automations.Baseline{
			HourStart: started, Center: 10, Spread: 1, Samples: 20, From: started.AddDate(0, 0, -20),
		},
	}}
	raw, err := json.Marshal(admissionCauseEvidence(cause))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Kind     string `json:"kind"`
		Evidence struct {
			Value     float64 `json:"value"`
			Threshold float64 `json:"threshold"`
		} `json:"evidence"`
	}
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Kind != "held_baseline" || decoded.Evidence.Value != 15 ||
		decoded.Evidence.Threshold != 12 {
		t.Fatalf("public Baseline cause = %s", raw)
	}
}
