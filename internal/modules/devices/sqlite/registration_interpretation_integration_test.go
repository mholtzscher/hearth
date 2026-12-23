//go:build integration

package sqlite //nolint:testpackage // Tests exercise the transactional registration boundary.

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

func TestParticulateMatterMigrationPreservesRegistrationIdentity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := dbtest.OpenAtVersion(t, filepath.Join(t.TempDir(), "hearth.db"), 32)
	addHistoricalRetiredAt(t, database)
	claimRegistrationAdapters(t, database)
	catalog := firstLightCatalog(t)
	service := newTestService(
		NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted),
		nil,
		catalog,
		devices.Dependencies{},
	)
	registration := validDomainRegistration()
	registration.Entities[0].Key = "pm25"
	registration.Entities[0].TypeID = devices.EntityTypeNumericsensorV1
	const oldSupport = `{"state":{"minimum":0,"maximum":1000,"unit":"ug/m3"},"operations":{}}`
	registration.Entities[0].Support = devices.EntitySupport(oldSupport)
	first, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	dropHistoricalRetiredAt(t, database)
	if err = db.Migrate(ctx, database); err != nil {
		t.Fatal(err)
	}
	registration.Entities[0].Support = devices.EntitySupport(
		`{"state":{"minimum":0,"maximum":1000,"unit":"µg/m³","quantity_kind":"particulate_matter"},"operations":{}}`,
	)
	next, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil || !reflect.DeepEqual(first, next) {
		t.Fatalf("canonical registration = %+v, %v; original = %+v", next, err, first)
	}
	registration.Entities[0].Support = devices.EntitySupport(oldSupport)
	_, err = service.Register(ctx, "simulator", testRuntimeID, registration)
	assertRegistrationRejection(t, err, devices.RegistrationImmutableInterpretationChange)
}

//nolint:gocognit // Each row drives registration, mutable support, permanent rejection, and the retained baseline.
func TestRegistrationFreezesOnlyInterpretationReferences(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                          string
		id                            devices.EntityTypeID
		first, same, mutable, changed string
	}{
		{"unit", devices.EntityTypeNumericsensorV1,
			`{"state":{"minimum":0,"maximum":100,"unit":"lqi"},"operations":{}}`,
			`{"state":{"minimum":0,"maximum":100,"unit":"lqi"},"operations":{}}`,
			`{"state":{"minimum":-1,"maximum":200,"unit":"lqi"},"operations":{}}`,
			`{"state":{"minimum":0,"maximum":100,"unit":"V"},"operations":{}}`},
		{"optional absent", devices.EntityTypeNumericsettingV1,
			`{"state":{"minimum":0,"maximum":100,"choices":["previous"]},"operations":{"set":{}}}`,
			`{"state":{"minimum":0,"maximum":100,"choices":["previous"]},"operations":{"set":{}}}`,
			`{"state":{"minimum":-1,"maximum":200,"choices":["off"]},"operations":{"set":{}}}`,
			`{"state":{"minimum":0,"maximum":100,"choices":["previous"],"unit":"1"},"operations":{"set":{}}}`},
		{"optional present", devices.EntityTypeNumericsettingV1,
			`{"state":{"minimum":0,"maximum":100,"choices":["previous"],"unit":"1"},"operations":{"set":{}}}`,
			`{"state":{"minimum":0,"maximum":100,"choices":["previous"],"unit":"1"},"operations":{"set":{}}}`,
			`{"state":{"minimum":-1,"maximum":200,"choices":["off"],"unit":"1"},"operations":{"set":{}}}`,
			`{"state":{"minimum":0,"maximum":100,"choices":["previous"]},"operations":{"set":{}}}`},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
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
			registration.Entities[0].TypeID = test.id
			registration.Entities[0].Support = devices.EntitySupport(test.first)
			first, err := service.Register(ctx, "simulator", testRuntimeID, registration)
			if err != nil {
				t.Fatal(err)
			}
			for _, support := range []string{test.same, test.mutable} {
				registration.Entities[0].Support = devices.EntitySupport(support)
				next, registerErr := service.Register(ctx, "simulator", testRuntimeID, registration)
				if registerErr != nil || !reflect.DeepEqual(first, next) {
					t.Fatalf("re-register = %+v, %v", next, registerErr)
				}
			}
			registration.Entities[0].Support = devices.EntitySupport(test.changed)
			_, err = service.Register(ctx, "simulator", testRuntimeID, registration)
			assertRegistrationRejection(t, err, devices.RegistrationImmutableInterpretationChange)
			view, err := service.GetEntity(ctx, first.Entities[0].EntityID)
			if err != nil {
				t.Fatal(err)
			}
			normalized, err := catalog.NormalizeSupport(test.id, devices.EntitySupport(test.mutable))
			if err != nil {
				t.Fatal(err)
			}
			if string(view.Entity.Support) != string(normalized) {
				t.Fatalf("rejected support replaced baseline: %s", view.Entity.Support)
			}
		})
	}
}

