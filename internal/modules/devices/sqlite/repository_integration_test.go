//go:build integration

package sqlite //nolint:testpackage // Tests exercise package-private SQLite persistence behavior.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/sdk/entitytypes"
	contractpowerv1 "github.com/mholtzscher/hearth/sdk/entitytypes/powerv1"
)

func TestRegistrationWithoutAdapterRollsBackAndRetainsHistoryAfterClaim(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openMigratedDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	repository := NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	now := time.Date(2026, 8, 29, 11, 0, 0, 0, time.UTC)
	service := newTestService(
		repository,
		nil,
		catalog,
		devices.Dependencies{Now: func() time.Time { return now }},
	)
	if _, err := service.Register(
		ctx, "simulator", testRuntimeID, validDomainRegistration(),
	); !errors.Is(err, adapters.ErrRuntimeFenced) {
		t.Fatalf("registration before Adapter claim error = %v", err)
	}
	for _, table := range []string{
		"adapter_bindings", "devices", "entities", "adapter_entity_mappings",
	} {
		assertTableCount(t, database, table, 0)
	}

	if err := adapterRepository(repository).ClaimAdapterRuntime(
		ctx,
		testClaimWrite(testRuntimeID, now),
	); err != nil {
		t.Fatal(err)
	}
	applyPendingAdapterHealth(t, repository)
	now = now.Add(time.Second)
	if _, err := adapterRepository(repository).RecordAdapterHeartbeat(ctx, adapters.HeartbeatWrite{
		AdapterID: "simulator", RuntimeID: testRuntimeID, ExternalStatus: adapters.AdapterHealthHealthy,
		SourceObservedAt: now, ReceivedAt: now, LeaseExpiresAt: now.Add(testAdapterLeaseDuration),
	}); err != nil {
		t.Fatal(err)
	}
	applyPendingAdapterHealth(t, repository)
	binding := registerSimulatorLight(t, service)
	now = now.Add(time.Second)
	if _, reportErr := repository.ReportEntityAvailability(ctx, testAvailabilityWrite(t, devices.AvailabilityBatchWrite{
		AdapterID: "simulator", RuntimeID: testRuntimeID,
		Reports: []devices.EntityAvailabilityReport{{
			EntityID: binding.Entities[0].EntityID, Status: devices.EntityAvailabilityAvailable,
			SourceObservedAt: now,
		}},
		ReportedAt: now,
	})); reportErr != nil {
		t.Fatal(reportErr)
	}
	history, err := repository.ListEntityAvailabilityHistory(ctx, devices.ListEntityAvailabilityParams{
		EntityID: binding.Entities[0].EntityID, Limit: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Items) != 2 || history.Items[0].Status != "available" ||
		history.Items[1].Status != "unknown" || history.Items[1].Source != healthSourceCore {
		t.Fatalf("Entity history after retry = %#v", history.Items)
	}
}

func TestRegistrationIsIdempotentAndUpdatesDescriptors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hearth.db")
	database := openRegistrationDatabase(t, path)
	catalog := firstLightCatalog(t)
	now := time.Date(2026, 8, 20, 20, 0, 0, 123, time.FixedZone("test", -5*60*60))
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{Now: func() time.Time { return now }},
	)
	registration := validDomainRegistration()

	first, err := service.Register(ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), registration)
	if err != nil {
		t.Fatal(err)
	}
	registration.Device.Name = "Renamed light"
	deviceExternalID := "ha-device-renamed"
	registration.Device.ExternalID = &deviceExternalID
	registration.Entities[0].Name = "Renamed power"
	registration.Entities[0].ExternalID = "light.office-renamed"
	now = now.Add(time.Minute)
	second, err := service.Register(ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), registration)
	if err != nil {
		t.Fatal(err)
	}
	if second.DeviceID != first.DeviceID || second.Entities[0].EntityID != first.Entities[0].EntityID {
		t.Fatalf("re-registration changed IDs: first=%#v second=%#v", first, second)
	}

	database = reopenDatabase(t, database, path)
	var deviceName, entityName, storedDeviceExternalID, storedEntityExternalID, storedSupport string
	err = database.QueryRowContext(ctx, `
		SELECT d.name, e.name, b.external_device_id, m.external_entity_id, e.support_json
		FROM devices d
		JOIN adapter_bindings b ON b.device_id = d.id
		JOIN adapter_entity_mappings m
		  ON m.adapter_id = b.adapter_id AND m.binding_key = b.binding_key
		JOIN entities e ON e.id = m.entity_id
		WHERE b.adapter_id = ? AND b.binding_key = ?`, "zigbee2mqtt", registration.BindingKey,
	).Scan(&deviceName, &entityName, &storedDeviceExternalID, &storedEntityExternalID, &storedSupport)
	if err != nil {
		t.Fatal(err)
	}
	if deviceName != "Renamed light" || entityName != "Renamed power" ||
		storedDeviceExternalID != deviceExternalID || storedEntityExternalID != "light.office-renamed" ||
		storedSupport != `{"state":{},"operations":{"set":{}}}` {
		t.Fatalf(
			"persisted descriptors = %q %q %q %q %s",
			deviceName,
			entityName,
			storedDeviceExternalID,
			storedEntityExternalID,
			storedSupport,
		)
	}
}

