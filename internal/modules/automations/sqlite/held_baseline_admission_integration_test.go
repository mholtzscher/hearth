//go:build integration

package sqlite_test

import (
	"context"
	"errors"
	"maps"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// A Baseline hold starts above the threshold, ends inside it or without a
// Baseline, and admits at expiry with the reading, threshold, and Baseline.
//
//nolint:gocognit // One ordered journey keeps start, end, and admission evidence together.
func TestHeldBaselineHoldStartEndAndAdmissionEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	installHeldStateAdmissionSchema(t, database)
	// Anchor the fixture inside one hour so every step shares one prepared
	// Baseline hour regardless of when the test runs.
	at := time.Now().UTC().Truncate(time.Hour).Add(-2 * time.Hour).Add(5 * time.Minute)
	repository := automationssqlite.NewAutomationRepository(
		database,
		automations.Dependencies{Now: func() time.Time { return at }, HouseholdLocation: time.UTC},
	)
	entityID := newEntityID(t)
	record, err := repository.CreateAutomation(ctx, heldBaselineDefinition(t, entityID, nil))
	if err != nil {
		t.Fatal(err)
	}
	fact, _ := heldObservationFact(t, entityID, at.Add(time.Minute), "15", 1)
	seedHeldStateEntity(t, database, entityID, fact, 1)
	baselines := baselineEvidenceFor(t, entityID, time.UTC, at.Add(time.Minute), 1)
	if _, err = repository.AdmitDeviceFact(
		ctx, fact, stateSnapshotWith(), baselines, fact.EmittedAt.Add(time.Second), at,
	); err != nil {
		t.Fatal(err)
	}
	assertHeldState(t, database, "pending", 1, encodeStoredTimestamp(fact.EmittedAt),
		encodeStoredTimestamp(fact.EmittedAt.Add(10*time.Second)))

	inside, _ := heldObservationFact(t, entityID, at.Add(2*time.Minute), "11", 2)
	seedHeldStateEntity(t, database, entityID, inside, 2)
	if _, err = repository.AdmitDeviceFact(
		ctx, inside, stateSnapshotWith(), baselines, inside.EmittedAt.Add(time.Second), at,
	); err != nil {
		t.Fatal(err)
	}
	assertHeldState(t, database, "idle", 2, "", "")
	assertHeldStateHistoryEmpty(t, repository, record.ID)

	rearmed, _ := heldObservationFact(t, entityID, at.Add(4*time.Minute), "15", 3)
	seedHeldStateEntity(t, database, entityID, rearmed, 3)
	if _, err = repository.AdmitDeviceFact(
		ctx, rearmed, stateSnapshotWith(), baselines, rearmed.EmittedAt.Add(time.Second), at,
	); err != nil {
		t.Fatal(err)
	}
	dueAt := rearmed.EmittedAt.Add(10 * time.Second)
	if _, _, err = repository.AdmitDueHeldStates(
		ctx, stateSnapshotWith(), automations.Baselines{}, dueAt, dueAt, 10,
	); err == nil {
		t.Fatal("expiry without a prepared Baseline succeeded")
	} else if !isBaselineRequired(err) {
		t.Fatalf("unprepared expiry error = %v, want BaselineRequiredError", err)
	}
	assertHeldState(t, database, "pending", 3, encodeStoredTimestamp(rearmed.EmittedAt),
		encodeStoredTimestamp(dueAt))
	assertHeldStateHistoryEmpty(t, repository, record.ID)

	missing := baselineEvidenceFor(t, entityID, time.UTC, dueAt, 1)
	for key := range missing {
		missing[key] = automations.BaselineEvidence{}
	}
	if _, _, err = repository.AdmitDueHeldStates(
		ctx, stateSnapshotWith(), missing, dueAt, dueAt, 10,
	); err != nil {
		t.Fatal(err)
	}
	assertHeldState(t, database, "idle", 3, "", "")
	assertHeldStateHistoryEmpty(t, repository, record.ID)

	admitted, _ := heldObservationFact(t, entityID, at.Add(6*time.Minute), "15", 4)
	seedHeldStateEntity(t, database, entityID, admitted, 4)
	if _, err = repository.AdmitDeviceFact(
		ctx, admitted, stateSnapshotWith(), baselines, admitted.EmittedAt.Add(time.Second), at,
	); err != nil {
		t.Fatal(err)
	}
	admittedDue := admitted.EmittedAt.Add(10 * time.Second)
	result, processed, err := repository.AdmitDueHeldStates(
		ctx, stateSnapshotWith(), baselines, admittedDue, admittedDue, 10,
	)
	if err != nil {
		t.Fatal(err)
	}
	if processed != 1 || result.Outcome.StartedRuns != 1 {
		t.Fatalf("Baseline expiry processed=%d outcome=%#v", processed, result.Outcome)
	}
	run := result.StartedRuns[0]
	evidence, ok := run.Cause.(automations.HeldBaselineCause)
	if !ok {
		t.Fatalf("Baseline Run cause = %T, want HeldBaselineCause", run.Cause)
	}
	if evidence.Evidence.Value != 15 || evidence.Evidence.Threshold != 12 ||
		evidence.Evidence.Baseline.Center != 10 || evidence.Evidence.Baseline.Spread != 1 ||
		evidence.Evidence.TriggerID != "baseline" ||
		!evidence.Evidence.DueAt.Equal(admittedDue) {
		t.Fatalf("Baseline evidence = %#v", evidence.Evidence)
	}
	entry, err := repository.GetHistoryEntry(ctx, record.ID, string(run.ID))
	if err != nil {
		t.Fatal(err)
	}
	runEntry, ok := entry.(automations.Run)
	if !ok {
		t.Fatalf("stored history entry = %T, want Run", entry)
	}
	decoded, ok := runEntry.Cause.(automations.HeldBaselineCause)
	if !ok || decoded.Evidence.Value != 15 || decoded.Evidence.Threshold != 12 ||
		decoded.Evidence.Baseline.Samples != 20 {
		t.Fatalf("stored Baseline cause = %#v", runEntry.Cause)
	}
	summary := firstHistorySummary(t, repository, record.ID)
	if stored, summaryOK := summary.Cause.(automations.HeldBaselineCause); !summaryOK ||
		stored.Evidence.Threshold != 12 {
		t.Fatalf("summary Baseline cause = %#v", summary.Cause)
	}
}

