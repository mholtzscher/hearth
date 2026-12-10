package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite/dbsqlc"
)

// ReadFieldMinuteExtremes reads one numeric field's retained one-minute rollup
// cells. The Entity type decides which field paths are numeric, exactly as the
// history summary reader does, and each returned value stays in canonical units.
func (repository *DeviceRepository) ReadFieldMinuteExtremes(
	ctx context.Context,
	read devices.FieldMinuteExtremesRead,
) ([]devices.FieldMinuteExtreme, error) {
	if err := validateFieldMinuteExtremesRead(read); err != nil {
		return nil, err
	}
	tx, err := repository.database.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin field minute extremes read: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // Rollback after commit or failure is best-effort.
	queries := repository.queries.WithTx(tx)
	typeID, err := queries.HistoryEntityType(ctx, dbsqlc.HistoryEntityTypeParams{ID: string(read.EntityID)})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, devices.ErrEntityNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("read minute extremes entity: %w", err)
	}
	stateless, err := repository.catalog.IsStateless(devices.EntityTypeID(typeID))
	if err != nil {
		return nil, fmt.Errorf("classify minute extremes entity: %w", err)
	}
	if stateless {
		return nil, &devices.HistoryQueryError{Code: historyUnsupportedSource}
	}
	if !slices.Contains(devices.HistoryRollupFields(devices.EntityTypeID(typeID)), read.Field) {
		return nil, &devices.HistoryQueryError{Code: historyInvalidQuery, Field: historySelectField}
	}
	rows, err := queries.FieldMinuteExtremeCells(ctx, dbsqlc.FieldMinuteExtremeCellsParams{
		EntityID:  string(read.EntityID),
		FieldPath: read.Field,
		FromUnix:  read.From.Unix(),
		EndUnix:   read.End.Unix(),
		RowLimit:  devices.FieldMinuteExtremesMaxRows + 1,
	})
	if err != nil {
		return nil, fmt.Errorf("read minute extremes: %w", err)
	}
	if len(rows) > devices.FieldMinuteExtremesMaxRows {
		return nil, &devices.HistoryQueryError{Code: historyQueryLimit, Field: historyRangeField}
	}
	extremes := make([]devices.FieldMinuteExtreme, len(rows))
	for index, row := range rows {
		minimum, mapErr := historyNumberFromColumn(row.MinValue)
		if mapErr != nil {
			return nil, mapErr
		}
		maximum, mapErr := historyNumberFromColumn(row.MaxValue)
		if mapErr != nil {
			return nil, mapErr
		}
		minJSON, encodeErr := minimum.Encode()
		if encodeErr != nil {
			return nil, fmt.Errorf("encode minute minimum: %w", encodeErr)
		}
		maxJSON, encodeErr := maximum.Encode()
		if encodeErr != nil {
			return nil, fmt.Errorf("encode minute maximum: %w", encodeErr)
		}
		extremes[index] = devices.FieldMinuteExtreme{
			Start: time.Unix(row.CellStart, 0).UTC(),
			Min:   minJSON,
			Max:   maxJSON,
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit field minute extremes read: %w", err)
	}
	return extremes, nil
}

// validateFieldMinuteExtremesRead checks structural reader input independently
// of the service: a canonical Entity, grid-aligned bounds and a known field path.
func validateFieldMinuteExtremesRead(read devices.FieldMinuteExtremesRead) error {
	invalid := &devices.HistoryQueryError{Code: historyInvalidQuery}
	if _, err := devices.ParseEntityID(string(read.EntityID)); err != nil {
		return invalid
	}
	aligned := func(at time.Time) bool {
		return at.Location() == time.UTC && at.Nanosecond() == 0 &&
			at.Unix()%int64(devices.HistoryRollupCellDuration/time.Second) == 0
	}
	if !aligned(read.From) || !aligned(read.End) || !read.From.Before(read.End) {
		return invalid
	}
	return nil
}