func TestMultiEntityRegistrationIsAdditiveAndReturnsSubmittedOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	now := time.Date(2026, 8, 25, 12, 0, 0, 0, time.UTC)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{Now: func() time.Time { return now }},
	)

	power, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), validDomainRegistration(),
	)
	if err != nil {
		t.Fatal(err)
	}
	multi := multiEntityRegistration()
	combined, err := service.Register(ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), multi)
	if err != nil {
		t.Fatal(err)
	}
	if len(combined.Entities) != 2 || combined.Entities[0].Key != "power" || combined.Entities[1].Key != "brightness" {
		t.Fatalf("combined binding = %#v", combined)
	}
	if combined.DeviceID != power.DeviceID || combined.Entities[0].EntityID != power.Entities[0].EntityID {
		t.Fatalf("adding brightness changed existing IDs: power=%#v combined=%#v", power, combined)
	}

	reordered := multiEntityRegistration()
	reordered.Entities[0], reordered.Entities[1] = reordered.Entities[1], reordered.Entities[0]
	now = now.Add(time.Minute)
	reorderedBinding, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), reordered,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(reorderedBinding.Entities) != 2 || reorderedBinding.Entities[0].Key != "brightness" ||
		reorderedBinding.Entities[0].EntityID != combined.Entities[1].EntityID ||
		reorderedBinding.Entities[1].Key != "power" ||
		reorderedBinding.Entities[1].EntityID != combined.Entities[0].EntityID {
		t.Fatalf("reordered binding = %#v", reorderedBinding)
	}
	var powerEntityUpdatedAt, powerMappingUpdatedAt string
	if scanErr := database.QueryRowContext(ctx, `
		SELECT e.updated_at, m.updated_at
		FROM entities e JOIN adapter_entity_mappings m ON m.entity_id = e.id
		WHERE e.id = ?`, power.Entities[0].EntityID,
	).Scan(&powerEntityUpdatedAt, &powerMappingUpdatedAt); scanErr != nil {
		t.Fatal(scanErr)
	}

	brightnessOnly := multiEntityRegistration()
	brightnessOnly.Entities = brightnessOnly.Entities[1:]
	now = now.Add(time.Minute)
	omitted, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), brightnessOnly,
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(omitted.Entities) != 1 || omitted.Entities[0] != combined.Entities[1] {
		t.Fatalf("submitted-only binding = %#v", omitted)
	}
	assertCounts(t, database, 1, 2)
	var powerName string
	if scanErr := database.QueryRowContext(ctx, "SELECT name FROM entities WHERE id = ?", power.Entities[0].EntityID).
		Scan(&powerName); scanErr != nil {
		t.Fatal(scanErr)
	}
	if powerName != "Power" {
		t.Fatalf("omitted power name = %q", powerName)
	}
	var omittedEntityUpdatedAt, omittedMappingUpdatedAt string
	if scanErr := database.QueryRowContext(ctx, `
		SELECT e.updated_at, m.updated_at
		FROM entities e JOIN adapter_entity_mappings m ON m.entity_id = e.id
		WHERE e.id = ?`, power.Entities[0].EntityID,
	).Scan(&omittedEntityUpdatedAt, &omittedMappingUpdatedAt); scanErr != nil {
		t.Fatal(scanErr)
	}
	if omittedEntityUpdatedAt != powerEntityUpdatedAt || omittedMappingUpdatedAt != powerMappingUpdatedAt {
		t.Fatalf("omitted power was updated: entity %q -> %q, mapping %q -> %q",
			powerEntityUpdatedAt, omittedEntityUpdatedAt, powerMappingUpdatedAt, omittedMappingUpdatedAt)
	}
}

func TestRegistrationAllowsDeviceAggregateBeyondRequestLimit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{},
	)
	registration := validDomainRegistration()
	registration.Entities = make([]devices.EntityDescriptor, 64)
	for index := range registration.Entities {
		registration.Entities[index] = registrationEntity(
			fmt.Sprintf("power-%d", index), fmt.Sprintf("light.office.%d", index),
		)
	}
	if _, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), registration,
	); err != nil {
		t.Fatal(err)
	}

	additional := validDomainRegistration()
	additional.Entities = []devices.EntityDescriptor{registrationEntity("power-additional", "light.office.additional")}
	if _, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), additional,
	); err != nil {
		t.Fatal(err)
	}
	assertCounts(t, database, 1, 65)
}

func TestRegistrationRejectsExternalIDTransfersIndependentOfOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{},
	)
	original := multiEntityRegistration()
	binding, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), original,
	)
	if err != nil {
		t.Fatal(err)
	}

	entityIDs := make(map[string]devices.EntityID, len(binding.Entities))
	for _, entity := range binding.Entities {
		entityIDs[entity.Key] = entity.EntityID
	}

	swap := multiEntityRegistration()
	swap.Device.Name = "must roll back"
	swap.Entities[0].ExternalID, swap.Entities[1].ExternalID = swap.Entities[1].ExternalID, swap.Entities[0].ExternalID
	transfer := multiEntityRegistration()
	transfer.Device.Name = "must roll back"
	transfer.Entities[0].ExternalID = "light.office.new"
	transfer.Entities = append(transfer.Entities, registrationEntity("alternate", "light.office"))
	for _, registration := range []devices.Registration{
		swap,
		{
			BindingKey: swap.BindingKey, Device: swap.Device,
			Entities: []devices.EntityDescriptor{swap.Entities[1], swap.Entities[0]},
		},
		transfer,
		{
			BindingKey: transfer.BindingKey, Device: transfer.Device,
			Entities: []devices.EntityDescriptor{
				transfer.Entities[2], transfer.Entities[1], transfer.Entities[0],
			},
		},
	} {
		_, registerErr := service.Register(
			ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), registration,
		)
		assertRegistrationRejection(t, registerErr, devices.RegistrationIdentityConflict)
		assertTableCount(t, database, "adapter_entity_mappings", len(original.Entities))
		for _, entity := range original.Entities {
			var entityID devices.EntityID
			var externalID string
			if scanErr := database.QueryRowContext(ctx, `
				SELECT entity_id, external_entity_id FROM adapter_entity_mappings
				WHERE adapter_id = ? AND binding_key = ? AND entity_key = ?`,
				"zigbee2mqtt", original.BindingKey, entity.Key,
			).Scan(&entityID, &externalID); scanErr != nil {
				t.Fatal(scanErr)
			}
			if entityID != entityIDs[entity.Key] || externalID != entity.ExternalID {
				t.Fatalf("mapping %q = (%q, %q), want (%q, %q)",
					entity.Key, entityID, externalID, entityIDs[entity.Key], entity.ExternalID)
			}
		}
	}
	assertCounts(t, database, 1, 2)
	var deviceName string
	if scanErr := database.QueryRowContext(ctx, "SELECT name FROM devices").Scan(&deviceName); scanErr != nil {
		t.Fatal(scanErr)
	}
	if deviceName != original.Device.Name {
		t.Fatalf("failed identity reconciliation changed device name to %q", deviceName)
	}
}

func TestExternalIDCanTransferAcrossRegistrations(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{},
	)
	original, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), validDomainRegistration(),
	)
	if err != nil {
		t.Fatal(err)
	}

	release := validDomainRegistration()
	release.Entities[0].ExternalID = "light.office.new"
	released, err := service.Register(ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), release)
	if err != nil {
		t.Fatal(err)
	}
	claim := validDomainRegistration()
	claim.Entities = []devices.EntityDescriptor{registrationEntity("alternate", "light.office")}
	claimed, err := service.Register(ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), claim)
	if err != nil {
		t.Fatal(err)
	}
	if released.Entities[0].EntityID != original.Entities[0].EntityID ||
		claimed.Entities[0].EntityID == original.Entities[0].EntityID {
		t.Fatalf("release and claim bindings: original=%#v released=%#v claimed=%#v", original, released, claimed)
	}
	assertCounts(t, database, 1, 2)
}

