//go:build integration || e2e

package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"encoding/json"
	"time"
)

// conditionsRun mirrors the history detail Run body this test inspects.
type conditionsRun struct {
	Cause             conditionsCause `json:"cause"`
	Status            string          `json:"status"`
	MatchedTriggerIDs []string        `json:"matched_trigger_ids"`
}

type conditionsCause struct {
	Kind     string           `json:"kind"`
	Fact     *json.RawMessage `json:"fact"`
	Evidence *struct {
		TriggerID string    `json:"trigger_id"`
		StartedAt time.Time `json:"started_at"`
		DueAt     time.Time `json:"due_at"`
	} `json:"evidence"`
}
