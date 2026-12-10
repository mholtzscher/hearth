//go:build integration

package sqlite_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// A5: the recorded outage shape produces one Run when unknown gaps continue the
// hold and seven Runs when only unavailable continues it.
//
//nolint:gocognit // The recorded outage fixture keeps all seven stretches in one journey.
func TestHeldAvailabilityReplaysOutageFixture(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		statuses []devices.EntityAvailabilityStatus
		runs     int
	}{
		{
			name: "unavailable and unknown",
			statuses: []devices.EntityAvailabilityStatus{
				devices.EntityAvailabilityUnavailable, devices.EntityAvailabilityUnknown,
			},
			runs: 1,
		},
		{
			name:     "unavailable only",
			statuses: []devices.EntityAvailabilityStatus{devices.EntityAvailabilityUnavailable},
			runs:     7,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			database := openAutomationDatabase(t)
			installHeldStateAdmissionSchema(t, database)
			at := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Second)
			repository := automationssqlite.NewAutomationRepository(
				database,
				automations.Dependencies{Now: func() time.Time { return at }, HouseholdLocation: time.UTC},
			)
			entityID := newEntityID(t)
			if _, err := repository.CreateAutomation(
				ctx, heldAvailabilityDefinition(t, entityID, test.statuses, 3600),
			); err != nil {
				t.Fatal(err)
			}
			fact, err := heldAvailabilityFact(
				t, entityID, at.Add(time.Minute), devices.EntityAvailabilityUnavailable,
				devices.EntityAvailabilityAvailable, "adapter.unreachable", 1,
			)
			if err != nil {
				t.Fatal(err)
			}
			seedHeldStateEntity(t, database, entityID, heldObservationFactFrom(t, fact), 1)
			start := fact
			order := int64(1)
			runs := 0
			for stretch := range 7 {
				if stretch > 0 {
					start = availabilityFactAt(
						t, entityID, start.EmittedAt.Add(availabilityStretchDuration(stretch)),
						devices.EntityAvailabilityUnavailable, devices.EntityAvailabilityUnknown,
						"adapter_health", order+1,
					)
					order++
				}
				setEffectiveAvailability(t, database, entityID, start.Status, start.ReasonCode, start.EmittedAt)
				if _, admitErr := repository.AdmitDeviceFact(
					ctx, start, stateSnapshotWith(), nil, start.EmittedAt.Add(time.Second), at,
				); admitErr != nil {
					t.Fatal(admitErr)
				}
				due := start.EmittedAt.Add(time.Hour)
				result, _, dueErr := repository.AdmitDueHeldStates(
					ctx, stateSnapshotWith(), nil, due, due, 10,
				)
				if dueErr != nil {
					t.Fatal(dueErr)
				}
				runs += result.Outcome.StartedRuns
				if result.Outcome.StartedRuns > 0 {
					if err = repository.InterruptActiveRuns(
						ctx, due, automations.FailureCoreRestarted,
					); err != nil {
						t.Fatal(err)
					}
				}
				// The gap status follows the unavailable stretch.
				gap := availabilityFactAt(
					t, entityID, start.EmittedAt.Add(availabilityStretchDuration(stretch)),
					devices.EntityAvailabilityUnknown, devices.EntityAvailabilityUnavailable,
					"adapter_health", order+1,
				)
				order++
				setEffectiveAvailability(t, database, entityID, gap.Status, gap.ReasonCode, gap.EmittedAt)
				if _, gapErr := repository.AdmitDeviceFact(
					ctx, gap, stateSnapshotWith(), nil, gap.EmittedAt.Add(time.Second), at,
				); gapErr != nil {
					t.Fatal(gapErr)
				}
			}
			if runs != test.runs {
				t.Fatalf("outage fixture produced %d Runs, want %d", runs, test.runs)
			}
			available := availabilityFactAt(
				t, entityID, start.EmittedAt.Add(availabilityStretchDuration(6)),
				devices.EntityAvailabilityAvailable, devices.EntityAvailabilityUnknown,
				"", order+1,
			)
			setEffectiveAvailability(t, database, entityID, available.Status, "", available.EmittedAt)
			if _, err = repository.AdmitDeviceFact(
				ctx, available, stateSnapshotWith(), nil, available.EmittedAt.Add(time.Second), at,
			); err != nil {
				t.Fatal(err)
			}
			assertHeldState(t, database, "idle", order+1, "", "")
		})
	}
}

