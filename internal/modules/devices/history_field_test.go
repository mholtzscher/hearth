package devices //nolint:testpackage // Exercises the Save-time field catalog over a narrow reader double.

import (
	"context"
	"errors"
	"testing"
)

// HistoryFieldInfo names the retained evidence kind and canonical quantity of
// one catalogued State field.
func TestHistoryFieldInfo(t *testing.T) {
	t.Parallel()
	const entityID = EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	catalog, err := NewBuiltinTypeCatalog()
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(Stores{Reads: numericFieldReads{
		view: EntityWithState{Entity: Entity{ID: entityID, TypeID: EntityTypeTemperatureV1}},
	}}, nil, catalog, Dependencies{})
	info, err := service.HistoryFieldInfo(context.Background(), entityID, "")
	if err != nil || info.Kind != StateFieldNumeric || info.Quantity.Unit == "" {
		t.Fatalf("temperature info = %#v, %v", info, err)
	}
	if _, err = service.HistoryFieldInfo(context.Background(), entityID, "/missing"); !errors.Is(
		err, ErrAutomationTriggerSource,
	) {
		t.Fatalf("uncatalogued field error = %v", err)
	}

	boolean := NewService(Stores{Reads: numericFieldReads{
		view: EntityWithState{Entity: Entity{ID: entityID, TypeID: EntityTypeBinarysensorV1}},
	}}, nil, catalog, Dependencies{})
	if info, err = boolean.HistoryFieldInfo(context.Background(), entityID, ""); err != nil ||
		info.Kind != StateFieldBoolean {
		t.Fatalf("boolean info = %#v, %v", info, err)
	}

	text := NewService(Stores{Reads: numericFieldReads{
		view: EntityWithState{Entity: Entity{ID: entityID, TypeID: EntityTypeTextsensorV1}},
	}}, nil, catalog, Dependencies{})
	if info, err = text.HistoryFieldInfo(context.Background(), entityID, ""); err != nil ||
		info.Kind != StateFieldText {
		t.Fatalf("text info = %#v, %v", info, err)
	}

	missing := NewService(Stores{Reads: numericFieldReads{err: ErrEntityNotFound}}, nil, catalog, Dependencies{})
	if _, err = missing.HistoryFieldInfo(context.Background(), entityID, ""); !errors.Is(
		err, ErrEntityNotFound,
	) {
		t.Fatalf("missing Entity error = %v", err)
	}
}
