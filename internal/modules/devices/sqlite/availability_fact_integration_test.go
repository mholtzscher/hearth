//go:build integration

package sqlite //nolint:testpackage // The outbox and its transaction are part of this boundary.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// TestAvailabilityFactQueuesWithTheEffectiveChange proves one committed
// effective availability change produces exactly one outbox row, carrying the
// published data fields, in the transaction that wrote the change.
func TestAvailabilityFactQueuesWithTheEffectiveChange(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	f.apply(t, f.head(t))
	before := availabilityFactCount(t, f)
	f.report(t)
	if got := availabilityFactCount(t, f); got != before+1 {
		t.Fatalf("availability facts = %d, want %d", got, before+1)
	}
	row := lastAvailabilityFact(t, f)
	if row.family != "availability" || row.variant != string(devices.EntityAvailabilityAvailable) {
		t.Fatalf("fact = %#v, want an available availability fact", row)
	}
	if row.previousStatus != string(devices.EntityAvailabilityUnknown) {
		t.Fatalf("previous status = %q, want unknown", row.previousStatus)
	}
	if row.source != "entity_report" {
		t.Fatalf("source = %q, want entity_report", row.source)
	}
	if row.reasonCode.Valid {
		t.Fatalf("reason code = %q, want absent for available", row.reasonCode.String)
	}
	if row.receiveOrder < 1 {
		t.Fatalf("receive order = %d, want positive", row.receiveOrder)
	}
	if want := formatTime(f.at); row.observedAt != want {
		t.Fatalf("observed_at = %q, want %q", row.observedAt, want)
	}
}

// TestAvailabilityFactQueuesOnlyOnStatusChange proves a reason-code-only
// effective change remains retained history but queues no Fact, while a later
// status change still carries the previous status.
func TestAvailabilityFactQueuesOnlyOnStatusChange(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	f.apply(t, f.head(t))
	f.report(t)

	f.at = f.at.Add(time.Second)
	f.heartbeat(t, adapters.AdapterHealthUnhealthy)
	f.apply(t, f.head(t))
	factsAfterDown := availabilityFactCount(t, f)
	transitionsAfterDown := projectionHistoryCount(t, f)

	// The same unavailable status with a different reason records one transition
	// and queues nothing: a hold compares status, and expiry reads the reason.
	f.at = f.at.Add(time.Second)
	recordAvailabilityHeartbeat(t, f, adapters.AdapterHealthUnhealthy, "adapter.simulator.timeout")
	f.apply(t, f.head(t))
	if got := availabilityFactCount(t, f); got != factsAfterDown {
		t.Fatalf("reason-only change queued %d facts, want 0", got-factsAfterDown)
	}
	if got := projectionHistoryCount(t, f); got != transitionsAfterDown+1 {
		t.Fatalf("reason-only change recorded %d transitions, want 1", got-transitionsAfterDown)
	}

	// A later status change still publishes one Fact, and previous_status names
	// the previous status rather than the reason-only transition's status.
	f.at = f.at.Add(time.Second)
	f.heartbeat(t, adapters.AdapterHealthHealthy)
	f.apply(t, f.head(t))
	if got := availabilityFactCount(t, f); got != factsAfterDown+1 {
		t.Fatalf("status change queued %d facts, want 1", got-factsAfterDown)
	}
	row := lastAvailabilityFact(t, f)
	if row.variant != string(devices.EntityAvailabilityUnknown) {
		t.Fatalf("status change variant = %q, want unknown", row.variant)
	}
	if row.previousStatus != string(devices.EntityAvailabilityUnavailable) {
		t.Fatalf("previous status = %q, want unavailable", row.previousStatus)
	}
}