func TestInterpretationRejectionRollsBackEntireBatchAndRetainsEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	catalog := firstLightCatalog(t)
	repository := NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
	service := newTestService(repository, nil, catalog, devices.Dependencies{})
	registration := multiEntityRegistration()
	registration.Entities[1].TypeID = devices.EntityTypeNumericsettingV1
	registration.Entities[1].Support = devices.EntitySupport(
		`{"state":{"minimum":0,"maximum":100,"unit":"%","choices":["previous"]},"operations":{"set":{}}}`,
	)
	initialSupport := registration.Entities[1].Support
	binding, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 8, 22, 12, 0, 0, 0, time.UTC)
	observation := newObservation(t, binding.Entities[1].EntityID, `{"mode":"value","value":50}`, at)
	result, err := service.ProjectObservation(ctx, "simulator", testRuntimeID, observation, at)
	if err != nil || result.Disposition != devices.DispositionApplied {
		t.Fatalf("observation = %+v, %v", result, err)
	}
	command := newCommandRecord(t, binding.Entities[1].EntityID, at)
	command.Parameters = devices.CommandParameters(`{"mode":"value","value":70}`)
	if _, createErr := repository.CreateCommand(ctx, command); createErr != nil {
		t.Fatal(createErr)
	}
	before := registrationSnapshot(t, database)
	registration.Device.Name = "must roll back"
	external := "renamed-device"
	registration.Device.ExternalID = &external
	registration.Entities[0].Name = "must roll back"
	registration.Entities[0].ExternalID = "must-roll-back"
	registration.Entities[1].Support = devices.EntitySupport(
		`{"state":{"minimum":0,"maximum":100,"unit":"V","choices":["previous"]},"operations":{"set":{}}}`,
	)
	registration.Entities = append(
		registration.Entities,
		devices.EntityDescriptor{
			Key:        "temperature",
			ExternalID: "new.temperature",
			Name:       "Must not exist",
			TypeID:     devices.EntityTypeTemperatureV1,
			Support:    devices.EntitySupport(`{"state":{},"operations":{}}`),
		},
	)
	_, err = service.Register(ctx, "simulator", testRuntimeID, registration)
	assertRegistrationRejection(t, err, devices.RegistrationImmutableInterpretationChange)
	if after := registrationSnapshot(t, database); !reflect.DeepEqual(before, after) {
		t.Fatalf(
			"registration rejection changed persisted descriptors or evidence:\nbefore=%v\nafter=%v",
			before,
			after,
		)
	}
	// Rejected interpretation never replaces the retained unit or State validation.
	entity, err := service.GetEntity(ctx, binding.Entities[1].EntityID)
	if err != nil {
		t.Fatal(err)
	}
	expectedSupport, err := catalog.NormalizeSupport(devices.EntityTypeNumericsettingV1, initialSupport)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(entity.Entity.Support, expectedSupport) {
		t.Fatalf("retained support = %s", entity.Entity.Support)
	}
	if _, stateErr := catalog.NormalizeState(
		entity.Entity,
		devices.Value(`{"mode":"value","value":101}`),
	); stateErr == nil {
		t.Fatal("State above retained maximum accepted")
	}
}

