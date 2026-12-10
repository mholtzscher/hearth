package httpapi //nolint:testpackage // Exercise the shared public mapping.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestHeldBaselineCausePublicMapping(t *testing.T) {
	t.Parallel()
	started := time.Date(2026, 12, 9, 11, 0, 0, 0, time.UTC)
	cause := automations.HeldBaselineCause{Evidence: automations.HeldBaselineEvidence{
		TriggerID: "baseline", StartedAt: started, DueAt: started.Add(10 * time.Minute),
		Value: 15, Threshold: 12,
		Baseline: automations.Baseline{
			HourStart: started, Center: 10, Spread: 1, Samples: 20, From: started.AddDate(0, 0, -20),
		},
	}}
	raw, err := json.Marshal(admissionCauseBody(cause))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Kind     string `json:"kind"`
		Evidence struct {
			TriggerID string  `json:"trigger_id"`
			Value     float64 `json:"value"`
			Threshold float64 `json:"threshold"`
			Baseline  struct {
				Center  float64 `json:"center"`
				Spread  float64 `json:"spread"`
				Samples int     `json:"samples"`
			} `json:"baseline"`
		} `json:"evidence"`
	}
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Kind != "held_baseline" || decoded.Evidence.TriggerID != "baseline" ||
		decoded.Evidence.Value != 15 || decoded.Evidence.Threshold != 12 ||
		decoded.Evidence.Baseline.Center != 10 || decoded.Evidence.Baseline.Spread != 1 ||
		decoded.Evidence.Baseline.Samples != 20 {
		t.Fatalf("public Baseline cause = %s", raw)
	}
}