func recordAvailabilityHeartbeat(
	t *testing.T,
	f *projectionFixture,
	status adapters.AdapterHealthStatus,
	reason string,
) {
	t.Helper()
	input := adapters.AdapterHeartbeat{
		AdapterID: "simulator", RuntimeID: testRuntimeID,
		ExternalStatus: status, SourceObservedAt: f.at,
	}
	if reason != "" {
		input.Reason = &adapters.HealthReason{Code: reason}
	}
	if _, err := f.adapters.RecordAdapterHeartbeat(context.Background(), input); err != nil {
		t.Fatal(err)
	}
}
func TestAvailabilityFactSkipsNoOpDuplicateAndObsoleteRecomputations(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	f.apply(t, f.head(t))
	f.report(t)
	afterReport := availabilityFactCount(t, f)

	// A repeated report recomputes the same effective status, source and
	// reason, so it is not a change even though it is a new request.
	f.at = f.at.Add(time.Second)
	f.report(t)
	if got := availabilityFactCount(t, f); got != afterReport {
		t.Fatalf("no-op recomputation queued %d rows, want 0", got-afterReport)
	}

	f.at = f.at.Add(time.Second)
	f.heartbeat(t, adapters.AdapterHealthUnhealthy)
	down := f.head(t)
	f.apply(t, down)
	afterDown := availabilityFactCount(t, f)

	// A duplicate snapshot never recomputes at all.
	result, err := f.repository.ApplyAdapterHealth(
		context.Background(), projectionUpdate(t, down), f.at,
	)
	if err != nil || result.Disposition != devices.HealthProjectionDuplicate {
		t.Fatalf("duplicate = %#v, %v", result, err)
	}
	if got := availabilityFactCount(t, f); got != afterDown {
		t.Fatalf("duplicate snapshot queued %d rows", got-afterDown)
	}

	// An obsolete revision is ignored too.
	f.at = f.at.Add(time.Second)
	f.heartbeat(t, adapters.AdapterHealthHealthy)
	f.apply(t, f.head(t))
	afterUp := availabilityFactCount(t, f)
	result, err = f.repository.ApplyAdapterHealth(
		context.Background(), projectionUpdate(t, down), f.at,
	)
	if err != nil || result.Disposition != devices.HealthProjectionObsolete {
		t.Fatalf("obsolete = %#v, %v", result, err)
	}
	if got := availabilityFactCount(t, f); got != afterUp {
		t.Fatalf("obsolete revision queued %d rows", got-afterUp)
	}
}

// TestAvailabilityFactRollsBackWithTheEffectiveChange proves the fact is queued
// in the same transaction: a mint failure leaves no effective change behind.
func TestAvailabilityFactRollsBackWithTheEffectiveChange(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	f.apply(t, f.head(t))
	f.report(t)
	f.at = f.at.Add(time.Second)
	f.heartbeat(t, adapters.AdapterHealthUnhealthy)
	update := projectionUpdate(t, f.head(t))
	factsBefore := availabilityFactCount(t, f)
	historyBefore := projectionHistoryCount(t, f)
	f.repository.deviceFactID = func() (devices.DeviceFactID, error) {
		return "", errors.New("injected fact identity failure")
	}
	if _, err := f.repository.ApplyAdapterHealth(
		context.Background(), update, f.at,
	); err == nil {
		t.Fatal("availability change committed without its queued fact")
	}
	if got := availabilityFactCount(t, f); got != factsBefore {
		t.Fatalf("failed change queued %d rows", got-factsBefore)
	}
	if got := projectionHistoryCount(t, f); got != historyBefore {
		t.Fatalf("failed change committed %d transitions", got-historyBefore)
	}
	f.availability(t, devices.EntityAvailabilityAvailable, "")
}

