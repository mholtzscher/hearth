//go:build integration

package zigbee2mqtt_test //nolint:cyclop // Journey scenarios keep each end-to-end flow in one test.

import (
	"context"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	zigbeeapp "github.com/mholtzscher/hearth/adapters/zigbee2mqtt/app"
	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	devicessqlite "github.com/mholtzscher/hearth/internal/modules/devices/sqlite"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/sdk/adapter"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
)

// TestRunReportsUnexpectedSessionClosure protects application-owned shutdown
// ordering through production Core: after the Adapter Function server is
// registered, losing the runtime lease closes the SDK Session unexpectedly, and
// Run must report that terminal failure instead of treating it as a requested
// shutdown. Requested shutdown returning success stays covered by the other
// process journeys.
func TestRunReportsUnexpectedSessionClosure(t *testing.T) {
	t.Parallel()
	logger := slog.New(slog.DiscardHandler)

	server := startTestNATSServer(t)
	coreConnection, err := natsgo.Connect(server.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(coreConnection.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	database := dbtest.OpenMigrated(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog, err := devices.NewBuiltinTypeCatalog()
	if err != nil {
		t.Fatal(err)
	}
	repository := devicessqlite.NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	js, err := jetstream.New(coreConnection)
	if err != nil {
		t.Fatal(err)
	}
	durable, err := devicesnats.ProvisionObservationResources(ctx, js)
	if err != nil {
		t.Fatal(err)
	}
	service := newCoreService(database,
		devicessqlite.DeviceStores(repository),
		devicesnats.NewCommandSender(coreConnection, validator),
		catalog,
	)
	startCoreTransports(ctx, t, coreConnection, durable, validator, service, logger)

	runContext, stopRun := context.WithCancel(ctx)
	defer stopRun()
	runErrors := make(chan error, 1)
	go func() {
		runErrors <- zigbeeapp.Run(runContext, zigbeeapp.Config{
			AdapterID: "zigbee2mqtt",
			NATSURL:   server.ClientURL(),
			MQTT: zigbeeapp.MQTTConfig{
				URL: "tcp://127.0.0.1:1", BaseTopic: "zigbee2mqtt",
			},
		}, logger)
	}()

	waitForRegisteredFunction(ctx, t, service, "zigbee2mqtt", "refresh_entity")
	if err = service.ExpireAdapterLeases(ctx, time.Now().UTC().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}

	select {
	case runErr := <-runErrors:
		if !errors.Is(runErr, adapter.ErrRuntimeFenced) {
			t.Fatalf("Run after unexpected Session closure = %v, want %v", runErr, adapter.ErrRuntimeFenced)
		}
	case <-ctx.Done():
		t.Fatalf("Run did not report unexpected Session closure: %v", ctx.Err())
	}
}

func waitForRegisteredFunction(
	ctx context.Context,
	t *testing.T,
	service *testCoreService,
	adapterID string,
	functionKey adapters.FunctionKey,
) {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := service.functions.GetFunction(ctx, adapterID, functionKey); err == nil {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for Function %s/%s registration: %v", adapterID, functionKey, ctx.Err())
		case <-ticker.C:
		}
	}
}
