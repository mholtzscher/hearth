package devices

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

const (
	// FieldMinuteExtremesMaxRows bounds the rollup cells one minute-extremes
	// read returns. A thirty-day range is 43,200 minutes, so the full retained
	// Observation window fits; a wider range is a query_limit failure.
	FieldMinuteExtremesMaxRows = 43_200
	// AvailabilityTimelineMaxRows bounds the retained transitions one
	// availability timeline read consumes. Availability changes in bursts, not
	// per minute, so a full retained window stays far below this bound.
	AvailabilityTimelineMaxRows = 10_000
)

// FieldMinuteExtremesQuery reads retained one-minute rollup cells of one
// numeric field. Range.From must lie on the rollup cell grid; the final cell
// containing Range.To is included whole.
type FieldMinuteExtremesQuery struct {
	EntityID EntityID
	// Field is "" or a catalogued numeric field path.
	Field string
	Range HistoryRange
}

// FieldMinuteExtreme is one cell that holds at least one sample. Values are
// canonical units and preserve integer encoding.
type FieldMinuteExtreme struct {
	Start    time.Time
	Min, Max json.RawMessage
}

// FieldMinuteExtremesRead is one validated minute-extremes read. End is the cell
// boundary at or after the requested end, so the final cell is read whole.
type FieldMinuteExtremesRead struct {
	EntityID EntityID
	Field    string
	From     time.Time // on the cell grid
	End      time.Time // the cell boundary at or after the requested To
}

// FieldMinuteExtremesReader returns the non-empty one-minute cells of one
// numeric field in ascending Start order from one read snapshot. It returns
// ErrEntityNotFound for an unknown Entity, and a HistoryQueryError with code
// query_limit when the read exceeds FieldMinuteExtremesMaxRows.
type FieldMinuteExtremesReader interface {
	ReadFieldMinuteExtremes(context.Context, FieldMinuteExtremesRead) ([]FieldMinuteExtreme, error)
}

// AvailabilityTimelineQuery reads effective Entity availability over a range.
type AvailabilityTimelineQuery struct {
	EntityID EntityID
	Range    HistoryRange
}

// AvailabilityInterval is one stretch of one effective status. Known is false
// before the first retained transition; Status and ReasonCode are then empty.
type AvailabilityInterval struct {
	Range      HistoryRange
	Known      bool
	Status     EntityAvailabilityStatus
	ReasonCode string
}

// AvailabilityTimelineReader returns contiguous effective-availability
// intervals covering the requested range from one read snapshot. It returns
// ErrEntityNotFound for an unknown Entity and a HistoryQueryError with code
// query_limit when the read exceeds AvailabilityTimelineMaxRows.
type AvailabilityTimelineReader interface {
	ReadAvailabilityTimeline(context.Context, AvailabilityTimelineQuery) ([]AvailabilityInterval, error)
}

// ReadFieldMinuteExtremes reads one numeric field's retained one-minute rollup
// cells. Callers map HistoryQueryError codes to their transport vocabulary;
// query_limit means the range is wider than the row bound.
func (service *Service) ReadFieldMinuteExtremes(
	ctx context.Context,
	query FieldMinuteExtremesQuery,
) ([]FieldMinuteExtreme, error) {
	read, err := prepareFieldMinuteExtremes(query, service.dependencies.Now())
	if err != nil {
		return nil, err
	}
	if service.stores.FieldMinuteExtremes == nil {
		return nil, errors.New("field minute extremes reader not configured")
	}
	return service.stores.FieldMinuteExtremes.ReadFieldMinuteExtremes(ctx, read)
}

// ReadAvailabilityTimeline reads effective availability over a range. The
// returned intervals are contiguous and cover the range; the stretch before the
// first retained transition is reported with Known false.
func (service *Service) ReadAvailabilityTimeline(
	ctx context.Context,
	query AvailabilityTimelineQuery,
) ([]AvailabilityInterval, error) {
	if err := prepareAvailabilityTimeline(query, service.dependencies.Now()); err != nil {
		return nil, err
	}
	if service.stores.AvailabilityTimeline == nil {
		return nil, errors.New("availability timeline reader not configured")
	}
	return service.stores.AvailabilityTimeline.ReadAvailabilityTimeline(ctx, query)
}

func prepareFieldMinuteExtremes(query FieldMinuteExtremesQuery, now time.Time) (FieldMinuteExtremesRead, error) {
	read := FieldMinuteExtremesRead{EntityID: query.EntityID, Field: query.Field}
	if _, err := ParseEntityID(string(query.EntityID)); err != nil {
		return read, historyError("invalid_query", "entity_id")
	}
	if query.Range.From.Location() != time.UTC || query.Range.To.Location() != time.UTC ||
		!query.Range.From.Before(query.Range.To) || query.Range.To.After(now) ||
		!onHistoryCellGrid(query.Range.From) {
		return read, historyError("invalid_query", "range")
	}
	if !historyFieldPattern.MatchString(query.Field) {
		return read, historyError("invalid_query", "select_field")
	}
	read.From = query.Range.From
	read.End = query.Range.To.Truncate(HistoryRollupCellDuration)
	if read.End.Before(query.Range.To) {
		read.End = read.End.Add(HistoryRollupCellDuration)
	}
	return read, nil
}

func prepareAvailabilityTimeline(query AvailabilityTimelineQuery, now time.Time) error {
	if _, err := ParseEntityID(string(query.EntityID)); err != nil {
		return historyError("invalid_query", "entity_id")
	}
	if query.Range.From.Location() != time.UTC || query.Range.To.Location() != time.UTC ||
		!query.Range.From.Before(query.Range.To) || query.Range.To.After(now) {
		return historyError("invalid_query", "range")
	}
	return nil
}