func TestRegistrationRollsBackWhenLaterEntityWriteFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{
			NewEntityID: func() (devices.EntityID, error) {
				return devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab"), nil
			},
		},
	)

	_, err := service.Register(ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), multiEntityRegistration())
	var sqliteErr *sqlite.Error
	if !errors.As(err, &sqliteErr) || sqliteErr.Code() != sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY {
		t.Fatalf("duplicate generated Entity IDs: got %v, want SQLite primary key constraint", err)
	}
	for _, table := range []string{
		"devices", "entities", "adapter_bindings", "adapter_entity_mappings", "entity_availability_effective",
	} {
		assertTableCount(t, database, table, 0)
	}
	var transitions int
	if scanErr := database.QueryRowContext(ctx, "SELECT count(*) FROM health_transitions WHERE resource_kind = 'entity'").
		Scan(&transitions); scanErr != nil {
		t.Fatal(scanErr)
	}
	if transitions != 0 {
		t.Fatalf("entity transitions after rollback = %d", transitions)
	}
}

func TestReRegistrationReplacesNormalizedSupport(t *testing.T) {
	t.Parallel()
	type stateSupport struct {
		Mode string `json:"mode"`
	}
	type operations struct {
		Set struct{} `json:"set"`
	}
	type support struct {
		State      stateSupport `json:"state"`
		Operations operations   `json:"operations"`
	}
	type parameters struct {
		Value bool `json:"value"`
	}

	stateCodec := compileTestCodec[bool](t, "repository-state", `{"type":"boolean"}`)
	supportCodec := compileTestCodec[support](t, "repository-support", `{
		"type":"object","required":["state","operations"],"additionalProperties":false,
		"properties":{
			"state":{"type":"object","required":["mode"],"properties":{"mode":{"type":"string"}},"additionalProperties":false},
			"operations":{"type":"object","required":["set"],"properties":{"set":{"type":"object","maxProperties":0}},"additionalProperties":false}
		}}`)
	parametersCodec := compileTestCodec[parameters](
		t,
		"repository-parameters",
		`{"type":"object","required":["value"],"properties":{"value":{"type":"boolean"}},"additionalProperties":false}`,
	)
	set := devices.DefineOperation(
		devices.OperationNameSet,
		parametersCodec,
		func(value support) (struct{}, bool) { return value.Operations.Set, true },
		func(_ support, _ struct{}, _ parameters) error { return nil },
		time.Second,
		devices.OutcomeObserved,
		func(parameters parameters, state bool) bool { return parameters.Value == state },
	)
	definition, err := devices.DefineEntityType(
		"test.mutable/v1",
		stateCodec,
		supportCodec,
		func(_ support) error { return nil },
		func(_ support, _ bool) error { return nil },
		func(left, right bool) bool { return left == right },
		set,
	)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := devices.NewTypeCatalog([]devices.EntityTypeDefinition{definition})
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hearth.db")
	database := openRegistrationDatabase(t, path)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{},
	)
	registration := validDomainRegistration()
	registration.Entities[0].TypeID = "test.mutable/v1"
	registration.Entities[0].Support = devices.EntitySupport(`{"state":{"mode":"first"},"operations":{"set":{}}}`)
	first, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	registration.Entities[0].Support = devices.EntitySupport(
		`{ "operations": { "set": {} }, "state": { "mode": "second" } }`,
	)
	second, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	if first.DeviceID != second.DeviceID || first.Entities[0].EntityID != second.Entities[0].EntityID {
		t.Fatalf("re-registration changed IDs: first=%#v second=%#v", first, second)
	}

	database = reopenDatabase(t, database, path)
	var stored string
	if scanErr := database.QueryRowContext(
		ctx, "SELECT support_json FROM entities WHERE id = ?", second.Entities[0].EntityID,
	).Scan(&stored); scanErr != nil {
		t.Fatal(scanErr)
	}
	if stored != `{"state":{"mode":"second"},"operations":{"set":{}}}` {
		t.Fatalf("stored support = %s", stored)
	}
}

func TestConcurrentRegistrationReturnsOneBinding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{},
	)
	const attempts = 8
	var results [attempts]struct {
		binding devices.Binding
		err     error
	}
	start := make(chan struct{})
	var ready, workers sync.WaitGroup
	ready.Add(attempts)
	for i := range results {
		workers.Go(func() {
			ready.Done()
			<-start
			results[i].binding, results[i].err = service.Register(
				ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), multiEntityRegistration(),
			)
		})
	}
	ready.Wait()
	close(start)
	workers.Wait()

	first := results[0].binding
	for i, result := range results {
		if result.err != nil {
			t.Fatalf("registration %d: %v", i, result.err)
		}
		binding := result.binding
		if binding.DeviceID != first.DeviceID || len(binding.Entities) != 2 ||
			binding.Entities[0].EntityID != first.Entities[0].EntityID ||
			binding.Entities[1].EntityID != first.Entities[1].EntityID {
			t.Fatalf("concurrent registration changed IDs: first=%#v got=%#v", first, binding)
		}
	}
	assertCounts(t, database, 1, 2)
}

func TestRegistrationRejectionsAreAtomic(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{},
	)
	original := validDomainRegistration()
	if _, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), original,
	); err != nil {
		t.Fatal(err)
	}

	typeChange := validDomainRegistration()
	typeChange.Device.Name = "must roll back"
	typeChange.Entities[0].TypeID = "example.changed/v1"
	_, err := service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), typeChange,
	)
	assertRegistrationRejection(t, err, devices.RegistrationInvalidDescriptor)

	// Inject a catalog-known alternate type so the repository, rather than catalog
	// validation, owns and atomically rejects the immutable type change.
	powerDefinition := changedTypePowerDefinition(t, devices.EntityTypePowerV1)
	alternateDefinition := changedTypePowerDefinition(t, "example.changed/v1")
	alternateCatalog, err := devices.NewTypeCatalog(
		[]devices.EntityTypeDefinition{powerDefinition, alternateDefinition},
	)
	if err != nil {
		t.Fatal(err)
	}
	service = newTestService(
		NewDeviceRepository(
			database,
			alternateCatalog,
			devices.DiscardCommandCompleted,
		),
		nil,
		alternateCatalog,
		devices.Dependencies{},
	)
	_, err = service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), typeChange,
	)
	assertRegistrationRejection(t, err, devices.RegistrationImmutableTypeChange)
	assertCounts(t, database, 1, 1)
	var deviceName string
	if scanErr := database.QueryRowContext(ctx, "SELECT name FROM devices").Scan(&deviceName); scanErr != nil {
		t.Fatal(scanErr)
	}
	if deviceName != original.Device.Name {
		t.Fatalf("failed type change partially updated device name to %q", deviceName)
	}

	conflict := validDomainRegistration()
	conflict.BindingKey = "other-light"
	otherExternalID := "other-device"
	conflict.Device.ExternalID = &otherExternalID
	_, err = service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), conflict,
	)
	assertRegistrationRejection(t, err, devices.RegistrationIdentityConflict)
	assertCounts(t, database, 1, 1)

	invalid := validDomainRegistration()
	invalid.Entities[0].Support = devices.EntitySupport(`{"state":{"unexpected":true},"operations":{"set":{}}}`)
	_, err = service.Register(
		ctx, "zigbee2mqtt", testAdapterRuntime("zigbee2mqtt"), invalid,
	)
	assertRegistrationRejection(t, err, devices.RegistrationInvalidDescriptor)
	assertCounts(t, database, 1, 1)
}