// Expiry compares the reading with the Baseline of the expiry hour.
func TestHeldBaselineCrossHourExpiryUsesExpiryBaseline(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	installHeldStateAdmissionSchema(t, database)
	at := time.Now().UTC().Add(-3 * time.Hour).Truncate(time.Hour)
	repository := automationssqlite.NewAutomationRepository(
		database,
		automations.Dependencies{Now: func() time.Time { return at }, HouseholdLocation: time.UTC},
	)
	entityID := newEntityID(t)
	if _, err := repository.CreateAutomation(ctx, heldBaselineDefinition(t, entityID, nil)); err != nil {
		t.Fatal(err)
	}
	fact, _ := heldObservationFact(t, entityID, at.Add(59*time.Minute+55*time.Second), "15", 1)
	seedHeldStateEntity(t, database, entityID, fact, 1)
	startBaselines := baselineEvidenceFor(t, entityID, time.UTC, fact.EmittedAt, 1)
	mergeBaselines(t, startBaselines,
		baselineEvidenceFor(t, entityID, time.UTC, fact.EmittedAt.Add(10*time.Second), 2))
	if _, err := repository.AdmitDeviceFact(
		ctx, fact, stateSnapshotWith(), startBaselines, fact.EmittedAt.Add(time.Second), at,
	); err != nil {
		t.Fatal(err)
	}
	dueAt := fact.EmittedAt.Add(10 * time.Second)
	if dueAt.Hour() == fact.EmittedAt.Hour() {
		t.Fatalf("due %s did not cross the hour from %s", dueAt, fact.EmittedAt)
	}
	result, processed, err := repository.AdmitDueHeldStates(
		ctx, stateSnapshotWith(), startBaselines, dueAt, dueAt, 10,
	)
	if err != nil {
		t.Fatal(err)
	}
	if processed != 1 || result.Outcome.StartedRuns != 1 {
		t.Fatalf("cross-hour expiry processed=%d outcome=%#v", processed, result.Outcome)
	}
	evidence, ok := result.StartedRuns[0].Cause.(automations.HeldBaselineCause)
	if !ok || evidence.Evidence.Threshold != 14 || evidence.Evidence.Baseline.Spread != 2 {
		t.Fatalf("cross-hour evidence = %#v, want the expiry-hour Baseline", result.StartedRuns[0].Cause)
	}

	if err = repository.InterruptActiveRuns(
		ctx, dueAt.Add(time.Minute), automations.FailureCoreRestarted,
	); err != nil {
		t.Fatal(err)
	}

	// A value inside the threshold returns the consumed hold to idle, so the next
	// above-threshold reading can arm a new hold.
	secondBaselines := baselineEvidenceFor(
		t, entityID, time.UTC, at.Add(119*time.Minute+55*time.Second), 1,
	)
	mergeBaselines(t, secondBaselines, baselineEvidenceFor(
		t, entityID, time.UTC, at.Add(119*time.Minute+55*time.Second).Add(10*time.Second), 3,
	))
	reset, _ := heldObservationFact(t, entityID, at.Add(115*time.Minute), "0", 2)
	seedHeldStateEntity(t, database, entityID, reset, 2)
	if _, admitErr := repository.AdmitDeviceFact(
		ctx, reset, stateSnapshotWith(), secondBaselines, reset.EmittedAt.Add(time.Second), at,
	); admitErr != nil {
		t.Fatal(admitErr)
	}

	// The same reading inside the expiry hour's stricter threshold ends the hold.
	second, _ := heldObservationFact(t, entityID, at.Add(119*time.Minute+55*time.Second), "15", 3)
	seedHeldStateEntity(t, database, entityID, second, 3)
	if _, admitErr := repository.AdmitDeviceFact(
		ctx, second, stateSnapshotWith(), secondBaselines, second.EmittedAt.Add(time.Second), at,
	); admitErr != nil {
		t.Fatal(admitErr)
	}
	secondDue := second.EmittedAt.Add(10 * time.Second)
	if _, _, err = repository.AdmitDueHeldStates(
		ctx, stateSnapshotWith(), secondBaselines, secondDue, secondDue, 10,
	); err != nil {
		t.Fatal(err)
	}
	var phase string
	if err = database.QueryRowContext(ctx, `SELECT phase FROM automation_holds`).Scan(&phase); err != nil {
		t.Fatal(err)
	}
	if phase != "idle" {
		t.Fatalf("hold phase after stricter expiry Baseline = %q, want idle", phase)
	}
}

