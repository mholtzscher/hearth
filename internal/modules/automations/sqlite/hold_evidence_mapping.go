package sqlite

import (
	"bytes"
	"database/sql"
	"encoding/json"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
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

// heldAvailabilityHoldEvidenceJSON is the stored cause payload for one
// availability hold. The status and reason code are the evidence read at expiry.
type heldAvailabilityHoldEvidenceJSON struct {
	Kind       automations.TriggerKind          `json:"kind"`
	Status     devices.EntityAvailabilityStatus `json:"status"`
	ReasonCode string                           `json:"reason_code"`
}

type holdEvidenceLabel struct {
	Kind automations.TriggerKind `json:"kind"`
}

// storedHoldEvidenceColumns encodes evidence beyond the shared hold window;
// other causes leave the column NULL.
func storedHoldEvidenceColumns(cause automations.AdmissionCause) (sql.NullString, error) {
	var payload any
	switch cause := cause.(type) {
	case automations.HeldBaselineCause:
		payload = heldBaselineHoldEvidenceJSON{
			Kind:      automations.TriggerKindHeldBaseline,
			Value:     cause.Evidence.Value,
			Threshold: cause.Evidence.Threshold,
			Baseline: baselineJSON{
				HourStart: encodeAutomationTimestamp(cause.Evidence.Baseline.HourStart),
				Center:    cause.Evidence.Baseline.Center,
				Spread:    cause.Evidence.Baseline.Spread,
				Samples:   cause.Evidence.Baseline.Samples,
				From:      encodeAutomationTimestamp(cause.Evidence.Baseline.From),
			},
		}
	case automations.HeldAvailabilityCause:
		payload = heldAvailabilityHoldEvidenceJSON{
			Kind:       automations.TriggerKindHeldAvailability,
			Status:     cause.Evidence.Status,
			ReasonCode: cause.Evidence.ReasonCode,
		}
	case automations.DeviceFactCause, automations.HeldStateCause, automations.InvocationCause,
		automations.ManualCause, automations.ScheduleCause:
		return sql.NullString{}, nil
	default:
		return sql.NullString{}, nil
	}
	raw, err := json.Marshal(payload)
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
	var label holdEvidenceLabel
	if err := json.Unmarshal([]byte(row.HoldEvidenceJson.String), &label); err != nil {
		return nil, storedDataErrorf("stored history %q hold evidence: %w", row.ID, err)
	}
	switch label.Kind {
	case automations.TriggerKindHeldBaseline:
		return heldBaselineCauseFromRow(row, window)
	case automations.TriggerKindHeldAvailability:
		return heldAvailabilityCauseFromRow(row, window)
	case automations.TriggerKindObservation, automations.TriggerKindEntityEvent,
		automations.TriggerKindHeldState, automations.TriggerKindCron:
		return nil, storedDataErrorf("stored history %q has unknown hold evidence kind", row.ID)
	default:
		return nil, storedDataErrorf("stored history %q has unknown hold evidence kind", row.ID)
	}
}

func heldBaselineCauseFromRow(
	row historySummaryRow,
	window automations.HeldStateEvidence,
) (automations.AdmissionCause, error) {
	var stored heldBaselineHoldEvidenceJSON
	if err := decodeStoredHoldEvidence(row.HoldEvidenceJson.String, &stored); err != nil {
		return nil, storedDataErrorf("stored history %q hold evidence: %w", row.ID, err)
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

func heldAvailabilityCauseFromRow(
	row historySummaryRow,
	window automations.HeldStateEvidence,
) (automations.AdmissionCause, error) {
	var stored heldAvailabilityHoldEvidenceJSON
	if err := decodeStoredHoldEvidence(row.HoldEvidenceJson.String, &stored); err != nil {
		return nil, storedDataErrorf("stored history %q hold evidence: %w", row.ID, err)
	}
	return automations.HeldAvailabilityCause{Evidence: automations.HeldAvailabilityEvidence{
		TriggerID: window.TriggerID, StartedAt: window.StartedAt, DueAt: window.DueAt,
		Status: stored.Status, ReasonCode: stored.ReasonCode,
	}}, nil
}

func decodeStoredHoldEvidence(raw string, value any) error {
	decoder := json.NewDecoder(bytes.NewReader([]byte(raw)))
	decoder.DisallowUnknownFields()
	return decoder.Decode(value)
}
