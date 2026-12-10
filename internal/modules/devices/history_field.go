package devices

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/mholtzscher/hearth/internal/modules/household"
)

// StateFieldKind is the retained evidence one catalogued State field records.
type StateFieldKind string

const (
	// StateFieldNumeric records per-minute numeric rollups.
	StateFieldNumeric StateFieldKind = "numeric"
	// StateFieldBoolean records yes/no change intervals.
	StateFieldBoolean StateFieldKind = "boolean"
	// StateFieldText records text change intervals.
	StateFieldText StateFieldKind = "text"
)

// HistoryFieldInfo describes one catalogued State field for history consumers.
// Quantity is set only for numeric fields and is always canonical.
type HistoryFieldInfo struct {
	Kind     StateFieldKind
	Quantity QuantityMetadata
}

// HistoryFieldInfo reports the kind and canonical quantity of one catalogued
// State field on the Entity's current type. An unknown Entity stays
// [ErrEntityNotFound]; an uncatalogued field is [ErrAutomationTriggerSource].
func (service *Service) HistoryFieldInfo(
	ctx context.Context,
	entityID EntityID,
	pointer string,
) (HistoryFieldInfo, error) {
	if _, err := ParseEntityID(string(entityID)); err != nil {
		return HistoryFieldInfo{}, fmt.Errorf("%w: parse entity ID: %w", ErrAutomationTriggerSource, err)
	}
	view, err := service.stores.Reads.GetEntity(ctx, entityID)
	if err != nil {
		return HistoryFieldInfo{}, err
	}
	field, exists := BuiltinStateField(view.Entity.TypeID, pointer)
	if !exists {
		return HistoryFieldInfo{}, fmt.Errorf(
			"%w: entity %q field %q is not catalogued", ErrAutomationTriggerSource, entityID, pointer,
		)
	}
	switch numeric := field.Value.(type) {
	case NumericField:
		presenter := NewPresenter(household.UnitSystemMetric, TableConverter{})
		presentation, presentErr := presenter.field(
			numeric, json.RawMessage(view.Entity.Support), UnitsCanonical,
		)
		if presentErr != nil {
			return HistoryFieldInfo{}, presentErr
		}
		return HistoryFieldInfo{Kind: StateFieldNumeric, Quantity: presentation.metadata}, nil
	case BooleanField:
		return HistoryFieldInfo{Kind: StateFieldBoolean}, nil
	case StringField:
		return HistoryFieldInfo{Kind: StateFieldText}, nil
	default:
		return HistoryFieldInfo{}, fmt.Errorf(
			"%w: entity %q field %q has unsupported kind", ErrAutomationTriggerSource, entityID, pointer,
		)
	}
}