func TestRegistrationInitialEnablementAndRetryPreservesCurrentValue(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{Now: func() time.Time { return now }},
	)

	registration := validDomainRegistration()
	initiallyEnabled := false
	registration.Entities[0].InitiallyEnabled = &initiallyEnabled
	binding, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	if binding.Entities[0].Enabled {
		t.Fatalf("initial binding = %#v", binding.Entities[0])
	}
	view, err := service.GetEntity(ctx, binding.Entities[0].EntityID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Entity.Enabled {
		t.Fatalf("initial Entity = %#v", view.Entity)
	}

	now = now.Add(time.Minute)
	if _, enablementErr := service.PatchEntity(
		ctx,
		view.Entity.ID,
		devices.EntityPatch{Enabled: new(true)},
	); enablementErr != nil {
		t.Fatal(enablementErr)
	}
	now = now.Add(time.Minute)
	retried, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	if !retried.Entities[0].Enabled || retried.Entities[0].EntityID != binding.Entities[0].EntityID {
		t.Fatalf("retried binding = %#v", retried.Entities[0])
	}
	view, err = service.GetEntity(ctx, binding.Entities[0].EntityID)
	if err != nil || !view.Entity.Enabled || view.Entity.ID != binding.Entities[0].EntityID {
		t.Fatalf("persisted Entity after retry = %#v, %v", view.Entity, err)
	}
}

func TestSetEntityEnabledIsIdempotentAndOwnerScoped(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{Now: func() time.Time { return now }},
	)
	binding := registerSimulatorLight(t, service)
	entityID := binding.Entities[0].EntityID

	var registeredAt string
	if scanErr := database.QueryRowContext(ctx, "SELECT updated_at FROM entities WHERE id = ?", entityID).
		Scan(&registeredAt); scanErr != nil {
		t.Fatal(scanErr)
	}
	now = now.Add(time.Minute)
	confirmed, err := service.SetOwnedEntityEnabled(ctx, "simulator", testRuntimeID, entityID, false)
	if err != nil || confirmed {
		t.Fatalf("owner disable = %t, %v", confirmed, err)
	}
	var disabledAt string
	if scanErr := database.QueryRowContext(ctx, "SELECT updated_at FROM entities WHERE id = ?", entityID).
		Scan(&disabledAt); scanErr != nil {
		t.Fatal(scanErr)
	}
	if disabledAt == registeredAt {
		t.Fatal("changed enablement did not update updated_at")
	}

	now = now.Add(time.Minute)
	view, err := service.PatchEntity(ctx, entityID, devices.EntityPatch{Enabled: new(false)})
	if err != nil || view.Entity.Enabled {
		t.Fatalf("management no-op = %#v, %v", view, err)
	}
	var afterNoop string
	if scanErr := database.QueryRowContext(ctx, "SELECT updated_at FROM entities WHERE id = ?", entityID).
		Scan(&afterNoop); scanErr != nil {
		t.Fatal(scanErr)
	}
	if afterNoop != disabledAt {
		t.Fatalf("no-op updated_at = %q, want %q", afterNoop, disabledAt)
	}
	if _, enableErr := service.SetOwnedEntityEnabled(
		ctx,
		"zigbee2mqtt",
		testAdapterRuntime("zigbee2mqtt"),
		entityID,
		true,
	); !errors.Is(
		enableErr,
		devices.ErrEntityWrongAdapter,
	) {
		t.Fatalf("wrong owner error = %v", enableErr)
	}
	var enabled bool
	var afterRejection string
	if scanErr := database.QueryRowContext(ctx, "SELECT enabled, updated_at FROM entities WHERE id = ?", entityID).
		Scan(&enabled, &afterRejection); scanErr != nil {
		t.Fatal(scanErr)
	}
	if enabled || afterRejection != disabledAt {
		t.Fatalf("after rejection: enabled=%t updated_at=%q, want false, %q", enabled, afterRejection, disabledAt)
	}
	unknown, entityIDErr := devices.NewEntityID()
	if entityIDErr != nil {
		t.Fatal(entityIDErr)
	}
	if _, enablementErr := service.PatchEntity(ctx, unknown, devices.EntityPatch{Enabled: new(true)}); !errors.Is(
		enablementErr, devices.ErrEntityNotFound,
	) {
		t.Fatalf("unknown Entity error = %v", enablementErr)
	}
}

