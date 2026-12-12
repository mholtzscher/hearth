//go:build integration

package simulator_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adapterssqlite "github.com/mholtzscher/hearth/internal/modules/adapters/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type runtimeService interface {
	ClaimAdapterRuntime(context.Context, adapters.ClaimAdapterRuntimeParams) error
	RecordAdapterHeartbeat(context.Context, adapters.AdapterHeartbeat) (adapters.HeartbeatResult, error)
	ReleaseAdapterRuntime(context.Context, string, adapters.RuntimeID) error
	ExpireAdapterLeases(context.Context, time.Time) error
	GetAdapter(context.Context, string) (adapters.AdapterInstance, error)
}

func waitForFixtureAvailableEntity(
	ctx context.Context,
	t *testing.T,
	service *testCoreService,
	id devices.EntityID,
) devices.EntityWithState {
	t.Helper()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		entity, err := service.GetEntity(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if entity.Availability.Status == devices.EntityAvailabilityAvailable {
			return entity
		}
		select {
		case <-ctx.Done():
			t.Fatalf("Entity availability did not catch up: %#v", entity.Availability)
		case <-ticker.C:
		}
	}
}

type testCoreService struct {
	*devices.Service
	runtimeService

	healthStore *adapterssqlite.AdapterRepository
}

func newCoreService(
	database *sql.DB,
	stores devices.Stores,
	sender devices.CommandSender,
	catalog *devices.TypeCatalog,
	dependencies devices.Dependencies,
) *testCoreService {
	runtimeRepository := adapterssqlite.NewAdapterRepository(database, adapters.DiscardInvocationCompleted)
	runtimes := adapters.NewService(
		adapterssqlite.AdapterStores(runtimeRepository),
		adapters.Dependencies{Now: dependencies.Now, Logger: dependencies.Logger},
	)
	stores.AdapterReads = runtimes
	return &testCoreService{devices.NewService(stores, sender, catalog, dependencies), runtimes, runtimeRepository}
}
