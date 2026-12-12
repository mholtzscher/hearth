//go:build integration

package simulator_test

import (
	"context"
	"log/slog"
	"path/filepath"
	"sync"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adaptersnats "github.com/mholtzscher/hearth/internal/modules/adapters/nats"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	devicessqlite "github.com/mholtzscher/hearth/internal/modules/devices/sqlite"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	simulatorapp "github.com/mholtzscher/hearth/simulator/app"
	"github.com/mholtzscher/hearth/tests/journeys/internal/deliverytest"
)

// lifecycleStore shares records across With-derived handlers. notify wakes
// one waiter after every append so event waits do not poll.
type lifecycleStore struct {
	mutex   sync.Mutex
	records []slog.Record
	notify  chan struct{}
}

type lifecycleHandler struct {
	store    *lifecycleStore
	minLevel slog.Level
	attrs    []slog.Attr
}

func lifecycleLogger(level slog.Level) (*slog.Logger, *lifecycleHandler) {
	handler := &lifecycleHandler{
		store:    &lifecycleStore{notify: make(chan struct{}, 1)},
		minLevel: level,
	}
	return slog.New(handler), handler
}

func (handler *lifecycleHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= handler.minLevel
}

func (handler *lifecycleHandler) Handle(_ context.Context, record slog.Record) error {
	combined := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	combined.AddAttrs(handler.attrs...)
	record.Attrs(func(attr slog.Attr) bool {
		combined.AddAttrs(attr)
		return true
	})
	handler.store.mutex.Lock()
	defer handler.store.mutex.Unlock()
	handler.store.records = append(handler.store.records, combined)
	select {
	case handler.store.notify <- struct{}{}:
	default:
	}
	return nil
}

func (handler *lifecycleHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	combined := append(append([]slog.Attr(nil), handler.attrs...), attrs...)
	return &lifecycleHandler{store: handler.store, minLevel: handler.minLevel, attrs: combined}
}

func (handler *lifecycleHandler) WithGroup(string) slog.Handler { return handler }

func lifecycleRecords(handler *lifecycleHandler) []slog.Record {
	handler.store.mutex.Lock()
	defer handler.store.mutex.Unlock()
	return append([]slog.Record(nil), handler.store.records...)
}

func lifecycleAttr(record slog.Record, key string) (slog.Value, bool) {
	var found slog.Value
	matched := false
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == key {
			found = attr.Value
			matched = true
			return false
		}
		return true
	})
	return found, matched
}

// This test protects the simulator startup milestone and fails if the
// simulator.initialized record is missing or carries the wrong identity, if
// the adapter health observed through the API is not healthy, or if clean
// cancellation reports an error.
func TestRunInitializesAndStopsCleanly(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	logger, recorder := lifecycleLogger(slog.LevelInfo)

	server := natstest.StartServer(t)
	coreConnection, err := natsgo.Connect(server.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(coreConnection.Close)

	service := startSimulatorTestCore(ctx, t, coreConnection, logger)

	runContext, stopRun := context.WithCancel(ctx)
	runErrors := make(chan error, 1)
	config := scriptedConfig()
	config.NATSURL = server.ClientURL()
	go func() {
		runErrors <- simulatorapp.Run(runContext, config, logger)
	}()

	initialized := waitForLifecycleEvent(t, recorder, "simulator.initialized", 10*time.Second)
	requireSimulatorInitialized(t, initialized)
	instance, err := service.GetAdapter(ctx, "simulator")
	if err != nil {
		t.Fatal(err)
	}
	if instance.Health.Status != adapters.AdapterHealthHealthy {
		t.Fatalf("simulator health = %#v, want healthy", instance.Health)
	}

	stopRun()
	select {
	case runErr := <-runErrors:
		if runErr != nil {
			t.Fatalf("Run returned after cancellation: %v", runErr)
		}
	case <-ctx.Done():
		t.Fatalf("Run did not stop after cancellation: %v", ctx.Err())
	}
}

// startSimulatorTestCore assembles the minimal core transports the simulator
// application needs: session, registration, availability, and JetStream
// observation resources.
func startSimulatorTestCore(
	ctx context.Context,
	t *testing.T,
	coreConnection *natsgo.Conn,
	logger *slog.Logger,
) *testCoreService {
	t.Helper()
	database := dbtest.OpenMigrated(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog, err := devices.NewBuiltinTypeCatalog()
	if err != nil {
		t.Fatal(err)
	}
	repository := devicessqlite.NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	service := newCoreService(database,
		devicessqlite.DeviceStores(repository),
		devicesnats.NewCommandSender(coreConnection, mustCompileValidator(t)),
		catalog,
		devices.Dependencies{Logger: slog.New(slog.DiscardHandler)},
	)
	validator := mustCompileValidator(t)
	js, err := jetstream.New(coreConnection)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = devicesnats.ProvisionObservationResources(ctx, js); err != nil {
		t.Fatal(err)
	}
	deliverytest.StartHealth(t, coreConnection, validator, service.healthStore, service.Service)
	sessions, err := adaptersnats.StartSessionServer(coreConnection, validator, service, service, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sessions.Close(context.Background()) })
	registrations, err := devicesnats.StartRegistrationServer(coreConnection, validator, service, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = registrations.Drain() })
	availability, err := devicesnats.StartEntityAvailabilityServer(coreConnection, validator, service, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = availability.Drain() })
	return service
}

func requireSimulatorInitialized(t *testing.T, initialized slog.Record) {
	t.Helper()
	if mode, ok := lifecycleAttr(initialized, "mode"); !ok || mode.String() != "scripted" {
		t.Fatalf("simulator.initialized mode = %#v, want scripted", initialized)
	}
	if devices, ok := lifecycleAttr(initialized, "devices"); !ok || devices.Int64() != 1 {
		t.Fatalf("simulator.initialized devices = %#v, want 1", initialized)
	}
	if entities, ok := lifecycleAttr(initialized, "entities"); !ok || entities.Int64() != 1 {
		t.Fatalf("simulator.initialized entities = %#v, want 1", initialized)
	}
	if component, ok := lifecycleAttr(initialized, "component"); !ok || component.String() != "simulator" {
		t.Fatalf("simulator.initialized component = %#v, want simulator", initialized)
	}
}

func mustCompileValidator(t *testing.T) *contractsv1.Validator {
	t.Helper()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return validator
}

// waitForLifecycleEvent blocks until a recorded event appears or the timeout
// elapses. The recorder signals every append, so a recorded event is observed
// without polling.
func waitForLifecycleEvent(
	t *testing.T,
	recorder *lifecycleHandler,
	event string,
	timeout time.Duration,
) slog.Record {
	t.Helper()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		for _, record := range lifecycleRecords(recorder) {
			if value, ok := lifecycleAttr(record, "event"); ok && value.String() == event {
				return record
			}
		}
		select {
		case <-deadline.C:
			t.Fatalf("timed out waiting for log event %q", event)
		case <-recorder.store.notify:
		}
	}
}