func TestRegistrationAndEnablementFenceStaleRuntimeBeforeWriting(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	repository := NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	now := time.Date(2026, 8, 20, 0, 0, 1, 0, time.UTC)
	service := newTestService(repository, nil, catalog, devices.Dependencies{Now: func() time.Time { return now }})
	registration := validDomainRegistration()
	binding, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	if releaseErr := adapterRepository(repository).ReleaseAdapterRuntime(ctx, adapters.ReleaseRuntimeWrite{
		AdapterID: "simulator", RuntimeID: testRuntimeID, ReleasedAt: now.Add(time.Second),
	}); releaseErr != nil {
		t.Fatal(releaseErr)
	}
	applyPendingAdapterHealth(t, repository)
	if claimErr := adapterRepository(repository).ClaimAdapterRuntime(
		ctx,
		testClaimWrite(testSecondRuntime, now.Add(2*time.Second)),
	); claimErr != nil {
		t.Fatal(claimErr)
	}
	applyPendingAdapterHealth(t, repository)

	beforeDevice := registrationTableSnapshot(t, database, "devices")
	beforeEntity := registrationTableSnapshot(t, database, "entities")
	registration.Device.Name = "must not be stored"
	registration.Entities[0].Name = "must not be stored"
	now = now.Add(3 * time.Second)
	if _, registerErr := service.Register(
		ctx, "simulator", testRuntimeID, registration,
	); !errors.Is(registerErr, adapters.ErrRuntimeFenced) {
		t.Fatalf("stale registration error = %v", registerErr)
	}
	if _, registerErr := repository.RegisterBinding(ctx, devices.RegisterBindingParams{
		AdapterID: "simulator", RuntimeID: testRuntimeID, BindingKey: registration.BindingKey,
		DeviceID: binding.DeviceID, Device: registration.Device, UpdatedAt: now,
		Entities: []devices.RegisterEntityParams{{
			EntityID: binding.Entities[0].EntityID, Entity: registration.Entities[0],
		}},
	}); !errors.Is(registerErr, adapters.ErrRuntimeFenced) {
		t.Fatalf("stale repository registration error = %v", registerErr)
	}
	if after := registrationTableSnapshot(t, database, "devices"); after != beforeDevice {
		t.Fatalf("stale registration changed Device: before=%s after=%s", beforeDevice, after)
	}
	if after := registrationTableSnapshot(t, database, "entities"); after != beforeEntity {
		t.Fatalf("stale registration changed Entity: before=%s after=%s", beforeEntity, after)
	}
	if _, enableErr := service.SetOwnedEntityEnabled(
		ctx, "simulator", testRuntimeID, binding.Entities[0].EntityID, false,
	); !errors.Is(enableErr, adapters.ErrRuntimeFenced) {
		t.Fatalf("stale enablement error = %v", enableErr)
	}
	view, err := service.GetEntity(ctx, binding.Entities[0].EntityID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Entity.Name != "Power" || !view.Entity.Enabled {
		t.Fatalf("Entity changed after stale writes: %#v", view.Entity)
	}

	registration.Device.Name = "Replacement runtime light"
	registration.Entities[0].Name = "Replacement power"
	if _, registerErr := service.Register(
		ctx, "simulator", testSecondRuntime, registration,
	); registerErr != nil {
		t.Fatal(registerErr)
	}
	confirmed, enableErr := service.SetOwnedEntityEnabled(
		ctx, "simulator", testSecondRuntime, binding.Entities[0].EntityID, false,
	)
	if enableErr != nil || confirmed {
		t.Fatalf("replacement enablement = %t, %v", confirmed, enableErr)
	}
	view, err = service.GetEntity(ctx, binding.Entities[0].EntityID)
	if err != nil {
		t.Fatal(err)
	}
	if view.Entity.Name != "Replacement power" || view.Entity.Enabled {
		t.Fatalf("replacement writes = %#v", view.Entity)
	}
}

func TestCreateCommandDurablyClassifiesDisabledEntity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository, service, entityID := newRegisteredLight(t, database)
	if _, enablementErr := service.PatchEntity(
		ctx,
		entityID,
		devices.EntityPatch{Enabled: new(false)},
	); enablementErr != nil {
		t.Fatal(enablementErr)
	}
	requestedAt := time.Date(2026, 8, 26, 12, 0, 0, 123, time.UTC)
	candidate := newCommandRecord(t, entityID, requestedAt)
	created, err := repository.CreateCommand(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != devices.CommandStatusEntityDisabled || created.AcceptedAt != nil ||
		created.CompletedAt == nil || !created.CompletedAt.Equal(requestedAt) ||
		created.OutcomeObservationID != nil || created.FailureCode == nil ||
		*created.FailureCode != devices.CommandFailureEntityDisabled {
		t.Fatalf("created Command = %#v", created)
	}
	stored, err := repository.GetCommand(ctx, candidate.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != created.Status || stored.CompletedAt == nil || !stored.CompletedAt.Equal(requestedAt) ||
		stored.FailureCode == nil || *stored.FailureCode != devices.CommandFailureEntityDisabled ||
		string(stored.Parameters) != string(candidate.Parameters) || stored.AdapterID != candidate.AdapterID {
		t.Fatalf("stored Command = %#v", stored)
	}
}

func TestCreateCommandDispatchesWhenHealthyEntityIsReportedUnavailable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository, _, entityID := newRegisteredLight(t, database)
	healthyAt := time.Date(2026, 8, 20, 0, 0, 1, 0, time.UTC)
	if _, heartbeatErr := adapterRepository(repository).RecordAdapterHeartbeat(ctx, adapters.HeartbeatWrite{
		AdapterID: "simulator", RuntimeID: testRuntimeID, ExternalStatus: adapters.AdapterHealthHealthy,
		SourceObservedAt: healthyAt, ReceivedAt: healthyAt,
		LeaseExpiresAt: healthyAt.Add(testAdapterLeaseDuration),
	}); heartbeatErr != nil {
		t.Fatal(heartbeatErr)
	}
	applyPendingAdapterHealth(t, repository)
	if _, reportErr := repository.ReportEntityAvailability(ctx, testAvailabilityWrite(t, devices.AvailabilityBatchWrite{
		AdapterID: "simulator", RuntimeID: testRuntimeID,
		Reports: []devices.EntityAvailabilityReport{{
			EntityID: entityID, Status: devices.EntityAvailabilityUnavailable,
			SourceObservedAt: healthyAt,
			Reason:           &devices.HealthReason{Code: "adapter.hearth-simulator.entity_unavailable"},
		}},
		ReportedAt: healthyAt,
	})); reportErr != nil {
		t.Fatal(reportErr)
	}

	candidate := newCommandRecord(t, entityID, healthyAt.Add(time.Second))
	created, err := repository.CreateCommand(ctx, candidate)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != devices.CommandStatusRequested || created.RuntimeID == nil ||
		*created.RuntimeID != testRuntimeID || created.CompletedAt != nil || created.FailureCode != nil {
		t.Fatalf("Command for unavailable Entity = %#v", created)
	}
}

func TestCommandCreationAndEnablementFollowCommitOrder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository, service, entityID := newRegisteredLight(t, database)
	requestedAt := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	claimTestAdapterRuntime(t, repository, requestedAt)

	commandFirst := newCommandRecord(t, entityID, requestedAt)
	created, err := repository.CreateCommand(ctx, commandFirst)
	if err != nil || created.Status != devices.CommandStatusRequested {
		t.Fatalf("Command-first creation = %#v, %v", created, err)
	}
	if _, enablementErr := service.PatchEntity(
		ctx,
		entityID,
		devices.EntityPatch{Enabled: new(false)},
	); enablementErr != nil {
		t.Fatal(enablementErr)
	}
	stored, err := repository.GetCommand(ctx, commandFirst.ID)
	if err != nil || stored.Status != devices.CommandStatusRequested {
		t.Fatalf("Command after later disable = %#v, %v", stored, err)
	}

	disableFirst := newCommandRecord(t, entityID, requestedAt.Add(time.Second))
	created, err = repository.CreateCommand(ctx, disableFirst)
	if err != nil || created.Status != devices.CommandStatusEntityDisabled {
		t.Fatalf("disable-first creation = %#v, %v", created, err)
	}
}