func heldBaselineDefinition(
	t *testing.T,
	entityID devices.EntityID,
	conditions *automations.Condition,
) automations.Definition {
	t.Helper()
	definition := validDomainDefinition(t)
	definition.Conditions = conditions
	definition.Triggers = []automations.Trigger{{ID: "baseline", Body: automations.HeldBaselineTrigger{
		EntityID: entityID, Pointer: "", Direction: automations.BaselineAbove, Deviations: 2, ForSeconds: 10,
	}}}
	return definition
}

// baselineEvidenceFor prepares the one Baseline key at instant for a fixed center and a spread.
func baselineEvidenceFor(
	t *testing.T,
	entityID devices.EntityID,
	location *time.Location,
	instant time.Time,
	spread float64,
) automations.Baselines {
	t.Helper()
	const center = 10
	key := automations.BaselineKey{
		EntityID: entityID, Pointer: "",
		HourStart: automations.BaselineHourStart(instant, location),
	}
	return automations.Baselines{key: {Exists: true, Baseline: automations.Baseline{
		HourStart: key.HourStart, Center: center, Spread: spread, Samples: 20,
		From: key.HourStart.AddDate(0, 0, -20),
	}}}
}

func isBaselineRequired(err error) bool {
	return errors.Is(err, automations.ErrBaselineRequired)
}

func mergeBaselines(t *testing.T, target, source automations.Baselines) {
	t.Helper()
	maps.Copy(target, source)
}