func TestKindRegistrationIsAddOnceAndRejectsBatchAtomically(t *testing.T) {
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
	registration := multiEntityRegistration()
	registration.Entities[1].TypeID = devices.EntityTypeNumericsensorV1
	registration.Entities[1].Support = devices.EntitySupport(
		`{"state":{"minimum":0,"maximum":100,"unit":"%"},"operations":{}}`,
	)
	binding, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 8, 22, 12, 0, 0, 0, time.UTC)
	result, err := service.ProjectObservation(
		ctx,
		"simulator",
		testRuntimeID,
		newObservation(t, binding.Entities[1].EntityID, `50`, at),
		at,
	)
	if err != nil || result.Disposition != devices.DispositionApplied {
		t.Fatalf("observation = %+v, %v", result, err)
	}
	registration.Entities[1].Support = devices.EntitySupport(
		`{"state":{"minimum":0,"maximum":100,"unit":"%","quantity_kind":"battery_level"},"operations":{}}`,
	)
	if _, registerErr := service.Register(ctx, "simulator", testRuntimeID, registration); registerErr != nil {
		t.Fatal(registerErr)
	}
	before := registrationSnapshot(t, database)
	registration.Device.Name = "must roll back"
	registration.Entities[0].Name = "must roll back"
	for _, support := range []string{
		`{"state":{"minimum":0,"maximum":100,"unit":"%"},"operations":{}}`,
		`{"state":{"minimum":0,"maximum":100,"unit":"%","quantity_kind":"brightness"},"operations":{}}`,
	} {
		registration.Entities[1].Support = devices.EntitySupport(support)
		_, registerErr := service.Register(ctx, "simulator", testRuntimeID, registration)
		assertRegistrationRejection(t, registerErr, devices.RegistrationImmutableInterpretationChange)
		if after := registrationSnapshot(t, database); !reflect.DeepEqual(before, after) {
			t.Fatalf("rejected batch changed persisted data: before=%v after=%v", before, after)
		}
	}
	for _, support := range []string{
		`{"state":{"minimum":0,"maximum":100,"unit":"%","quantity_kind":"unknown"},"operations":{}}`,
		`{"state":{"minimum":0,"maximum":100,"unit":"%","quantity_kind":"voltage"},"operations":{}}`,
	} {
		registration.Entities[1].Support = devices.EntitySupport(support)
		_, registerErr := service.Register(ctx, "simulator", testRuntimeID, registration)
		assertRegistrationRejection(t, registerErr, devices.RegistrationInvalidDescriptor)
		if after := registrationSnapshot(t, database); !reflect.DeepEqual(before, after) {
			t.Fatalf("invalid support changed persisted data: before=%v after=%v", before, after)
		}
	}
}