func TestCommandRuntimeIsNotRetargetedAfterTakeover(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository, _, entityID := newRegisteredLight(t, database)
	claimedAt := time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)
	first := newCommandRecord(t, entityID, claimedAt.Add(time.Second))
	first, err := repository.CreateCommand(ctx, first)
	if err != nil || first.RuntimeID == nil || *first.RuntimeID != testRuntimeID {
		t.Fatalf("first runtime Command = %#v, %v", first, err)
	}
	if releaseErr := adapterRepository(repository).ReleaseAdapterRuntime(ctx, adapters.ReleaseRuntimeWrite{
		AdapterID: "simulator", RuntimeID: testRuntimeID, ReleasedAt: claimedAt.Add(2 * time.Second),
	}); releaseErr != nil {
		t.Fatal(releaseErr)
	}
	applyPendingAdapterHealth(t, repository)
	if claimErr := adapterRepository(repository).ClaimAdapterRuntime(
		ctx,
		testClaimWrite(testSecondRuntime, claimedAt.Add(3*time.Second)),
	); claimErr != nil {
		t.Fatal(claimErr)
	}
	applyPendingAdapterHealth(t, repository)
	second := newCommandRecord(t, entityID, claimedAt.Add(4*time.Second))
	second, err = repository.CreateCommand(ctx, second)
	if err != nil || second.RuntimeID == nil || *second.RuntimeID != testSecondRuntime {
		t.Fatalf("replacement runtime Command = %#v, %v", second, err)
	}
	storedFirst, err := repository.GetCommand(ctx, first.ID)
	if err != nil || storedFirst.RuntimeID == nil || *storedFirst.RuntimeID != testRuntimeID {
		t.Fatalf("stored first Command = %#v, %v", storedFirst, err)
	}
}

