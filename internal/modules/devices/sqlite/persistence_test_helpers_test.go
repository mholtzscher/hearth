//go:build integration

package sqlite //nolint:testpackage // Shared fixtures for the package-private SQLite persistence tests.

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adapterssqlite "github.com/mholtzscher/hearth/internal/modules/adapters/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// testAdapterLeaseDuration is the Adapter runtime lease window the adapters
// domain applies in Service.ClaimAdapterRuntime and Service.RecordAdapterHeartbeat.
// The domain package keeps its own copy private, so the SQLite tests state the
// window they expect instead of reaching across the package boundary.
const testAdapterLeaseDuration = 15 * time.Second

// testEntityEventDeleteBatchSize mirrors the private devices Entity Event
// retention batch policy. The multi-batch sweep test seeds more than two full
// batches, so this value must track the retention policy it exercises.
const testEntityEventDeleteBatchSize = 500

// Fixture identities handed to Service.ExecuteCommand so a test can assert the
// caller-supplied Command and Correlation identities survive persistence.
const (
	commandTestEntityID      = devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	commandTestID            = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	commandTestCorrelationID = devices.CorrelationID("cor_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	commandTestObservationID = devices.ObservationID("obs_01890f47-7a6b-7c4d-8e9f-0123456789ab")
)

// newTestService assembles Devices stores and an independent Adapter reader
// against the same migrated database. Neither repository shares its transaction.
func newTestService(
	repository *DeviceRepository,
	sender devices.CommandSender,
	catalog *devices.TypeCatalog,
	dependencies devices.Dependencies,
) *devices.Service {
	stores := DeviceStores(repository)
	stores.AdapterReads = adapters.NewService(
		adapterssqlite.AdapterStores(adapterRepository(repository)),
		adapters.Dependencies{},
	)
	return devices.NewService(stores, sender, catalog, dependencies)
}

func adapterRepository(repository *DeviceRepository) *adapterssqlite.AdapterRepository {
	return adapterssqlite.NewAdapterRepository(repository.database)
}

// applyPendingAdapterHealth deliberately catches this fixture up through the
// public projection boundary. Adapter commits and projection commits remain
// independent; these tests exercise non-lag behavior at the snapshot's time.
func applyPendingAdapterHealth(t *testing.T, repository *DeviceRepository) {
	t.Helper()
	runtimes := adapterRepository(repository)
	for {
		updates, err := runtimes.ListPendingHealthUpdates(t.Context(), 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(updates) == 0 {
			return
		}
		pending := updates[0]
		_, err = repository.ApplyAdapterHealth(t.Context(), devices.AdapterHealthUpdate{
			MessageID: string(pending.ID), Snapshot: pending.Snapshot,
		}, pending.Snapshot.EvidenceAt)
		if err != nil {
			t.Fatal(err)
		}
		if err = runtimes.DeleteHealthUpdate(t.Context(), pending.ID); err != nil {
			t.Fatal(err)
		}
	}
}

// newAvailabilityRequestID mints one canonical avl_ request identity for an
// availability batch. The SQLite repository validates the stored request
// identity, so the fixture keeps the canonical UUIDv7 shape.
func newAvailabilityRequestID(t availabilityTestT) string {
	t.Helper()
	value, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return "avl_" + value.String()
}

// commandSenderFunc adapts a function to the devices CommandSender seam so a
// test can script the exact acceptance one dispatch returns.
type commandSenderFunc func(
	context.Context, string, adapters.RuntimeID, devices.CommandRequest,
) (devices.CommandAcceptance, error)

func (send commandSenderFunc) Send(
	ctx context.Context,
	adapterID string,
	runtimeID adapters.RuntimeID,
	request devices.CommandRequest,
) (devices.CommandAcceptance, error) {
	return send(ctx, adapterID, runtimeID, request)
}

// commandValidationDependencies panics when validation reads the command clock
// or mints an identity, so a validation-only path cannot quietly do either.
func commandValidationDependencies() devices.Dependencies {
	return devices.Dependencies{
		Now:              func() time.Time { panic("validation read the command clock") },
		NewCommandID:     func() (devices.CommandID, error) { panic("validation generated a command ID") },
		NewCorrelationID: func() (devices.CorrelationID, error) { panic("validation generated a correlation ID") },
	}
}

// recordingDeviceFactNotifier counts the wake hints a service sends so a test
// can prove exactly how many queued facts were announced.
type recordingDeviceFactNotifier struct {
	mutex    sync.Mutex
	notified int
}

func (notifier *recordingDeviceFactNotifier) NotifyPendingDeviceFacts() {
	notifier.mutex.Lock()
	notifier.notified++
	notifier.mutex.Unlock()
}

func (notifier *recordingDeviceFactNotifier) count() int {
	notifier.mutex.Lock()
	defer notifier.mutex.Unlock()
	return notifier.notified
}

func adapterModelReason(code string) *adapters.HealthReason {
	if code == "" {
		return nil
	}
	return &adapters.HealthReason{Code: code}
}

// applyAvailabilityFactsMigration applies migration 36's Up SQL to a historical
// database, because current projection code queues availability facts and an
// older fixture schema cannot store them. The test's own migration journey still
// runs the migration again when it reaches that version, which rebuilds the
// same table shape from the retained rows.
func applyAvailabilityFactsMigration(t *testing.T, database *sql.DB) {
	t.Helper()
	changes, err := os.ReadFile("../../../platform/db/migrations/00036_availability_facts.sql")
	if err != nil {
		t.Fatal(err)
	}
	up, _, _ := strings.Cut(string(changes), "-- +goose Down")
	if _, err = database.ExecContext(t.Context(), up); err != nil {
		t.Fatal(err)
	}
}

// clearDeviceFactOutbox discards pending facts a fixture setup committed, so a
// test can assert the facts its own action queued.
func clearDeviceFactOutbox(t *testing.T, database *sql.DB) {
	t.Helper()
	if _, err := database.ExecContext(t.Context(), "DELETE FROM device_facts_outbox"); err != nil {
		t.Fatal(err)
	}
}

// addHistoricalRetiredAt gives a pre-35 fixture the retirement marker that
// current claim code reads. Call dropHistoricalRetiredAt before the test applies
// migration 35 itself.
func addHistoricalRetiredAt(t *testing.T, database *sql.DB) {
	t.Helper()
	if _, err := database.ExecContext(
		t.Context(),
		"ALTER TABLE adapter_instances ADD COLUMN retired_at TEXT",
	); err != nil {
		t.Fatal(err)
	}
}

func dropHistoricalRetiredAt(t *testing.T, database *sql.DB) {
	t.Helper()
	if _, err := database.ExecContext(t.Context(), "ALTER TABLE adapter_instances DROP COLUMN retired_at"); err != nil {
		t.Fatal(err)
	}
}
