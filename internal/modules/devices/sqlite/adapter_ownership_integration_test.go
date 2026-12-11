//go:build integration

package sqlite //nolint:testpackage // Tests exercise package-private SQLite persistence behavior.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestCountAdapterOwnershipCountsBindingsAndMappings(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openMigratedDatabase(t, filepath.Join(t.TempDir(), "hearth.db"))
	repository := NewDeviceRepository(database, firstLightCatalog(t), devices.DiscardCommandCompleted)
	// zigbee2mqtt owns three Bindings and four Entity mappings. simulator owns one
	// Binding and one mapping, which must not count for zigbee2mqtt.
	for _, mapping := range ownedMappingsFixture {
		insertOwnedMappingFixture(t, database, "zigbee2mqtt", mapping)
	}
	insertOwnedMappingFixture(t, database, "simulator", devices.OwnedMapping{
		BindingKey: "light", DeviceID: "dev_01890f47-7a6b-7c4d-8e9f-012345678905",
		EntityKey: "power", EntityID: "ent_01890f47-7a6b-7c4d-8e9f-012345678905",
	})
	// A Device can exist with a Binding but no Entities: registration commits the
	// Binding first.
	const timestamp = "2026-09-01T12:00:00Z"
	if _, err := database.ExecContext(ctx, `
		INSERT INTO devices (id, kind, name, created_at, updated_at)
		VALUES ('dev_01890f47-7a6b-7c4d-8e9f-012345678906', 'light', 'bare', ?, ?)`, timestamp, timestamp); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `
		INSERT INTO adapter_bindings (adapter_id, binding_key, device_id, external_device_id, created_at, updated_at)
		VALUES ('bare-adapter', 'bare', 'dev_01890f47-7a6b-7c4d-8e9f-012345678906', 'bare', ?, ?)`,
		timestamp, timestamp); err != nil {
		t.Fatal(err)
	}

	for _, test := range []struct {
		adapterID          string
		bindings, mappings int
	}{
		{"zigbee2mqtt", 3, len(ownedMappingsFixture)},
		{"simulator", 1, 1},
		{"bare-adapter", 1, 0},
		{"unknown", 0, 0},
	} {
		bindings, mappings, err := repository.CountAdapterOwnership(ctx, test.adapterID)
		if err != nil || bindings != test.bindings || mappings != test.mappings {
			t.Fatalf("%s ownership = %d bindings, %d mappings, err %v; want %d, %d",
				test.adapterID, bindings, mappings, err, test.bindings, test.mappings)
		}
	}
}