// A6: available at expiry ends without an outcome, and a Run records the status
// and reason code read at expiry.
func TestHeldAvailabilityExpiryEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	installHeldStateAdmissionSchema(t, database)
	at := time.Now().UTC().Add(-6 * time.Hour).Truncate(time.Second)
	repository := automationssqlite.NewAutomationRepository(
		database,
		automations.Dependencies{Now: func() time.Time { return at }, HouseholdLocation: time.UTC},
	)
	entityID := newEntityID(t)
	record, err := repository.CreateAutomation(ctx, heldAvailabilityDefinition(
		t, entityID,
		[]devices.EntityAvailabilityStatus{devices.EntityAvailabilityUnavailable},
		60,
	))
	if err != nil {
		t.Fatal(err)
	}
	fact, err := heldAvailabilityFact(
		t, entityID, at.Add(time.Minute), devices.EntityAvailabilityUnavailable,
		devices.EntityAvailabilityAvailable, "adapter.unreachable", 1,
	)
	if err != nil {
		t.Fatal(err)
	}
	seedHeldStateEntity(t, database, entityID, heldObservationFactFrom(t, fact), 1)
	setEffectiveAvailability(t, database, entityID, fact.Status, fact.ReasonCode, fact.EmittedAt)
	if _, err = repository.AdmitDeviceFact(
		ctx, fact, stateSnapshotWith(), nil, fact.EmittedAt.Add(time.Second), at,
	); err != nil {
		t.Fatal(err)
	}
	due := fact.EmittedAt.Add(time.Minute)
	setEffectiveAvailability(
		t, database, entityID, devices.EntityAvailabilityAvailable, "", due,
	)
	result, processed, err := repository.AdmitDueHeldStates(
		ctx, stateSnapshotWith(), nil, due, due, 10,
	)
	if err != nil {
		t.Fatal(err)
	}
	if processed != 1 || result.Outcome.StartedRuns != 0 || result.Outcome.RecordedSkips != 0 {
		t.Fatalf("available expiry processed=%d outcome=%#v", processed, result.Outcome)
	}
	assertHeldState(t, database, "idle", 1, "", "")
	assertHeldStateHistoryEmpty(t, repository, record.ID)

	setEffectiveAvailability(t, database, entityID, fact.Status, fact.ReasonCode, due)
	rearmed, err := heldAvailabilityFact(
		t, entityID, at.Add(2*time.Minute), devices.EntityAvailabilityUnavailable,
		devices.EntityAvailabilityAvailable, "adapter.unreachable", 2,
	)
	if err != nil {
		t.Fatal(err)
	}
	seedHeldStateEntity(t, database, entityID, heldObservationFactFrom(t, rearmed), 2)
	if _, err = repository.AdmitDeviceFact(
		ctx, rearmed, stateSnapshotWith(), nil, rearmed.EmittedAt.Add(time.Second), at,
	); err != nil {
		t.Fatal(err)
	}
	admittedDue := rearmed.EmittedAt.Add(time.Minute)
	setEffectiveAvailability(t, database, entityID, rearmed.Status, "adapter.offline", admittedDue)
	result, processed, err = repository.AdmitDueHeldStates(
		ctx, stateSnapshotWith(), nil, admittedDue, admittedDue, 10,
	)
	if err != nil {
		t.Fatal(err)
	}
	if processed != 1 || result.Outcome.StartedRuns != 1 {
		t.Fatalf("unavailable expiry processed=%d outcome=%#v", processed, result.Outcome)
	}
	evidence, ok := result.StartedRuns[0].Cause.(automations.HeldAvailabilityCause)
	if !ok || evidence.Evidence.Status != devices.EntityAvailabilityUnavailable ||
		evidence.Evidence.ReasonCode != "adapter.offline" ||
		evidence.Evidence.TriggerID != "availability" ||
		!evidence.Evidence.DueAt.Equal(admittedDue) {
		t.Fatalf("availability evidence = %#v", result.StartedRuns[0].Cause)
	}
	entry, err := repository.GetHistoryEntry(ctx, record.ID, string(result.StartedRuns[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	storedRun, ok := entry.(automations.Run)
	if !ok {
		t.Fatalf("stored entry = %T, want Run", entry)
	}
	stored, ok := storedRun.Cause.(automations.HeldAvailabilityCause)
	if !ok || stored.Evidence.Status != devices.EntityAvailabilityUnavailable ||
		stored.Evidence.ReasonCode != "adapter.offline" {
		t.Fatalf("stored availability cause = %#v", storedRun.Cause)
	}
}

func heldAvailabilityDefinition(
	t *testing.T,
	entityID devices.EntityID,
	statuses []devices.EntityAvailabilityStatus,
	forSeconds int64,
) automations.Definition {
	t.Helper()
	definition := validDomainDefinition(t)
	definition.Triggers = []automations.Trigger{{ID: "availability", Body: automations.HeldAvailabilityTrigger{
		EntityID: entityID, Statuses: statuses, ForSeconds: forSeconds,
	}}}
	return definition
}

func heldAvailabilityFact(
	t *testing.T,
	entityID devices.EntityID,
	emittedAt time.Time,
	status, previous devices.EntityAvailabilityStatus,
	reasonCode string,
	receiveOrder int64,
) (automations.AvailabilityFact, error) {
	t.Helper()
	factID, err := devices.NewDeviceFactID()
	if err != nil {
		return automations.AvailabilityFact{}, err
	}
	return automations.AvailabilityFact{
		FactID: factID, EntityID: entityID, Status: status, PreviousStatus: previous,
		ReasonCode: reasonCode, ReceiveOrder: receiveOrder, EmittedAt: emittedAt,
	}, nil
}

func availabilityFactAt(
	t *testing.T,
	entityID devices.EntityID,
	emittedAt time.Time,
	status, previous devices.EntityAvailabilityStatus,
	reasonCode string,
	receiveOrder int64,
) automations.AvailabilityFact {
	t.Helper()
	fact, err := heldAvailabilityFact(
		t, entityID, emittedAt, status, previous, reasonCode, receiveOrder,
	)
	if err != nil {
		t.Fatal(err)
	}
	return fact
}

// availabilityStretchDuration returns the unavailable stretch length that
// separates the recorded outage's seven falls.
func availabilityStretchDuration(stretch int) time.Duration {
	hours := []int{2, 3, 5, 8, 12, 24, 66}
	if stretch < 0 || stretch >= len(hours) {
		return 72 * time.Hour
	}
	return time.Duration(hours[stretch]) * time.Hour
}

// heldObservationFactFrom builds the observation seed row an Availability Fact's
// Entity needs; only the Entity identity is used.
func heldObservationFactFrom(t *testing.T, fact automations.AvailabilityFact) automations.ObservationFact {
	t.Helper()
	observation, _ := heldObservationFact(t, fact.EntityID, fact.EmittedAt, "true", fact.ReceiveOrder)
	return observation
}

func setEffectiveAvailability(
	t *testing.T,
	database *sql.DB,
	entityID devices.EntityID,
	status devices.EntityAvailabilityStatus,
	reasonCode string,
	at time.Time,
) {
	t.Helper()
	stamp := encodeStoredTimestamp(at)
	_, err := database.ExecContext(context.Background(), `INSERT INTO entity_availability_effective (
		entity_id, status, source, reason_code, current_since, evidence_at, source_observed_at
	) VALUES (?, ?, 'adapter_health', NULLIF(?, ''), ?, ?, ?)
	ON CONFLICT(entity_id) DO UPDATE SET
		status = excluded.status, reason_code = excluded.reason_code,
		current_since = excluded.current_since, evidence_at = excluded.evidence_at,
		source_observed_at = excluded.source_observed_at`,
		string(entityID), string(status), reasonCode, stamp, stamp, stamp)
	if err != nil {
		t.Fatal(err)
	}
}

// A non-matching availability status returns a consumed hold to idle.
func TestHeldAvailabilityNonMatchReturnsConsumedHoldToIdle(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	installHeldStateAdmissionSchema(t, database)
	at := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	repository := automationssqlite.NewAutomationRepository(
		database,
		automations.Dependencies{Now: func() time.Time { return at }, HouseholdLocation: time.UTC},
	)
	entityID := newEntityID(t)
	if _, err := repository.CreateAutomation(ctx, heldAvailabilityDefinition(
		t, entityID, []devices.EntityAvailabilityStatus{devices.EntityAvailabilityUnavailable}, 60,
	)); err != nil {
		t.Fatal(err)
	}
	start, err := heldAvailabilityFact(
		t, entityID, at.Add(time.Minute), devices.EntityAvailabilityUnavailable,
		devices.EntityAvailabilityAvailable, "adapter.offline", 1,
	)
	if err != nil {
		t.Fatal(err)
	}
	seedHeldStateEntity(t, database, entityID, heldObservationFactFrom(t, start), 1)
	setEffectiveAvailability(t, database, entityID, start.Status, start.ReasonCode, start.EmittedAt)
	if _, err = repository.AdmitDeviceFact(
		ctx, start, stateSnapshotWith(), nil, start.EmittedAt.Add(time.Second), at,
	); err != nil {
		t.Fatal(err)
	}
	due := start.EmittedAt.Add(time.Minute)
	setEffectiveAvailability(t, database, entityID, start.Status, start.ReasonCode, due)
	if result, _, expireErr := repository.AdmitDueHeldStates(
		ctx, stateSnapshotWith(), nil, due, due, 10,
	); expireErr != nil || result.Outcome.StartedRuns != 1 {
		t.Fatalf("availability expiry = %#v, %v", result.Outcome, expireErr)
	}
	assertHeldState(t, database, "consumed", 1, "", "")
	available := availabilityFactAt(
		t, entityID, at.Add(2*time.Minute), devices.EntityAvailabilityAvailable,
		devices.EntityAvailabilityUnavailable, "", 2,
	)
	if _, admitErr := repository.AdmitDeviceFact(
		ctx, available, stateSnapshotWith(), nil, available.EmittedAt.Add(time.Second), at,
	); admitErr != nil {
		t.Fatal(admitErr)
	}
	assertHeldState(t, database, "idle", 2, "", "")
}
