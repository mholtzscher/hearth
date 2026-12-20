// Package sqlite implements the devices persistence capabilities over one
// SQLite database: transaction boundaries, query execution, row mapping, and
// the generated dbsqlc queries. It imports the devices domain, never the
// reverse, so domain policy never depends on SQL row types.
package sqlite

import (
	"database/sql"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite/dbsqlc"
)

var (
	_ devices.MetadataRepository            = (*DeviceRepository)(nil)
	_ devices.RegistrationRepository        = (*DeviceRepository)(nil)
	_ devices.OwnedMappingRepository        = (*DeviceRepository)(nil)
	_ devices.AvailabilityHistoryRepository = (*DeviceRepository)(nil)
	_ devices.HealthProjectionRepository    = (*DeviceRepository)(nil)
	_ devices.AvailabilityRepository        = (*DeviceRepository)(nil)
	_ devices.ReadRepository                = (*DeviceRepository)(nil)
	_ devices.HistoryRollupReader           = (*DeviceRepository)(nil)
	_ devices.EnablementRepository          = (*DeviceRepository)(nil)
	_ devices.CommandLedger                 = (*DeviceRepository)(nil)
	_ devices.ObservationRepository         = (*DeviceRepository)(nil)
	_ devices.EntityEventRepository         = (*DeviceRepository)(nil)
	_ devices.DeviceFactOutbox              = (*DeviceRepository)(nil)
)

// DeviceRepository implements the devices persistence capabilities over one
// migrated database, keeping related evidence and outbox writes transactional.
type DeviceRepository struct {
	readDB      *sql.DB
	readQueries *dbsqlc.Queries
	database    *sql.DB
	queries     *dbsqlc.Queries
	catalog     *devices.TypeCatalog
	// deviceFactID mints the stable identity of one Device Fact. It is called
	// inside the transaction that commits the fact's evidence, so a mint failure
	// rolls the evidence back and inbound redelivery can retry both together.
	deviceFactID func() (devices.DeviceFactID, error)
	// completed reports each terminal Command record after its transaction
	// commits. It is the repository's only Command outcome owner.
	completed devices.CommandCompleted
}

// NewDeviceRepository binds device persistence to a migrated database, the
// Entity-type catalog used to validate State and command-linked outcomes, and
// the terminal-Command reporter its transaction helper calls after commit.
func NewDeviceRepository(
	database *sql.DB,
	catalog *devices.TypeCatalog,
	completed devices.CommandCompleted,
) *DeviceRepository {
	return newDeviceRepository(database, catalog, devices.NewDeviceFactID, completed)
}

// newDeviceRepository is the single repository constructor. The Device Fact ID
// generator is injected so one test can make a mint fail inside a devices
// transaction and prove the evidence rolls back with it; production always
// mints canonical fct_ identities.
func newDeviceRepository(
	database *sql.DB,
	catalog *devices.TypeCatalog,
	deviceFactID func() (devices.DeviceFactID, error),
	completed devices.CommandCompleted,
) *DeviceRepository {
	if completed == nil {
		panic("devices: CommandCompleted hook is required")
	}
	if deviceFactID == nil {
		deviceFactID = devices.NewDeviceFactID
	}
	queries := dbsqlc.New(database)
	return &DeviceRepository{
		readDB:       database,
		readQueries:  queries,
		database:     database,
		queries:      queries,
		catalog:      catalog,
		deviceFactID: deviceFactID,
		completed:    completed,
	}
}

// WithReadDB configures a separate reader pool before the repository is shared.
func (repository *DeviceRepository) WithReadDB(readDB *sql.DB) *DeviceRepository {
	if readDB != nil {
		repository.readDB = readDB
		repository.readQueries = dbsqlc.New(readDB)
	}
	return repository
}

// DeviceStores exposes one SQLite repository through each Service capability.
func DeviceStores(repository *DeviceRepository) devices.Stores {
	return devices.Stores{
		Registration:        repository,
		OwnedMappings:       repository,
		AvailabilityHistory: repository,
		HealthProjection:    repository,
		Availability:        repository,
		Reads:               repository,
		HistoryRollups:      repository,
		StateChanges:        repository,
		Enablement:          repository,
		Metadata:            repository,
		Labels:              repository,
		Commands:            repository,
		Observations:        repository,
		EntityEvents:        repository,
	}
}