// ReadAvailabilityTimeline reads retained effective-availability transitions for
// one Entity and folds them into contiguous intervals covering the range. The
// stretch before the first retained transition is reported with Known false.
func (repository *DeviceRepository) ReadAvailabilityTimeline(
	ctx context.Context,
	query devices.AvailabilityTimelineQuery,
) ([]devices.AvailabilityInterval, error) {
	if _, err := devices.ParseEntityID(string(query.EntityID)); err != nil ||
		!query.Range.From.Before(query.Range.To) {
		return nil, &devices.HistoryQueryError{Code: historyInvalidQuery}
	}
	tx, err := repository.database.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("begin availability timeline read: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck // Rollback after commit or failure is best-effort.
	queries := repository.queries.WithTx(tx)
	if _, typeErr := queries.HistoryEntityType(
		ctx,
		dbsqlc.HistoryEntityTypeParams{ID: string(query.EntityID)},
	); errors.Is(
		typeErr,
		sql.ErrNoRows,
	) {
		return nil, devices.ErrEntityNotFound
	} else if typeErr != nil {
		return nil, fmt.Errorf("read availability timeline entity: %w", typeErr)
	}
	var seed *availabilityTransition
	seedRow, err := queries.AvailabilityTransitionSeed(ctx, dbsqlc.AvailabilityTransitionSeedParams{
		EntityID:         nullableText(string(query.EntityID)),
		BeforeObservedAt: formatTime(query.Range.From),
	})
	switch {
	case err == nil:
		transition, mapErr := availabilityTransitionFromSeed(seedRow)
		if mapErr != nil {
			return nil, mapErr
		}
		seed = &transition
	case !errors.Is(err, sql.ErrNoRows):
		return nil, fmt.Errorf("read availability timeline seed: %w", err)
	}
	rows, err := queries.AvailabilityTransitionsInRange(ctx, dbsqlc.AvailabilityTransitionsInRangeParams{
		EntityID:       nullableText(string(query.EntityID)),
		FromObservedAt: formatTime(query.Range.From),
		ToObservedAt:   formatTime(query.Range.To),
		RowLimit:       devices.AvailabilityTimelineMaxRows + 1,
	})
	if err != nil {
		return nil, fmt.Errorf("read availability timeline transitions: %w", err)
	}
	if len(rows) > devices.AvailabilityTimelineMaxRows {
		return nil, &devices.HistoryQueryError{Code: historyQueryLimit, Field: historyRangeField}
	}
	transitions := make([]availabilityTransition, len(rows))
	for index, row := range rows {
		transition, mapErr := availabilityTransitionFromRange(row)
		if mapErr != nil {
			return nil, mapErr
		}
		transitions[index] = transition
	}
	if err = tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit availability timeline read: %w", err)
	}
	return foldAvailabilityTimeline(query.Range, seed, transitions), nil
}

// foldAvailabilityTimeline closes one interval at every status or reason change
// and coalesces equal neighbors, so the result always covers the whole range
// without gaps or touching equal intervals.
func foldAvailabilityTimeline(
	window devices.HistoryRange,
	seed *availabilityTransition,
	transitions []availabilityTransition,
) []devices.AvailabilityInterval {
	intervals := make([]devices.AvailabilityInterval, 0, len(transitions)+1)
	current := devices.AvailabilityInterval{Range: devices.HistoryRange{From: window.From}}
	if seed != nil {
		current.Known = true
		current.Status = seed.status
		current.ReasonCode = seed.reasonCode
	}
	closeAt := func(at time.Time) {
		if current.Range.From.Before(at) {
			current.Range.To = at
			intervals = append(intervals, current)
		}
	}
	for _, transition := range transitions {
		if current.Known && current.Status == transition.status &&
			current.ReasonCode == transition.reasonCode {
			continue
		}
		closeAt(transition.at)
		start := current.Range.From
		if start.Before(transition.at) {
			start = transition.at
		}
		current = devices.AvailabilityInterval{
			Range: devices.HistoryRange{From: start}, Known: true,
			Status: transition.status, ReasonCode: transition.reasonCode,
		}
	}
	closeAt(window.To)
	return intervals
}