//nolint:gocognit,gocyclo,cyclop // The command transition matrix is clearer as one persistence test.
func TestCommandLedgerTransitionsAreMonotonicAndIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository, _, entityID := newRegisteredLight(t, database)
	requestedAt := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	claimTestAdapterRuntime(t, repository, requestedAt)
	command := newCommandRecord(t, entityID, requestedAt)
	if _, err := repository.CreateCommand(ctx, command); err != nil {
		t.Fatal(err)
	}
	acceptedAt := requestedAt.Add(time.Second)
	if err := repository.MarkCommandAccepted(ctx, command.ID, acceptedAt); err != nil {
		t.Fatal(err)
	}
	if err := repository.MarkCommandAccepted(ctx, command.ID, acceptedAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	stored, lookupErr := repository.GetCommand(ctx, command.ID)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if stored.Status != devices.CommandStatusAccepted || stored.AcceptedAt == nil ||
		!stored.AcceptedAt.Equal(acceptedAt) {
		t.Fatalf("accepted command = %#v", stored)
	}
	completedAt := requestedAt.Add(2 * time.Second)
	completion := devices.CommandCompletion{
		ID: command.ID, Status: devices.CommandStatusRejected, CompletedAt: completedAt,
		FailureCode: devices.CommandFailureUpstreamRejected,
	}
	if err := repository.CompleteCommand(ctx, completion); err != nil {
		t.Fatal(err)
	}
	if err := repository.CompleteCommand(ctx, completion); err != nil {
		t.Fatalf("repeat completion: %v", err)
	}
	if err := repository.MarkCommandAccepted(ctx, command.ID, completedAt); !errors.Is(
		err, devices.ErrCommandTerminal,
	) {
		t.Fatalf("accept terminal command error = %v", err)
	}
	conflicting := completion
	conflicting.Status = devices.CommandStatusOutcomeTimeout
	conflicting.FailureCode = devices.CommandFailureOutcomeTimeout
	if err := repository.CompleteCommand(ctx, conflicting); !errors.Is(err, devices.ErrCommandTerminal) {
		t.Fatalf("conflicting completion error = %v", err)
	}

	satisfied := newCommandRecord(t, entityID, requestedAt.Add(30*time.Second))
	if _, err := repository.CreateCommand(ctx, satisfied); err != nil {
		t.Fatal(err)
	}
	observationID, observationIDErr := devices.NewObservationID()
	if observationIDErr != nil {
		t.Fatal(observationIDErr)
	}
	satisfiedAt := satisfied.RequestedAt.Add(time.Second)
	if _, err := database.ExecContext(ctx, `
		UPDATE commands
		SET status = 'satisfied', completed_at = ?, outcome_observation_id = ?
		WHERE id = ?`, formatTime(satisfiedAt), observationID, satisfied.ID); err != nil {
		t.Fatal(err)
	}
	if err := repository.MarkCommandAccepted(ctx, satisfied.ID, satisfiedAt.Add(time.Second)); err != nil {
		t.Fatalf("accept after linked outcome: %v", err)
	}
	storedSatisfied, lookupErr := repository.GetCommand(ctx, satisfied.ID)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if storedSatisfied.Status != devices.CommandStatusSatisfied || storedSatisfied.AcceptedAt == nil {
		t.Fatalf("acceptance regressed satisfied command: %#v", storedSatisfied)
	}

	requested := newCommandRecord(t, entityID, requestedAt.Add(time.Minute))
	accepted := newCommandRecord(t, entityID, requestedAt.Add(2*time.Minute))
	if _, err := repository.CreateCommand(ctx, requested); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.CreateCommand(ctx, accepted); err != nil {
		t.Fatal(err)
	}
	if err := repository.MarkCommandAccepted(ctx, accepted.ID, accepted.RequestedAt.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	restartedAt := requestedAt.Add(3 * time.Minute)
	if err := repository.CompleteCommand(ctx, devices.CommandCompletion{
		ID: requested.ID, Status: devices.CommandStatusInterrupted, CompletedAt: restartedAt,
		FailureCode: devices.CommandFailureCoreRestarted,
	}); err == nil {
		t.Fatal("per-command interruption unexpectedly accepted")
	}
	stillRequested, lookupErr := repository.GetCommand(ctx, requested.ID)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if stillRequested.Status != devices.CommandStatusRequested {
		t.Fatalf("rejected per-command interruption changed status to %q", stillRequested.Status)
	}
	if err := repository.InterruptActiveCommands(ctx, restartedAt); err != nil {
		t.Fatal(err)
	}
	if err := repository.InterruptActiveCommands(ctx, restartedAt.Add(time.Second)); err != nil {
		t.Fatalf("repeat interruption: %v", err)
	}
	for _, id := range []devices.CommandID{requested.ID, accepted.ID} {
		interrupted, interruptedErr := repository.GetCommand(ctx, id)
		if interruptedErr != nil {
			t.Fatal(interruptedErr)
		}
		if interrupted.Status != devices.CommandStatusInterrupted || interrupted.FailureCode == nil ||
			*interrupted.FailureCode != devices.CommandFailureCoreRestarted || interrupted.CompletedAt == nil ||
			!interrupted.CompletedAt.Equal(restartedAt) {
			t.Fatalf("interrupted command = %#v", interrupted)
		}
	}
}

func TestDispatchedCommandPersistsWithoutFailureCodeOrObservation(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository, _, entityID := newRegisteredLight(t, database)
	requestedAt := time.Date(2026, 8, 20, 12, 0, 0, 0, time.UTC)
	claimTestAdapterRuntime(t, repository, requestedAt)
	command := newCommandRecord(t, entityID, requestedAt)
	if _, err := repository.CreateCommand(ctx, command); err != nil {
		t.Fatal(err)
	}
	completedAt := requestedAt.Add(2 * time.Second)
	if err := repository.CompleteCommand(ctx, devices.CommandCompletion{
		ID: command.ID, Status: devices.CommandStatusDispatched, CompletedAt: time.Time{},
	}); err == nil {
		t.Fatal("dispatched completion without completed_at unexpectedly accepted")
	}
	if err := repository.CompleteCommand(ctx, devices.CommandCompletion{
		ID: command.ID, Status: devices.CommandStatusDispatched, CompletedAt: completedAt,
		FailureCode: devices.CommandFailureUpstreamRejected,
	}); err == nil {
		t.Fatal("dispatched completion with failure code unexpectedly accepted")
	}
	completion := devices.CommandCompletion{
		ID: command.ID, Status: devices.CommandStatusDispatched, CompletedAt: completedAt,
	}
	if err := repository.CompleteCommand(ctx, completion); err != nil {
		t.Fatal(err)
	}
	if err := repository.CompleteCommand(ctx, completion); err != nil {
		t.Fatalf("repeat dispatched completion: %v", err)
	}
	stored, lookupErr := repository.GetCommand(ctx, command.ID)
	if lookupErr != nil {
		t.Fatal(lookupErr)
	}
	if stored.Status != devices.CommandStatusDispatched || stored.CompletedAt == nil ||
		!stored.CompletedAt.Equal(completedAt) || stored.FailureCode != nil ||
		stored.OutcomeObservationID != nil {
		t.Fatalf("dispatched command = %#v", stored)
	}
	var failureCode any
	var outcomeObservationID any
	if err := database.QueryRowContext(
		ctx, `SELECT failure_code, outcome_observation_id FROM commands WHERE id = ?`, command.ID,
	).Scan(&failureCode, &outcomeObservationID); err != nil {
		t.Fatal(err)
	}
	if failureCode != nil || outcomeObservationID != nil {
		t.Fatalf("dispatched row failure_code = %v, outcome_observation_id = %v", failureCode, outcomeObservationID)
	}
	conflicting := completion
	conflicting.Status = devices.CommandStatusOutcomeTimeout
	conflicting.FailureCode = devices.CommandFailureOutcomeTimeout
	if err := repository.CompleteCommand(ctx, conflicting); !errors.Is(err, devices.ErrCommandTerminal) {
		t.Fatalf("conflicting dispatched completion error = %v", err)
	}
}

func TestCommandStatusFailureCodeCheckRejectsNullAndMismatch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openMigratedDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	if _, err := database.ExecContext(ctx, `INSERT INTO devices (id, kind, name, created_at, updated_at)
		VALUES ('dev_check', 'light', 'Check light', '2026-08-20T12:00:00Z', '2026-08-20T12:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT INTO entities
		(id, device_id, name, type_id, support_json, created_at, updated_at, enabled)
		VALUES ('ent_check', 'dev_check', 'Check', 'hearth.power/v1', '{}',
		'2026-08-20T12:00:00Z', '2026-08-20T12:00:00Z', 1)`); err != nil {
		t.Fatal(err)
	}
	insert := func(id, status string, failureCode any, outcomeObservationID any) error {
		_, err := database.ExecContext(ctx, `INSERT INTO commands
			(id, entity_id, adapter_id, runtime_id, operation, parameters_json, correlation_id,
			status, requested_at, deadline_at, accepted_at, completed_at,
			outcome_observation_id, failure_code)
			VALUES (?, 'ent_check', 'simulator', NULL, 'set', '{}', 'cor_check',
			?, '2026-08-20T12:00:00Z', '2026-08-20T12:00:10Z', '2026-08-20T12:00:01Z',
			'2026-08-20T12:00:02Z', ?, ?)`, id, status, outcomeObservationID, failureCode)
		return err
	}
	tests := []struct {
		name      string
		status    string
		code      any
		outcome   any
		wantError bool
	}{
		{"dispatched with NULLs", "dispatched", nil, nil, false},
		{"satisfied with NULL failure", "satisfied", nil, "obs_01890f47-7a6b-7c4d-8e9f-0123456789ab", false},
		{"rejected with NULL failure", "rejected", nil, nil, true},
		{"failure status with NULL failure", "outcome_timeout", nil, nil, true},
		{"rejected with mismatched failure", "rejected", "outcome_timeout", nil, true},
		{"dispatched with failure code", "dispatched", "upstream_rejected", nil, true},
	}
	for index, test := range tests {
		if err := insert(fmt.Sprintf("cmd_check_%d", index), test.status, test.code, test.outcome); test.wantError {
			if err == nil {
				t.Fatalf("%s: invalid command row unexpectedly accepted", test.name)
			}
		} else if err != nil {
			t.Fatalf("%s: %v", test.name, err)
		}
	}
}

func openMigratedDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	// Fresh paths start as a file copy of the shared dbtest template instead
	// of replaying the migration history; reopened paths get a cheap
	// version check inside dbtest.
	return dbtest.OpenMigrated(t, path)
}

func reopenDatabase(t *testing.T, database *sql.DB, path string) *sql.DB {
	t.Helper()
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	return openMigratedDatabase(t, path)
}

func openRegistrationDatabase(t *testing.T, path string) *sql.DB {
	t.Helper()
	database := openMigratedDatabase(t, path)
	claimRegistrationAdapters(t, database)
	return database
}

