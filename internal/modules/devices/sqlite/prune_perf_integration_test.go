//go:build integration

package sqlite_test

import (
	"context"
	"database/sql"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

func pruneDatabase(t *testing.B) *sql.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prune.db")
	writer, err := db.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = writer.Close() })
	if err = db.Migrate(t.Context(), writer); err != nil {
		t.Fatal(err)
	}
	return writer
}

func seedExpiredRows(t testing.TB, writer *sql.DB, count int) {
	t.Helper()
	if _, err := writer.ExecContext(t.Context(), `
		WITH RECURSIVE ids(n) AS (VALUES(1) UNION ALL SELECT n+1 FROM ids WHERE n < ?)
		INSERT INTO observations(observation_id, adapter_id, entity_id, disposition,
			state_value_json, adapter_received_at, observed_at)
		SELECT 'obs_' || n, 'adapter', 'ent_power', 'applied', 'true',
			'2025-01-01T00:00:00.000000000Z', '2025-01-01T00:00:00.000000000Z' FROM ids`, count); err != nil {
		t.Fatal(err)
	}
}

func TestPruneMultipleBatchesKeepsCurrentAndRecent(t *testing.T) {
	t.Parallel()
	writer := dbtest.OpenMigrated(t, filepath.Join(t.TempDir(), "prune.db"))
	ctx := t.Context()
	seedExpiredRows(t, writer, 2005)
	if _, err := writer.ExecContext(ctx, `
		INSERT INTO devices(id, kind, name, created_at, updated_at)
			VALUES ('dev_light','light','Light','2025','2025');
		INSERT INTO entities(id, device_id, name, type_id, support_json, created_at, updated_at)
			VALUES ('ent_power','dev_light','Power','hearth.power/v1','{}','2025','2025');
		INSERT INTO entity_states(entity_id, observation_id, value_json, adapter_received_at, observed_at, receive_order)
			SELECT entity_id, observation_id, state_value_json, adapter_received_at, observed_at, receive_order
			FROM observations WHERE observation_id='obs_1';
		UPDATE observations SET observed_at='2027-01-01T00:00:00.000000000Z' WHERE observation_id='obs_2005'`); err != nil {
		t.Fatal(err)
	}
	repository := sqlite.NewDeviceRepository(writer, nil, devices.NewCommandCompleted(slog.Default()))
	if err := repository.DeleteExpiredObservations(ctx, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var ids string
	if err := writer.QueryRowContext(ctx, "SELECT group_concat(observation_id ORDER BY receive_order) FROM observations").
		Scan(&ids); err != nil ||
		ids != "obs_1,obs_2005" {
		t.Fatalf("remaining observations = %q, err = %v", ids, err)
	}
}

func TestListDevicesDuringWrite(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "devices.db")
	writer := dbtest.OpenMigrated(t, path)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	reader, err := db.OpenReadOnly(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	repository := sqlite.NewDeviceRepository(writer, nil, devices.NewCommandCompleted(slog.Default()))
	repository.WithReadDB(reader)
	tx, err := writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO devices(id, kind, name, created_at, updated_at)
		VALUES ('dev_light','light','Light','2025','2025')`); err != nil {
		t.Fatal(err)
	}
	page, err := repository.ListDevices(ctx, devices.ListDevicesParams{Limit: 10})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("visible devices = %v, err = %v", page.Items, err)
	}
}

func BenchmarkDeleteExpiredObservationsBatch(b *testing.B) {
	writer := pruneDatabase(b)
	queries := dbsqlc.New(writer)
	params := dbsqlc.DeleteExpiredObservationsBatchParams{
		ObservedAt: "2026-01-01T00:00:00.000000000Z", BatchLimit: 1000,
	}
	remaining := 0
	for b.Loop() {
		if remaining == 0 {
			b.StopTimer()
			remaining = 10000
			seedExpiredRows(b, writer, remaining)
			b.StartTimer()
		}
		deleted, err := queries.DeleteExpiredObservationsBatch(b.Context(), params)
		if err != nil || deleted != params.BatchLimit {
			b.Fatalf("deleted = %d, err = %v", deleted, err)
		}
		remaining -= int(deleted)
	}
}

func TestListEntitiesWithEffectiveLabels(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"memory", "WAL"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			checkListEntitiesWithEffectiveLabels(t, mode)
		})
	}
}

func checkListEntitiesWithEffectiveLabels(t *testing.T, mode string) {
	t.Helper()
	var writer *sql.DB
	var path string
	if mode == "WAL" {
		path = filepath.Join(t.TempDir(), "entities.db")
		writer = dbtest.OpenMigrated(t, path)
	} else {
		var err error
		writer, err = db.Open(t.Context(), ":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer writer.Close()
		if err = db.Migrate(t.Context(), writer); err != nil {
			t.Fatal(err)
		}
	}
	const tag = "lbl_01890f47-7a6b-7c4d-8e9f-0123456789ff"
	if _, err := writer.ExecContext(t.Context(), `
		INSERT INTO labels(id, name, name_key, kind, created_at, updated_at)
			VALUES (?1,'Light','light','tag','2025','2025');
		INSERT INTO devices(id, kind, name, created_at, updated_at)
			VALUES ('dev_light','light','Light','2025','2025');
		INSERT INTO device_tags(device_id, label_id) VALUES ('dev_light',?1);
		INSERT INTO entities(id, device_id, name, type_id, support_json, created_at, updated_at)
			VALUES ('ent_power','dev_light','Power','hearth.power/v1','{}',
				'2025-01-01T00:00:00Z','2025-01-01T00:00:00Z');
		INSERT INTO adapter_bindings(adapter_id, binding_key, device_id, created_at, updated_at)
			VALUES ('simulator','light','dev_light','2025','2025');
		INSERT INTO adapter_entity_mappings(
			adapter_id, binding_key, entity_key, entity_id, external_entity_id, created_at, updated_at
		) VALUES ('simulator','light','power','ent_power','power','2025','2025')`, tag); err != nil {
		t.Fatal(err)
	}
	repository := sqlite.NewDeviceRepository(writer, nil, devices.NewCommandCompleted(slog.Default()))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if mode == "WAL" {
		reader, openErr := db.OpenReadOnly(ctx, path)
		if openErr != nil {
			t.Fatal(openErr)
		}
		defer reader.Close()
		repository.WithReadDB(reader)
		// Hold the writer connection so any accidental writer read times out.
		conn, connErr := writer.Conn(ctx)
		if connErr != nil {
			t.Fatal(connErr)
		}
		defer conn.Close()
	}
	deviceID := devices.DeviceID("dev_light")
	for _, params := range []devices.ListEntitiesParams{
		{Limit: 10},
		{Limit: 10, DeviceID: &deviceID},
		{Limit: 10, Selector: devices.EntitySelector{Labels: []devices.LabelID{tag}}},
	} {
		page, listErr := repository.ListEntities(ctx, params)
		if listErr != nil || len(page.Items) != 1 || page.Items[0].Entity.ID != "ent_power" {
			t.Fatalf("ListEntities(%+v) = %+v, err = %v", params, page, listErr)
		}
		tags := page.Items[0].Labels.Tags
		if len(tags) != 1 || tags[0].ID != tag || tags[0].Name != "Light" {
			t.Fatalf("ListEntities(%+v) inherited tags = %+v", params, tags)
		}
	}
}
