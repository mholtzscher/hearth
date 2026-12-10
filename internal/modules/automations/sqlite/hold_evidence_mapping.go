package sqlite

import (
	"bytes"
	"database/sql"
	"encoding/json"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// heldBaselineHoldEvidenceJSON is the stored cause payload for one Baseline hold.
// The shared hold window lives in the existing history columns; kind lets a
// reader choose the cause without re-reading the definition.
type heldBaselineHoldEvidenceJSON struct {
	Kind      automations.TriggerKind `json:"kind"`
	Value     float64                 `json:"value"`
	Threshold float64                 `json:"threshold"`
	Baseline  baselineJSON            `json:"baseline"`
}

type baselineJSON struct {
	HourStart string  `json:"hour_start"`
	Center    float64 `json:"center"`
	Spread    float64 `json:"spread"`
	Samples   int     `json:"samples"`
	From      string  `json:"from"`
}

// storedHoldEvidenceColumns encodes evidence beyond the shared hold window;
// other causes leave the column NULL.
func storedHoldEvidenceColumns(cause automations.AdmissionCause) (sql.NullString, error) {
	evidence, ok := cause.(automations.HeldBaselineCause)
	if !ok {
		return sql.NullString{}, nil
	}
	raw, err := json.Marshal(heldBaselineHoldEvidenceJSON{
		Kind:      automations.TriggerKindHeldBaseline,
		Value:     evidence.Evidence.Value,
		Threshold: evidence.Evidence.Threshold,
		Baseline: baselineJSON{
			HourStart: encodeAutomationTimestamp(evidence.Evidence.Baseline.HourStart),
			Center:    evidence.Evidence.Baseline.Center,
			Spread:    evidence.Evidence.Baseline.Spread,
			Samples:   evidence.Evidence.Baseline.Samples,
			From:      encodeAutomationTimestamp(evidence.Evidence.Baseline.From),
		},
	})
	if err != nil {
		return sql.NullString{}, err
	}
	return sql.NullString{String: string(raw), Valid: true}, nil
}

// holdCauseFromRow reconstructs the held cause from the shared window and its
// optional kind-specific evidence. A missing payload is a legacy held_state hold.
func holdCauseFromRow(
	row historySummaryRow,
	window automations.HeldStateEvidence,
) (automations.AdmissionCause, error) {
	if !row.HoldEvidenceJson.Valid {
		return automations.HeldStateCause{Evidence: window}, nil
	}
	var stored heldBaselineHoldEvidenceJSON
	decoder := json.NewDecoder(bytes.NewReader([]byte(row.HoldEvidenceJson.String)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&stored); err != nil {
		return nil, storedDataErrorf("stored history %q hold evidence: %w", row.ID, err)
	}
	if stored.Kind != automations.TriggerKindHeldBaseline {
		return nil, storedDataErrorf("stored history %q has unknown hold evidence kind", row.ID)
	}
	hourStart, err := decodeAutomationTimestamp(stored.Baseline.HourStart)
	if err != nil {
		return nil, storedDataErrorf("stored history %q hold evidence hour_start: %w", row.ID, err)
	}
	from, err := decodeAutomationTimestamp(stored.Baseline.From)
	if err != nil {
		return nil, storedDataErrorf("stored history %q hold evidence from: %w", row.ID, err)
	}
	return automations.HeldBaselineCause{Evidence: automations.HeldBaselineEvidence{
		TriggerID: window.TriggerID,
		StartedAt: window.StartedAt,
		DueAt:     window.DueAt,
		Value:     stored.Value,
		Threshold: stored.Threshold,
		Baseline: automations.Baseline{
			HourStart: hourStart,
			Center:    stored.Baseline.Center,
			Spread:    stored.Baseline.Spread,
			Samples:   stored.Baseline.Samples,
			From:      from,
		},
	}}, nil
}