func claimRegistrationAdapters(t *testing.T, database *sql.DB) {
	t.Helper()
	repository := NewDeviceRepository(database, nil, devices.DiscardCommandCompleted)
	claimedAt := time.Date(2026, 8, 20, 0, 0, 0, 0, time.UTC)
	for _, adapterID := range []string{"zigbee2mqtt", "simulator"} {
		if err := adapterRepository(repository).ClaimAdapterRuntime(
			context.Background(),
			testAdapterClaim(adapterID, claimedAt),
		); err != nil {
			t.Fatal(err)
		}
		applyPendingAdapterHealth(t, repository)
	}
}

func testAdapterClaim(adapterID string, claimedAt time.Time) adapters.ClaimRuntimeWrite {
	runtimeID := testAdapterRuntime(adapterID)
	softwareName := "hearth-simulator"
	if adapterID == "zigbee2mqtt" {
		softwareName = "hearth-adapter-zigbee2mqtt"
	}
	return adapters.ClaimRuntimeWrite{
		RuntimeID: runtimeID, AdapterID: adapterID,
		SoftwareName: softwareName, SoftwareVersion: "0.1.0",
		ClaimedAt: claimedAt, LeaseExpiresAt: claimedAt.Add(testAdapterLeaseDuration),
	}
}

func testAdapterRuntime(adapterID string) adapters.RuntimeID {
	if adapterID == "zigbee2mqtt" {
		return adapters.RuntimeID("run_01890f47-7a6b-7c4d-8e9f-0123456789ad")
	}
	return testRuntimeID
}

func firstLightCatalog(t *testing.T) *devices.TypeCatalog {
	t.Helper()
	catalog, err := devices.NewBuiltinTypeCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return catalog
}

func validDomainRegistration() devices.Registration {
	externalID := "ha-device"
	return devices.Registration{
		BindingKey: "office-light",
		Device: devices.DeviceDescriptor{
			ExternalID: &externalID, Name: "Office light", Kind: devices.DeviceKindLight,
		},
		Entities: []devices.EntityDescriptor{{
			Key: "power", ExternalID: "light.office", Name: "Power", TypeID: devices.EntityTypePowerV1,
			Support: devices.EntitySupport(`{"state":{},"operations":{"set":{}}}`),
		}},
	}
}

func multiEntityRegistration() devices.Registration {
	registration := validDomainRegistration()
	registration.Entities = append(registration.Entities, devices.EntityDescriptor{
		Key: "brightness", ExternalID: "light.office.brightness", Name: "Brightness",
		TypeID:  devices.EntityTypeBrightnessV1,
		Support: devices.EntitySupport(`{"state":{},"operations":{"set":{}}}`),
	})
	return registration
}

// registrationEntity builds one power Entity descriptor for a renamed or
// transferred adapter mapping.
func registrationEntity(key, externalID string) devices.EntityDescriptor {
	return devices.EntityDescriptor{
		Key: key, ExternalID: externalID, Name: "Power", TypeID: devices.EntityTypePowerV1,
		Support: devices.EntitySupport(`{"state":{},"operations":{"set":{}}}`),
	}
}

// compileTestCodec compiles one ad-hoc JSON schema into a typed codec so a test
// can define an Entity type that exists only in that test.
func compileTestCodec[T any](t *testing.T, name, schema string) *entitytypes.JSONCodec[T] {
	t.Helper()
	codec, err := entitytypes.CompileJSONCodec[T]("urn:test:"+name, json.RawMessage(schema), nil)
	if err != nil {
		t.Fatal(err)
	}
	return codec
}

// changedTypePowerDefinition rebuilds the built-in hearth.power/v1 Entity type
// under a caller-chosen ID. The generated devices helper that builds it is
// private to the domain package, so this reconstruction uses the exported
// powerv1 contract to give a test an alternate catalog entry that accepts the
// exact power/v1 support. That lets the repository, rather than catalog
// validation, own the immutable-type-change rejection.
func changedTypePowerDefinition(t *testing.T, id devices.EntityTypeID) devices.EntityTypeDefinition {
	t.Helper()
	codecs, err := contractpowerv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	set := devices.DefineOperation(
		devices.OperationNameSet,
		codecs.SetParameters,
		func(support contractpowerv1.Support) (contractpowerv1.SetSupport, bool) {
			return support.Operations.Set, true
		},
		contractpowerv1.ValidateSetParameters,
		contractpowerv1.SetDeadline,
		devices.OutcomeObserved,
		contractpowerv1.SetSatisfied,
	)
	definition, err := devices.DefineEntityType(
		id, codecs.State, codecs.Support,
		contractpowerv1.ValidateSupport, contractpowerv1.ValidateState, contractpowerv1.EqualState,
		set,
	)
	if err != nil {
		t.Fatal(err)
	}
	return definition
}

func assertRegistrationRejection(t *testing.T, err error, code devices.RegistrationRejectionCode) {
	t.Helper()
	var rejected *devices.RegistrationRejectedError
	if !errors.As(err, &rejected) || rejected.Code != code {
		t.Fatalf("registration error = %v, want rejection %q", err, code)
	}
}

//nolint:unparam // Call sites keep both expected table counts explicit.
func assertCounts(t *testing.T, database *sql.DB, wantDevices, wantEntities int) {
	t.Helper()
	for table, want := range map[string]int{"devices": wantDevices, "entities": wantEntities} {
		var got int
		if err := database.QueryRow("SELECT count(*) FROM " + table).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("%s count = %d, want %d", table, got, want)
		}
	}
}

func claimTestAdapterRuntime(t *testing.T, repository *DeviceRepository, claimedAt time.Time) {
	t.Helper()
	runtimeID := adapters.RuntimeID("run_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	err := adapterRepository(repository).ClaimAdapterRuntime(context.Background(), adapters.ClaimRuntimeWrite{
		RuntimeID: runtimeID,
		AdapterID: "simulator", SoftwareName: "hearth-simulator", SoftwareVersion: "0.1.0",
		ClaimedAt: claimedAt, LeaseExpiresAt: claimedAt.Add(15 * time.Second),
	})
	if err != nil {
		t.Fatal(err)
	}
	applyPendingAdapterHealth(t, repository)
}

func newCommandRecord(t *testing.T, entityID devices.EntityID, requestedAt time.Time) devices.CommandRecord {
	t.Helper()
	id, err := devices.NewCommandID()
	if err != nil {
		t.Fatal(err)
	}
	correlationID, err := devices.NewCorrelationID()
	if err != nil {
		t.Fatal(err)
	}
	return devices.CommandRecord{
		ID: id, EntityID: entityID, AdapterID: "simulator", OperationName: devices.OperationNameSet,
		Parameters: devices.CommandParameters(`{"value":true}`), CorrelationID: correlationID,
		Status: devices.CommandStatusRequested, RequestedAt: requestedAt, DeadlineAt: requestedAt.Add(10 * time.Second),
	}
}
