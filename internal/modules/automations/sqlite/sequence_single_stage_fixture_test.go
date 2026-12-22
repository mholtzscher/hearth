//go:build integration

package sqlite_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func singleStageTrigger(entity devices.EntityID) automations.SequenceTrigger {
	return automations.SequenceTrigger{Stages: []automations.SequenceStage{{
		EntityID: entity, ForSeconds: 10,
		Comparisons: []automations.ObservationComparison{{
			Operator: automations.ComparisonEqual, Operand: json.RawMessage(`true`),
		}},
	}}}
}

func sequenceObservationFact(
	t *testing.T,
	entityID devices.EntityID,
	emittedAt time.Time,
	value string,
	receiveOrder int64,
) (automations.ObservationFact, int64) {
	t.Helper()
	factID, err := devices.NewDeviceFactID()
	if err != nil {
		t.Fatal(err)
	}
	observationID, err := devices.NewObservationID()
	if err != nil {
		t.Fatal(err)
	}
	return automations.ObservationFact{
		FactID: factID, ObservationID: observationID, EntityID: entityID,
		Disposition: devices.DispositionApplied, Value: devices.Value(value), EmittedAt: emittedAt,
	}, receiveOrder
}

func seedSequenceEntity(
	t *testing.T,
	database *sql.DB,
	entityID devices.EntityID,
	fact automations.ObservationFact,
	receiveOrder int64,
) {
	t.Helper()
	ctx := context.Background()
	const deviceID = "dev_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	if _, err := database.ExecContext(ctx, `INSERT OR IGNORE INTO devices (id, kind, name, created_at, updated_at)
		VALUES (?, 'fixture', 'Fixture', ?, ?)`, deviceID, migrationTimestamp, migrationTimestamp); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ExecContext(ctx, `INSERT OR IGNORE INTO entities (
		id, device_id, name, type_id, support_json, created_at, updated_at
	) VALUES (?, ?, 'Fixture', 'fixture.v1', '{}', ?, ?)`, string(entityID), deviceID,
		migrationTimestamp, migrationTimestamp); err != nil {
		t.Fatal(err)
	}
	emittedAt := encodeStoredTimestamp(fact.EmittedAt)
	_, err := database.ExecContext(ctx, `INSERT INTO observations (
		receive_order, observation_id, adapter_id, entity_id, disposition, state_value_json,
		adapter_received_at, observed_at
	) VALUES (?, ?, 'fixture', ?, 'applied', ?, ?, ?)`,
		receiveOrder,
		string(fact.ObservationID), string(entityID), string(fact.Value),
		emittedAt, emittedAt,
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, execErr := database.ExecContext(ctx, `INSERT INTO entity_states (
		entity_id, observation_id, value_json, adapter_received_at, observed_at, receive_order
	) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(entity_id) DO UPDATE SET
		observation_id = excluded.observation_id, value_json = excluded.value_json,
		adapter_received_at = excluded.adapter_received_at, observed_at = excluded.observed_at,
		receive_order = excluded.receive_order`, string(entityID), string(fact.ObservationID),
		string(fact.Value), emittedAt, emittedAt, receiveOrder); execErr != nil {
		t.Fatal(execErr)
	}
}

func encodeStoredTimestamp(value time.Time) string {
	return value.UTC().Format("2006-01-02T15:04:05.000000000Z")
}