func TestBinaryKindRegistrationIsAddOnceAndRejectsBatchAtomically(t *testing.T) {
	t.Parallel()
	const (
		generic   = `{"state":{},"operations":{}}`
		contact   = `{"state":{"binary_kind":"contact"},"operations":{}}`
		vibration = `{"state":{"binary_kind":"vibration"},"operations":{}}`
		unknown   = `{"state":{"binary_kind":"unknown"},"operations":{}}`
	)
	for _, test := range []struct{ name, assigned, changed string }{
		{"contact", contact, vibration},
		{"vibration", vibration, contact},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			database := openRegistrationDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
			catalog := firstLightCatalog(t)
			repository := NewDeviceRepository(database, catalog, devices.DiscardCommandCompleted)
			service := newTestService(repository, nil, catalog, devices.Dependencies{})
			registration := multiEntityRegistration()
			registration.Entities[1].TypeID = "hearth.binarysensor/v1"
			registration.Entities[1].Support = devices.EntitySupport(generic)
			assertBinaryKindPreservesState(t, service, registration, generic, test.assigned)
			before := registrationSnapshot(t, database)
			registration.Entities[0].Name = "Renamed sibling"
			for _, rejected := range []struct {
				support string
				code    devices.RegistrationRejectionCode
			}{
				{test.changed, devices.RegistrationImmutableInterpretationChange},
				{generic, devices.RegistrationImmutableInterpretationChange},
				{unknown, devices.RegistrationInvalidDescriptor},
			} {
				registration.Entities[1].Support = devices.EntitySupport(rejected.support)
				_, registerErr := service.Register(ctx, "simulator", testRuntimeID, registration)
				assertRegistrationRejection(t, registerErr, rejected.code)
				if after := registrationSnapshot(t, database); !reflect.DeepEqual(before, after) {
					t.Fatalf("rejected %s changed persisted data: before=%v after=%v", rejected.support, before, after)
				}
			}
		})
	}
}

func assertBinaryKindPreservesState(
	t *testing.T,
	service *devices.Service,
	registration devices.Registration,
	generic, assigned string,
) {
	t.Helper()
	ctx := context.Background()
	first, err := service.Register(ctx, "simulator", testRuntimeID, registration)
	if err != nil {
		t.Fatal(err)
	}
	registerAgain := func(support string) {
		t.Helper()
		registration.Entities[1].Support = devices.EntitySupport(support)
		next, registerErr := service.Register(ctx, "simulator", testRuntimeID, registration)
		if registerErr != nil || !reflect.DeepEqual(first, next) {
			t.Fatalf("re-register %s = %+v, %v; original = %+v", support, next, registerErr, first)
		}
	}
	registerAgain(generic)
	at := time.Date(2026, 8, 22, 12, 0, 0, 0, time.UTC)
	id := first.Entities[1].EntityID
	observation := newObservation(t, id, `true`, at)
	result, err := service.ProjectObservation(ctx, "simulator", testRuntimeID, observation, at)
	if err != nil || result.Disposition != devices.DispositionApplied {
		t.Fatalf("observation = %+v, %v", result, err)
	}
	for range 2 {
		registerAgain(assigned)
		view, readErr := service.GetEntity(ctx, id)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if view.State == nil || view.State.ObservationID != observation.ID ||
			string(view.State.Value) != "true" {
			t.Fatalf("retained State = %+v", view.State)
		}
	}
}

func registrationSnapshot(t *testing.T, database *sql.DB) map[string]string {
	t.Helper()
	snapshot := map[string]string{}
	for _, table := range []string{"devices", "entities", "adapter_bindings", "adapter_entity_mappings", "entity_states", "observations", "observation_rollups", "commands"} {
		snapshot[table] = registrationTableSnapshot(t, database, table)
	}
	return snapshot
}

func registrationTableSnapshot(t *testing.T, database *sql.DB, table string) string {
	t.Helper()
	order := "rowid"
	if table == "observation_rollups" {
		order = "entity_id, field_path, cell_start"
	}
	//nolint:unqueryvet // Snapshot every persisted column; schema additions must be covered by rollback too.
	rows, err := database.QueryContext(context.Background(), "SELECT * FROM "+table+" ORDER BY "+order)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var records [][]any
	for rows.Next() {
		values := make([]any, len(columns))
		dest := make([]any, len(columns))
		for index := range values {
			dest[index] = &values[index]
		}
		if scanErr := rows.Scan(dest...); scanErr != nil {
			t.Fatal(scanErr)
		}
		records = append(records, values)
	}
	if rowsErr := rows.Err(); rowsErr != nil {
		t.Fatal(rowsErr)
	}
	raw, err := json.Marshal(records)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