// TestAvailabilityFactsAcrossOneAdapterRestart measures risk 2: an Adapter that
// owns three Entities goes unhealthy and healthy again. Each Entity has one
// effective change per direction, so the restart adds 2N rows rather than one
// row per health snapshot or revision.
func TestAvailabilityFactsAcrossOneAdapterRestart(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	second := validDomainRegistration()
	second.BindingKey = "office-light-2"
	second.Device.Name = "Office light 2"
	second.Device.ExternalID = nil
	second.Entities = []devices.EntityDescriptor{
		registrationEntity("power", "light.office.2.power"),
		registrationEntity("power2", "light.office.2.power2"),
	}
	binding, err := f.service.Register(context.Background(), "simulator", testRuntimeID, second)
	if err != nil {
		t.Fatal(err)
	}
	entityIDs := []devices.EntityID{f.entityID}
	for _, entity := range binding.Entities {
		entityIDs = append(entityIDs, entity.EntityID)
	}
	if len(entityIDs) != 3 {
		t.Fatalf("fixture entities = %d, want 3", len(entityIDs))
	}
	f.apply(t, f.head(t))
	reports := make([]devices.EntityAvailabilityReport, len(entityIDs))
	for index, entityID := range entityIDs {
		reports[index] = devices.EntityAvailabilityReport{
			EntityID: entityID, Status: devices.EntityAvailabilityAvailable, SourceObservedAt: f.at,
		}
	}
	write := testAvailabilityWrite(t, devices.AvailabilityBatchWrite{
		AdapterID: "simulator", RuntimeID: testRuntimeID, ReportedAt: f.at, Reports: reports,
	})
	if _, err = f.repository.ReportEntityAvailability(context.Background(), write); err != nil {
		t.Fatal(err)
	}
	before := availabilityFactCount(t, f)

	f.at = f.at.Add(time.Second)
	f.heartbeat(t, adapters.AdapterHealthUnhealthy)
	f.apply(t, f.head(t))
	afterDown := availabilityFactCount(t, f)
	// A duplicate projection of the same unhealthy snapshot adds nothing.
	duplicate, err := f.repository.ApplyAdapterHealth(
		context.Background(), projectionUpdate(t, f.head(t)), f.at,
	)
	if err != nil || duplicate.Disposition != devices.HealthProjectionDuplicate {
		t.Fatalf("duplicate = %#v, %v", duplicate, err)
	}
	if got := availabilityFactCount(t, f); got != afterDown {
		t.Fatalf("duplicate unhealthy snapshot queued %d rows", got-afterDown)
	}

	// A reason-only unhealthy snapshot records history but queues nothing.
	f.at = f.at.Add(time.Second)
	recordAvailabilityHeartbeat(t, f, adapters.AdapterHealthUnhealthy, "adapter.simulator.timeout")
	f.apply(t, f.head(t))
	afterReasonOnly := availabilityFactCount(t, f)
	if got := afterReasonOnly - afterDown; got != 0 {
		t.Fatalf("reason-only unhealthy snapshot queued %d rows", got)
	}

	f.at = f.at.Add(time.Second)
	f.heartbeat(t, adapters.AdapterHealthHealthy)
	f.apply(t, f.head(t))
	afterUp := availabilityFactCount(t, f)
	// Reconnecting Entity reports restore the available status.
	f.at = f.at.Add(time.Second)
	for index := range reports {
		reports[index].SourceObservedAt = f.at
	}
	write = testAvailabilityWrite(t, devices.AvailabilityBatchWrite{
		AdapterID: "simulator", RuntimeID: testRuntimeID, ReportedAt: f.at, Reports: reports,
	})
	if _, err = f.repository.ReportEntityAvailability(context.Background(), write); err != nil {
		t.Fatal(err)
	}
	afterReports := availabilityFactCount(t, f)

	t.Logf(
		"availability facts for one restart of a 3-Entity Adapter: health down %d, reason-only %d, health up %d, reconnect reports %d",
		afterDown-before,
		afterReasonOnly-afterDown,
		afterUp-afterReasonOnly,
		afterReports-afterUp,
	)
	if got := afterDown - before; got != 3 {
		t.Fatalf("health-down facts = %d, want 3", got)
	}
	if got := afterReasonOnly - afterDown; got != 0 {
		t.Fatalf("reason-only facts = %d, want 0", got)
	}
	if got := afterUp - afterReasonOnly; got != 3 {
		t.Fatalf("health-up facts = %d, want 3", got)
	}
	if got := afterReports - afterUp; got != 3 {
		t.Fatalf("reconnect report facts = %d, want 3", got)
	}
}

type availabilityFactRow struct {
	family         string
	variant        string
	previousStatus string
	source         string
	reasonCode     nullableTestText
	receiveOrder   int64
	observedAt     string
}

// nullableTestText reads a nullable text column without exposing SQL types to
// the assertions.
type nullableTestText struct {
	String string
	Valid  bool
}

func (text *nullableTestText) Scan(value any) error {
	switch typed := value.(type) {
	case nil:
		text.String, text.Valid = "", false
	case string:
		text.String, text.Valid = typed, true
	case []byte:
		text.String, text.Valid = string(typed), true
	default:
		return errors.New("unexpected nullable text storage type")
	}
	return nil
}

func availabilityFactCount(t *testing.T, f *projectionFixture) int {
	t.Helper()
	var count int
	if err := f.database.QueryRow(
		"SELECT count(*) FROM device_facts_outbox WHERE family = 'availability'",
	).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func lastAvailabilityFact(t *testing.T, f *projectionFixture) availabilityFactRow {
	t.Helper()
	var row availabilityFactRow
	if err := f.database.QueryRow(`
		SELECT family, variant, coalesce(availability_previous_status, ''), availability_source,
		       availability_reason_code, availability_receive_order, observed_at
		FROM device_facts_outbox WHERE family = 'availability'
		ORDER BY enqueue_order DESC LIMIT 1`,
	).Scan(
		&row.family, &row.variant, &row.previousStatus, &row.source,
		&row.reasonCode, &row.receiveOrder, &row.observedAt,
	); err != nil {
		t.Fatal(err)
	}
	return row
}
