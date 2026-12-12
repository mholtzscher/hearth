//go:build integration

package sqlite //nolint:testpackage // Real persistence tests share registration fixtures.

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	platformdb "github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

//nolint:gocognit // Ordered lifecycle scenario protects persistence across registration and reopen.
func TestMetadataPersistsPinsAndResetsAcrossRegistrationAndReopen(
	t *testing.T,
) {
	t.Parallel()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "hearth.db")
	database := openRegistrationDatabase(t, path)
	catalog := firstLightCatalog(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	repository := NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	service := newTestService(repository, nil, catalog, devices.Dependencies{Now: func() time.Time { return now }})
	registration := validDomainRegistration()
	binding, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	id := binding.Entities[0].EntityID
	initial, err := repository.GetEntity(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	name := initial.Entity.Name
	deviceName := registration.Device.Name
	now = now.Add(time.Minute)
	if _, err = service.PatchDevice(
		ctx,
		binding.DeviceID,
		devices.DevicePatch{NameEdit: &devices.NameEdit{Override: &deviceName}},
	); err != nil {
		t.Fatal(err)
	}
	if _, err = service.PatchEntity(
		ctx,
		id,
		devices.EntityPatch{NameEdit: &devices.NameEdit{Override: &name}},
	); err != nil {
		t.Fatal(err)
	}
	assertEntityNameNoop(t, repository, id, name, now.Add(time.Minute), initial.Availability.Since)
	now = now.Add(time.Minute)
	registration.Device.Name = "New Adapter Device"
	registration.Entities[0].Name = "New Adapter Entity"
	if _, err = service.Register(ctx, "simulator", testRuntimeID, registration); err != nil {
		t.Fatal(err)
	}
	if err = database.Close(); err != nil {
		t.Fatal(err)
	}
	database = openMigratedDatabase(t, path)
	repository = NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	view, err := repository.GetEntity(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if view.Entity.Name != name || view.Entity.AdapterName != "New Adapter Entity" || view.Entity.NameOverride == nil ||
		*view.Entity.NameOverride != name {
		t.Fatalf("reopened Entity = %#v", view.Entity)
	}
	aggregate, err := repository.GetDevice(ctx, devices.GetDeviceParams{ID: binding.DeviceID, EntityLimit: 100})
	if err != nil {
		t.Fatal(err)
	}
	if aggregate.Device.Name != deviceName || aggregate.Device.AdapterName != "New Adapter Device" ||
		aggregate.Device.NameOverride == nil {
		t.Fatalf("reopened Device = %#v", aggregate.Device)
	}
	// Later accepted edits need no precondition, even when based on an old read.
	assertSuccessiveEntityNames(t, repository, id, now)
	now = now.Add(2 * time.Minute)
	view, err = repository.SetEntityEnabled(
		ctx,
		devices.SetEntityEnabledParams{EntityID: id, Enabled: false, UpdatedAt: now.Add(time.Minute)},
	)
	if err != nil || view.Entity.Name != "Later household edit" {
		t.Fatalf("enablement preserves override = %#v, %v", view, err)
	}
	if err = adapterRepository(repository).ReleaseAdapterRuntime(
		ctx,
		adapters.ReleaseRuntimeWrite{
			AdapterID:  "simulator",
			RuntimeID:  testRuntimeID,
			ReleasedAt: now.Add(time.Minute),
		},
	); err != nil {
		t.Fatal(err)
	}
	applyPendingAdapterHealth(t, repository)
	before := view
	offlineName := "Offline renamed Entity"
	view, err = repository.PatchEntity(
		ctx,
		devices.PatchEntityParams{
			EntityID:  id,
			UpdatedAt: now.Add(2 * time.Minute),
			Patch:     devices.EntityPatch{NameEdit: &devices.NameEdit{Override: &offlineName}},
		},
	)
	if err != nil || view.Entity.Enabled || view.Entity.Name != offlineName {
		t.Fatalf("offline disabled rename = %#v, %v", view, err)
	}
	view, err = repository.PatchEntity(
		ctx,
		devices.PatchEntityParams{
			EntityID:  id,
			UpdatedAt: now.Add(2 * time.Minute),
			Patch:     devices.EntityPatch{NameEdit: &devices.NameEdit{}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if view.Entity.Enabled || view.Entity.Name != "New Adapter Entity" || view.Entity.NameOverride != nil ||
		!reflect.DeepEqual(view.State, before.State) {
		t.Fatalf("offline disabled reset = %#v", view)
	}
	device, err := repository.PatchDevice(
		ctx,
		devices.PatchDeviceParams{
			DeviceID:  binding.DeviceID,
			UpdatedAt: now,
			Patch:     devices.DevicePatch{NameEdit: &devices.NameEdit{}},
		},
	)
	if err != nil || device.Name != "New Adapter Device" || device.NameOverride != nil {
		t.Fatalf("Device reset = %#v, %v", device, err)
	}
}

func assertSuccessiveEntityNames(t *testing.T, repository *DeviceRepository, id devices.EntityID, now time.Time) {
	t.Helper()
	for _, text := range []string{"First household edit", "Later household edit"} {
		now = now.Add(time.Minute)
		view, err := repository.PatchEntity(
			context.Background(),
			devices.PatchEntityParams{
				EntityID:  id,
				UpdatedAt: now,
				Patch:     devices.EntityPatch{NameEdit: &devices.NameEdit{Override: &text}},
			},
		)
		if err != nil || view.Entity.Name != text {
			t.Fatalf("successive edit = %#v, %v", view, err)
		}
	}
}

func assertEntityNameNoop(
	t *testing.T,
	repository *DeviceRepository,
	id devices.EntityID,
	name string,
	now, registeredAt time.Time,
) {
	t.Helper()
	var pinnedAt string
	if err := repository.database.QueryRow("SELECT updated_at FROM entities WHERE id = ?", id).
		Scan(&pinnedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.PatchEntity(
		context.Background(),
		devices.PatchEntityParams{
			EntityID:  id,
			UpdatedAt: now,
			Patch:     devices.EntityPatch{NameEdit: &devices.NameEdit{Override: &name}},
		},
	); err != nil {
		t.Fatal(err)
	}
	var noopAt string
	if err := repository.database.QueryRow("SELECT updated_at FROM entities WHERE id = ?", id).
		Scan(&noopAt); err != nil {
		t.Fatal(err)
	}
	if pinnedAt == formatTime(registeredAt) || noopAt != pinnedAt {
		t.Fatalf("pin/noop timestamps = %q, %q", pinnedAt, noopAt)
	}
}

func TestMixedMetadataRollbackAndNoDeviceFacts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	repository := NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	service := newTestService(repository, nil, catalog, devices.Dependencies{Now: func() time.Time { return now }})
	binding := registerSimulatorLight(t, service)
	id := binding.Entities[0].EntityID
	automationRepository := automationssqlite.NewAutomationRepository(
		database,
		automations.Dependencies{},
		automations.DiscardRunCompleted,
	)
	automation, err := automationRepository.CreateAutomation(ctx, automations.Definition{
		Name:    "Keep canonical references",
		Enabled: true,
		Triggers: []automations.Trigger{
			{ID: "power_changed", Body: automations.ObservationTrigger{
				EntityID:     id,
				Dispositions: []devices.ObservationDisposition{devices.DispositionApplied},
			}},
		},
		Steps: []automations.Step{
			{
				ID: "power_on",
				Body: automations.CommandStep{
					EntityID:      id,
					OperationName: devices.OperationNameSet,
					Parameters: automations.ValueBinding{
						Body: automations.LiteralValue{Value: []byte(`{"value":true}`)},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.ProjectObservation(
		ctx,
		"simulator",
		testRuntimeID,
		newObservation(t, id, `true`, now),
		now,
	); err != nil {
		t.Fatal(err)
	}
	initialFacts, err := repository.ListPendingDeviceFacts(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	before, err := repository.GetEntity(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var beforeAt string
	if err = database.QueryRow("SELECT updated_at FROM entities WHERE id = ?", id).Scan(&beforeAt); err != nil {
		t.Fatal(err)
	}
	disabled := false
	name := "Kitchen"
	patch := devices.EntityPatch{Enabled: &disabled, NameEdit: &devices.NameEdit{Override: &name}}
	if _, err = database.Exec(
		`CREATE TABLE failed_metadata_commit (device_id TEXT REFERENCES devices(id) DEFERRABLE INITIALLY DEFERRED)`,
	); err != nil {
		t.Fatal(err)
	}
	for _, trigger := range []string{
		`CREATE TRIGGER reject_name BEFORE UPDATE OF name_override ON entities BEGIN SELECT RAISE(ABORT, 'name write failed'); END`,
		`CREATE TRIGGER reject_name AFTER UPDATE OF name_override ON entities BEGIN INSERT INTO failed_metadata_commit VALUES ('missing-device'); END`,
	} {
		assertMixedMetadataFailure(t, repository, service, id, patch, trigger, before, beforeAt)
	}
	after, err := service.PatchEntity(ctx, id, patch)
	if err != nil || after.Entity.Enabled || after.Entity.Name != name {
		t.Fatalf("mixed patch = %#v, %v", after, err)
	}
	if !reflect.DeepEqual(before.State, after.State) || !reflect.DeepEqual(before.Availability, after.Availability) ||
		before.Entity.ID != after.Entity.ID ||
		before.Entity.DeviceID != after.Entity.DeviceID {
		t.Fatal("metadata patch changed State, availability or identity")
	}
	commands, err := repository.ListCommands(ctx, devices.ListCommandsParams{Limit: 100})
	if err != nil || len(commands.Items) != 0 {
		t.Fatalf("Commands = %#v, %v", commands, err)
	}
	facts, err := repository.ListPendingDeviceFacts(ctx, 100)
	if err != nil || !reflect.DeepEqual(facts, initialFacts) {
		t.Fatalf("Device Facts = %#v, %v", facts, err)
	}
	afterAutomation, err := automationRepository.GetAutomation(ctx, automation.ID)
	if err != nil || !reflect.DeepEqual(automation, afterAutomation) {
		t.Fatalf("metadata patch changed Automation references = %#v, %v", afterAutomation, err)
	}
}

func assertMixedMetadataFailure(
	t *testing.T,
	repository *DeviceRepository,
	service *devices.Service,
	id devices.EntityID,
	patch devices.EntityPatch,
	trigger string,
	before devices.EntityWithState,
	beforeAt string,
) {
	t.Helper()
	if _, err := repository.database.Exec(trigger); err != nil {
		t.Fatal(err)
	}
	if _, err := service.PatchEntity(context.Background(), id, patch); err == nil {
		t.Fatal("mixed patch unexpectedly succeeded")
	}
	after, err := repository.GetEntity(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var afterAt string
	if err = repository.database.QueryRow("SELECT updated_at FROM entities WHERE id = ?", id).
		Scan(&afterAt); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, after) || beforeAt != afterAt {
		t.Fatalf("failed mixed patch changed metadata: %#v", after)
	}
	if _, err = repository.database.Exec("DROP TRIGGER reject_name"); err != nil {
		t.Fatal(err)
	}
}

func TestDirectMetadataBoundaryNormalizesAndRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	repository := NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	service := newTestService(repository, nil, catalog, devices.Dependencies{Now: func() time.Time { return now }})
	binding := registerSimulatorLight(t, service)
	id := binding.Entities[0].EntityID
	for _, test := range []struct {
		value, want string
		invalid     bool
	}{
		{"\u2003 Kitchen  ceiling \u2003", "Kitchen  ceiling", false},
		{strings.Repeat("界", 128), strings.Repeat("界", 128), false},
		{strings.Repeat("界", 129), "", true},
		{"   ", "", true}, {"\tKitchen", "", true}, {"Kitchen\u007f", "", true}, {string([]byte{0xff}), "", true},
	} {
		before, readErr := repository.GetEntity(ctx, id)
		if readErr != nil {
			t.Fatal(readErr)
		}
		view, patchErr := repository.PatchEntity(
			ctx,
			devices.PatchEntityParams{
				EntityID:  id,
				UpdatedAt: now,
				Patch:     devices.EntityPatch{NameEdit: &devices.NameEdit{Override: &test.value}},
			},
		)
		if test.invalid {
			if !errors.Is(patchErr, devices.ErrInvalidMetadataPatch) {
				t.Fatalf("invalid %q: %v", test.value, patchErr)
			}
			after, afterErr := repository.GetEntity(ctx, id)
			if afterErr != nil || !reflect.DeepEqual(before, after) {
				t.Fatal("invalid name mutated Entity")
			}
		} else if patchErr != nil || view.Entity.Name != test.want {
			t.Fatalf("name %q = %#v, %v", test.value, view, patchErr)
		}
	}
	if _, err := repository.PatchEntity(
		ctx,
		devices.PatchEntityParams{EntityID: id, UpdatedAt: now},
	); !errors.Is(
		err,
		devices.ErrInvalidMetadataPatch,
	) {
		t.Fatalf("empty patch = %v", err)
	}
}

func TestNameOverrideMigrationDownUpPreservesAdapterMetadata(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	source := filepath.Join(t.TempDir(), "source.db")
	database := openMigratedDatabase(t, source)
	catalog := firstLightCatalog(t)
	now := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	repository := NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	if err := adapterRepository(repository).ClaimAdapterRuntime(ctx, testAdapterClaim("simulator", now)); err != nil {
		t.Fatal(err)
	}
	applyPendingAdapterHealth(t, repository)
	service := newTestService(repository, nil, catalog, devices.Dependencies{Now: func() time.Time { return now }})
	binding := registerSimulatorLight(t, service)
	id := binding.Entities[0].EntityID
	if _, err := service.ProjectObservation(
		ctx,
		"simulator",
		testRuntimeID,
		newObservation(t, id, `true`, now),
		now,
	); err != nil {
		t.Fatal(err)
	}
	before, err := repository.GetEntity(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	original, err := repository.GetDevice(ctx, devices.GetDeviceParams{ID: binding.DeviceID, EntityLimit: 100})
	if err != nil {
		t.Fatal(err)
	}
	upgraded := roundTripNameOverrides(t, source, now, id, "")
	after, err := upgraded.GetEntity(ctx, id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("populated v7 upgrade = %#v, %v", after, err)
	}
	name := "Household override"
	if _, err = service.PatchEntity(
		ctx,
		id,
		devices.EntityPatch{NameEdit: &devices.NameEdit{Override: &name}},
	); err != nil {
		t.Fatal(err)
	}
	if _, err = service.PatchDevice(
		ctx,
		binding.DeviceID,
		devices.DevicePatch{NameEdit: &devices.NameEdit{Override: &name}},
	); err != nil {
		t.Fatal(err)
	}
	upgraded = roundTripNameOverrides(t, source, now, id, name)
	after, err = upgraded.GetEntity(ctx, id)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("downgrade loss policy = %#v, %v", after, err)
	}
	aggregate, err := upgraded.GetDevice(ctx, devices.GetDeviceParams{ID: binding.DeviceID, EntityLimit: 100})
	if err != nil || aggregate.Device.NameOverride != nil || aggregate.Device.Name != aggregate.Device.AdapterName ||
		aggregate.Device.Name != original.Device.AdapterName {
		t.Fatalf("Device after downgrade = %#v, %v", aggregate, err)
	}
}

func roundTripNameOverrides(
	t *testing.T, source string, now time.Time, id devices.EntityID, override string,
) *DeviceRepository {
	t.Helper()
	ctx := t.Context()
	database := dbtest.OpenAtVersion(t, filepath.Join(t.TempDir(), "historical.db"), 20)
	// Copy the registration and Observation as v20 stored them. The runtime
	// and its Adapter reference each other, so load both in one transaction.
	if _, err := database.ExecContext(ctx, "ATTACH DATABASE ? AS fixture", source); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `
		BEGIN;
		PRAGMA defer_foreign_keys = ON;
		INSERT INTO adapter_instances
			SELECT adapter_id, active_runtime_id, health_runtime_id, health_status, health_reason_code,
			       health_source, health_since, health_evidence_at, health_source_observed_at
			FROM fixture.adapter_instances;
		INSERT INTO adapter_runtimes
			SELECT runtime_id, adapter_id, software_name, software_version, claimed_at, last_heartbeat_at,
			       lease_expires_at, ended_at, end_reason
			FROM fixture.adapter_runtimes;
		INSERT INTO devices SELECT id, kind, name, created_at, updated_at, name_override FROM fixture.devices;
		INSERT INTO entities
			SELECT id, device_id, name, type_id, support_json, created_at, updated_at, enabled, name_override
			FROM fixture.entities;
		INSERT INTO adapter_bindings
			SELECT adapter_id, binding_key, device_id, external_device_id, created_at, updated_at
			FROM fixture.adapter_bindings;
		INSERT INTO adapter_entity_mappings
			SELECT adapter_id, binding_key, entity_key, entity_id, external_entity_id, created_at, updated_at
			FROM fixture.adapter_entity_mappings;
		INSERT INTO observations
			SELECT receive_order, observation_id, adapter_id, runtime_id, entity_id, disposition, rejection_code,
			       state_value_json, adapter_received_at, source_updated_at, observed_at
			FROM fixture.observations;
		INSERT INTO entity_states
			SELECT entity_id, observation_id, value_json, adapter_received_at, source_updated_at, observed_at, receive_order
			FROM fixture.entity_states;
		INSERT INTO adapter_health_heads
			SELECT adapter_id, revision, snapshot_json, traceparent, tracestate
			FROM fixture.adapter_health_heads;
		INSERT INTO device_adapter_health_projection
			SELECT adapter_id, revision, snapshot_json, last_message_id, applied_at
			FROM fixture.device_adapter_health_projection;
		INSERT INTO health_transitions
			SELECT receive_order, resource_kind, adapter_id, entity_id, runtime_id, status, source,
			       reason_code, source_observed_at, observed_at, source_health_revision, source_health_update_id
			FROM fixture.health_transitions;
		INSERT INTO entity_availability_effective
			SELECT entity_id, status, source, reason_code, current_since, evidence_at,
			       source_observed_at, latest_transition_receive_order
			FROM fixture.entity_availability_effective;
		COMMIT;
		DETACH DATABASE fixture;`); err != nil {
		t.Fatal(err)
	}
	checkOverrides := func(want string) {
		t.Helper()
		var entity, device string
		err := database.QueryRowContext(ctx, `
			SELECT COALESCE(e.name_override, ''), COALESCE(d.name_override, '')
			FROM entity_read_projection e JOIN devices d ON d.id = e.device_id
			WHERE e.id = ? AND e.value_json = 'true'`, id).Scan(&entity, &device)
		if err != nil || entity != want || device != want {
			t.Fatalf("v20 Entity and Device overrides = %q, %q, %v; want %q", entity, device, err, want)
		}
	}
	checkOverrides(override)
	provider, err := platformdb.NewMigrationProvider(database)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = provider.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(ctx, 20); err != nil {
		t.Fatal(err)
	}
	checkOverrides("")
	// Only advance past the backup-only cutover for current health and Label reads.
	if _, err = provider.Up(ctx); err != nil {
		t.Fatal(err)
	}
	repository := NewDeviceRepository(database, firstLightCatalog(t), devices.DiscardCommandCompleted)
	if err = adapterRepository(repository).QueueCurrentHealthSnapshots(ctx, now); err != nil {
		t.Fatal(err)
	}
	applyPendingAdapterHealth(t, repository)
	return repository
}
