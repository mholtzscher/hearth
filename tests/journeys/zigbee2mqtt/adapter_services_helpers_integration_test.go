//go:build integration

package zigbee2mqtt_test

import (
	"context"
	"database/sql"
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

type testCoreService struct {
	*devices.Service
	runtimeService

	healthStore *adapterssqlite.AdapterRepository
	functions   *adapters.FunctionService
}

func newCoreService(
	database *sql.DB,
	stores devices.Stores,
	sender devices.CommandSender,
	catalog *devices.TypeCatalog,
) *testCoreService {
	dependencies := devices.Dependencies{}
	runtimeRepository := adapterssqlite.NewAdapterRepository(database, adapters.DiscardInvocationCompleted)
	runtimes := adapters.NewService(
		adapterssqlite.AdapterStores(runtimeRepository),
		adapters.Dependencies{Now: dependencies.Now, Logger: dependencies.Logger},
	)
	stores.AdapterReads = runtimes
	return &testCoreService{
		Service:        devices.NewService(stores, sender, catalog, dependencies),
		runtimeService: runtimes,
		healthStore:    runtimeRepository,
	}
}
