package devices //nolint:testpackage // Exercises the Save-time field capability over a narrow reader double.

import (
	"context"
	"errors"
	"testing"
)

type numericFieldReads struct {
	ReadRepository

	view EntityWithState
	err  error
}

func (reads numericFieldReads) GetEntity(context.Context, EntityID) (EntityWithState, error) {
	return reads.view, reads.err
}

// ValidateNumericHistoryField accepts only catalogued numeric State fields of the
// Entity's current type without requiring retained State.
func TestValidateNumericHistoryField(t *testing.T) {
	t.Parallel()
	const entityID = EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	catalog, err := NewBuiltinTypeCatalog()
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(Stores{Reads: numericFieldReads{
		view: EntityWithState{Entity: Entity{ID: entityID, TypeID: EntityTypeTemperatureV1}},
	}}, nil, catalog, Dependencies{})
	if err = service.ValidateNumericHistoryField(context.Background(), entityID, ""); err != nil {
		t.Fatalf("temperature scalar rejected: %v", err)
	}
	if err = service.ValidateNumericHistoryField(context.Background(), entityID, "/temperature"); !errors.Is(
		err, ErrAutomationTriggerSource,
	) {
		t.Fatalf("uncatalogued field error = %v", err)
	}

	boolean := NewService(Stores{Reads: numericFieldReads{
		view: EntityWithState{Entity: Entity{ID: entityID, TypeID: EntityTypeBinarysensorV1}},
	}}, nil, catalog, Dependencies{})
	if err = boolean.ValidateNumericHistoryField(context.Background(), entityID, ""); !errors.Is(
		err, ErrAutomationTriggerSource,
	) {
		t.Fatalf("boolean field error = %v", err)
	}

	missing := NewService(Stores{Reads: numericFieldReads{
		err: ErrEntityNotFound,
	}}, nil, catalog, Dependencies{})
	if err = missing.ValidateNumericHistoryField(context.Background(), entityID, ""); !errors.Is(
		err, ErrEntityNotFound,
	) {
		t.Fatalf("missing Entity error = %v", err)
	}
}
