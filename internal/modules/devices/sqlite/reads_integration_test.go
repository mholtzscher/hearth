//go:build integration

package sqlite //nolint:testpackage // Tests exercise package-private SQLite persistence behavior.

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

const (
	readDeviceA  = devices.DeviceID("dev_01890f47-7a6b-7c4d-8e9f-0123456789aa")
	readDeviceB  = devices.DeviceID("dev_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	readEntityA  = devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789a1")
	readEntityB  = devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789a2")
	readEntityC  = devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789a3")
	readCommandA = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789a1")
	readCommandB = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789a2")
)

//nolint:gocognit,gocyclo,cyclop // Related keyset pagination invariants are intentionally verified together.
func TestSQLiteResourceReadsUseDeterministicKeysetPages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openMigratedDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository := NewDeviceRepository(database, nil, devices.DiscardCommandCompleted)
	requestedAt := time.Date(2026, 8, 26, 12, 0, 0, 123, time.UTC)
	seedResourceReads(t, database, requestedAt)
	if _, err := database.ExecContext(ctx, "UPDATE entities SET enabled = 0 WHERE id = ?", readEntityC); err != nil {
		t.Fatal(err)
	}

	devicesPage, err := repository.ListDevices(ctx, devices.ListDevicesParams{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(devicesPage.Items) != 1 || devicesPage.Items[0].ID != readDeviceA || !devicesPage.HasMore {
		t.Fatalf("first device page = %#v", devicesPage)
	}
	devicesPage, err = repository.ListDevices(ctx, devices.ListDevicesParams{AfterID: new(readDeviceA), Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(devicesPage.Items) != 1 || devicesPage.Items[0].ID != readDeviceB || devicesPage.HasMore {
		t.Fatalf("second device page = %#v", devicesPage)
	}

	entitiesPage, err := repository.ListEntities(ctx, devices.ListEntitiesParams{DeviceID: new(readDeviceA), Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(entitiesPage.Items) != 1 || entitiesPage.Items[0].Entity.ID != readEntityA ||
		entitiesPage.Items[0].State == nil ||
		string(entitiesPage.Items[0].State.Value) != "true" ||
		!entitiesPage.HasMore {
		t.Fatalf("filtered entities = %#v", entitiesPage)
	}
	unknownDevice := devices.DeviceID("dev_01890f47-7a6b-7c4d-8e9f-0123456789ff")
	empty, err := repository.ListEntities(ctx, devices.ListEntitiesParams{DeviceID: &unknownDevice, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	if empty.Items == nil || len(empty.Items) != 0 || empty.HasMore {
		t.Fatalf("unknown device entities = %#v", empty)
	}

	aggregate, err := repository.GetDevice(ctx, devices.GetDeviceParams{ID: readDeviceA, EntityLimit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if aggregate.Device.Name != "Alpha" || len(aggregate.Entities.Items) != 1 ||
		aggregate.Entities.Items[0].Entity.ID != readEntityA || !aggregate.Entities.HasMore {
		t.Fatalf("first device aggregate page = %#v", aggregate)
	}
	aggregate, err = repository.GetDevice(ctx, devices.GetDeviceParams{
		ID: readDeviceA, AfterEntityID: new(readEntityA), EntityLimit: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(aggregate.Entities.Items) != 1 || aggregate.Entities.Items[0].Entity.ID != readEntityC ||
		aggregate.Entities.Items[0].Entity.Enabled || aggregate.Entities.HasMore {
		t.Fatalf("second device aggregate page = %#v", aggregate)
	}
	if _, getErr := repository.GetDevice(
		ctx,
		devices.GetDeviceParams{ID: unknownDevice, EntityLimit: 50},
	); !errors.Is(
		getErr,
		devices.ErrDeviceNotFound,
	) {
		t.Fatalf("unknown device error = %v", getErr)
	}

	history, err := repository.ListEntityCommands(
		ctx, devices.ListEntityCommandsParams{EntityID: readEntityA, Limit: 1},
	)
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Items) != 1 || history.Items[0].ID != readCommandB || !history.HasMore {
		t.Fatalf("first command page = %#v", history)
	}
	history, err = repository.ListEntityCommands(ctx, devices.ListEntityCommandsParams{
		EntityID: readEntityA, BeforeRequestedAt: &requestedAt, BeforeID: new(readCommandB), Limit: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(history.Items) != 1 || history.Items[0].ID != readCommandA || history.HasMore {
		t.Fatalf("second command page = %#v", history)
	}
}

func TestSQLiteCommandHistoryListsHouseholdWide(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openMigratedDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository := NewDeviceRepository(database, nil, devices.DiscardCommandCompleted)
	requestedAt := time.Date(2026, 8, 26, 12, 0, 0, 123, time.UTC)
	seedResourceReads(t, database, requestedAt)
	// Put both kinds of near miss on each side of the first matching cursor.
	const (
		satisfiedB = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789b1")
		requestedB = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789b2")
		satisfiedA = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789b3")
		requestedA = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789b4")
		olderB     = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789b5")
		olderA     = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789b6")
	)
	rows := []struct {
		id     devices.CommandID
		entity devices.EntityID
		status devices.CommandStatus
	}{
		{satisfiedB, readEntityB, devices.CommandStatusSatisfied},
		{requestedB, readEntityB, devices.CommandStatusRequested},
		{satisfiedA, readEntityA, devices.CommandStatusSatisfied},
		{requestedA, readEntityA, devices.CommandStatusRequested},
		{olderB, readEntityB, devices.CommandStatusRequested},
		{olderA, readEntityA, devices.CommandStatusSatisfied},
	}
	entities := map[devices.CommandID]devices.EntityID{readCommandA: readEntityA, readCommandB: readEntityA}
	for index, row := range rows {
		entities[row.id] = row.entity
		at := requestedAt.Add(time.Duration(len(rows)-index) * time.Second)
		var completed, observation sql.NullString
		if row.status == devices.CommandStatusSatisfied {
			completed = formatNullableTime(at.Add(time.Second))
			observation = sql.NullString{String: "obs_" + string(row.id)[4:], Valid: true}
		}
		if _, err := database.ExecContext(ctx, `
			INSERT INTO commands (
				id, entity_id, adapter_id, operation, parameters_json, correlation_id,
				status, requested_at, deadline_at, completed_at, outcome_observation_id
			) VALUES (?, ?, 'simulator', 'set', '{"value":true}',
				'cor_01890f47-7a6b-7c4d-8e9f-0123456789b1', ?, ?, ?, ?, ?)`,
			row.id, row.entity, row.status, formatSortableTime(at), formatTime(at.Add(10*time.Second)),
			completed, observation); err != nil {
			t.Fatal(err)
		}
	}

	checkPage := func(params devices.ListCommandsParams, more bool, want []devices.CommandID) devices.CommandRecord {
		t.Helper()
		page, err := repository.ListCommands(ctx, params)
		if err != nil || page.HasMore != more || len(page.Items) != len(want) {
			t.Fatalf("page = %#v, %v; want %v, hasMore=%t", page, err, want, more)
		}
		for index, id := range want {
			if item := page.Items[index]; item.ID != id || item.EntityID != entities[id] {
				t.Fatalf("page[%d] = %#v; want %s on %s", index, item, id, entities[id])
			}
		}
		return page.Items[0]
	}
	checkPages := func(params devices.ListCommandsParams, want ...devices.CommandID) {
		t.Helper()
		params.Limit = 10
		checkPage(params, false, want)
		params.Limit = 1
		first := checkPage(params, true, want[:1])
		params.BeforeRequestedAt = &first.RequestedAt
		params.BeforeID = &first.ID
		params.Limit = 10
		checkPage(params, false, want[1:])
	}
	checkPages(devices.ListCommandsParams{},
		satisfiedB, requestedB, satisfiedA, requestedA, olderB, olderA, readCommandB, readCommandA)
	checkPages(devices.ListCommandsParams{EntityID: new(readEntityB)}, satisfiedB, requestedB, olderB)
	checkPages(devices.ListCommandsParams{Status: new(devices.CommandStatusSatisfied)}, satisfiedB, satisfiedA, olderA)
	checkPages(devices.ListCommandsParams{
		EntityID: new(readEntityA), Status: new(devices.CommandStatusRequested),
	}, requestedA, readCommandB, readCommandA)

	unknownEntity := devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ff")
	empty, err := repository.ListCommands(ctx, devices.ListCommandsParams{
		EntityID: &unknownEntity, Limit: 10,
	})
	if err != nil || empty.Items == nil || len(empty.Items) != 0 || empty.HasMore {
		t.Fatalf("unknown entity household page = %#v, %v", empty, err)
	}

	_, limitErr := repository.ListCommands(ctx, devices.ListCommandsParams{Limit: 0})
	if !errors.Is(limitErr, devices.ErrInvalidPage) {
		t.Fatalf("invalid limit error = %v", limitErr)
	}
}

func TestSQLiteCommandHistoryOrdersWholeAndFractionalSecondsChronologically(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openMigratedDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository := NewDeviceRepository(database, nil, devices.DiscardCommandCompleted)
	exactSecond := time.Date(2026, 8, 26, 12, 0, 0, 0, time.UTC)
	seedResourceReads(t, database, exactSecond)
	if _, err := database.ExecContext(ctx, "DELETE FROM commands"); err != nil {
		t.Fatal(err)
	}

	earlier := newCommandRecord(t, readEntityA, exactSecond)
	later := newCommandRecord(t, readEntityA, exactSecond.Add(100*time.Millisecond))
	for _, command := range []devices.CommandRecord{earlier, later} {
		if _, err := repository.CreateCommand(ctx, command); err != nil {
			t.Fatal(err)
		}
	}

	first, err := repository.ListEntityCommands(ctx, devices.ListEntityCommandsParams{EntityID: readEntityA, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Items) != 1 || first.Items[0].ID != later.ID || !first.HasMore {
		t.Fatalf("first command page = %#v", first)
	}
	second, err := repository.ListEntityCommands(ctx, devices.ListEntityCommandsParams{
		EntityID: readEntityA, BeforeRequestedAt: &later.RequestedAt, BeforeID: &later.ID, Limit: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Items) != 1 || second.Items[0].ID != earlier.ID || second.HasMore {
		t.Fatalf("second command page = %#v", second)
	}

	var stored string
	if scanErr := database.QueryRowContext(ctx, "SELECT requested_at FROM commands WHERE id = ?", earlier.ID).
		Scan(&stored); scanErr != nil {
		t.Fatal(scanErr)
	}
	if stored != "2026-08-26T12:00:00.000000000Z" {
		t.Fatalf("stored requested_at = %q", stored)
	}
}

func seedResourceReads(t *testing.T, database *sql.DB, requestedAt time.Time) {
	t.Helper()
	ctx := context.Background()
	timestamp := formatTime(requestedAt)
	for _, device := range []struct {
		id   devices.DeviceID
		name string
	}{{readDeviceA, "Alpha"}, {readDeviceB, "Beta"}} {
		if _, err := database.ExecContext(ctx, `
			INSERT INTO devices (id, kind, name, created_at, updated_at)
			VALUES (?, 'light', ?, ?, ?)`, device.id, device.name, timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
		bindingKey := "binding-" + device.name
		if _, err := database.ExecContext(ctx, `
			INSERT INTO adapter_bindings (adapter_id, binding_key, device_id, created_at, updated_at)
			VALUES ('simulator', ?, ?, ?, ?)`, bindingKey, device.id, timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
	}
	for _, entity := range []struct {
		id       devices.EntityID
		deviceID devices.DeviceID
		key      string
	}{
		{readEntityA, readDeviceA, "power-a"}, {readEntityB, readDeviceB, "power-b"},
		{readEntityC, readDeviceA, "power-c"},
	} {
		if _, err := database.ExecContext(ctx, `
			INSERT INTO entities (id, device_id, name, type_id, support_json, created_at, updated_at)
			VALUES (?, ?, 'Power', 'hearth.power/v1', '{"state":{},"operations":{"set":{}}}', ?, ?)`,
			entity.id, entity.deviceID, timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
		bindingKey := "binding-Alpha"
		if entity.deviceID == readDeviceB {
			bindingKey = "binding-Beta"
		}
		if _, err := database.ExecContext(ctx, `
			INSERT INTO adapter_entity_mappings (
				adapter_id, binding_key, entity_key, entity_id, external_entity_id, created_at, updated_at
			) VALUES ('simulator', ?, ?, ?, ?, ?, ?)`,
			bindingKey, entity.key, entity.id, "external-"+entity.key, timestamp, timestamp); err != nil {
			t.Fatal(err)
		}
	}
	observationID := "obs_01890f47-7a6b-7c4d-8e9f-0123456789a1"
	if _, err := database.ExecContext(ctx, `
		INSERT INTO observations (
			observation_id, adapter_id, entity_id, disposition,
			state_value_json, adapter_received_at, observed_at
		) VALUES (?, 'simulator', ?, 'applied', 'true', ?, ?)`,
		observationID, readEntityA, timestamp, timestamp); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `
		INSERT INTO entity_states (
			entity_id, observation_id, value_json, adapter_received_at, observed_at, receive_order
		) SELECT ?, ?, 'true', ?, ?, receive_order
		  FROM observations WHERE observation_id = ?`,
		readEntityA, observationID, timestamp, timestamp, observationID); err != nil {
		t.Fatal(err)
	}
	for _, commandID := range []devices.CommandID{readCommandA, readCommandB} {
		if _, err := database.ExecContext(ctx, `
			INSERT INTO commands (
				id, entity_id, adapter_id, operation, parameters_json, correlation_id,
				status, requested_at, deadline_at
			) VALUES (?, ?, 'simulator', 'set', '{"value":true}',
				'cor_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'requested', ?, ?)`,
			commandID, readEntityA, timestamp, formatTime(requestedAt.Add(10*time.Second))); err != nil {
			t.Fatal(err)
		}
	}
}
