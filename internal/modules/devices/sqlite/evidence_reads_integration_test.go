//go:build integration

package sqlite //nolint:testpackage // The reads use package-owned SQL and fixtures.

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// TestReadFieldMinuteExtremesCovers30DaysAndBoundsTheRead protects A7: one
// entry per rollup cell with samples, integer extrema preserved, canonical
// units, and a row limit that admits a 30-day window.
func TestReadFieldMinuteExtremesCovers30DaysAndBoundsTheRead(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	brightness := validDomainRegistration()
	brightness.BindingKey = "office-brightness"
	brightness.Device.Name = "Office brightness"
	brightness.Device.ExternalID = nil
	brightness.Entities = []devices.EntityDescriptor{{
		Key: "brightness", ExternalID: "light.office.brightness", Name: "Brightness",
		TypeID:  devices.EntityTypeBrightnessV1,
		Support: devices.EntitySupport(`{"state":{},"operations":{"set":{}}}`),
	}}
	binding, err := f.service.Register(context.Background(), "simulator", testRuntimeID, brightness)
	if err != nil {
		t.Fatal(err)
	}
	entityID := binding.Entities[0].EntityID

	cellCount := devices.FieldMinuteExtremesMaxRows + 1
	start := f.at.Add(-31 * 24 * time.Hour).Truncate(time.Minute)
	seedRollupCells(t, f.database, entityID, start, cellCount)

	extremes, err := f.service.ReadFieldMinuteExtremes(context.Background(), devices.FieldMinuteExtremesQuery{
		EntityID: entityID,
		Field:    "",
		Range: devices.HistoryRange{
			From: start,
			To:   start.Add(time.Duration(devices.FieldMinuteExtremesMaxRows) * time.Minute),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(extremes) != devices.FieldMinuteExtremesMaxRows {
		t.Fatalf("extremes = %d, want %d", len(extremes), devices.FieldMinuteExtremesMaxRows)
	}
	if !extremes[0].Start.Equal(start) || string(extremes[0].Min) != "0" || string(extremes[0].Max) != "1" {
		t.Fatalf("first extreme = %#v, want start %v, min 0, max 1", extremes[0], start)
	}
	last := extremes[len(extremes)-1]
	if want := start.Add(time.Duration(cellCount-2) * time.Minute); !last.Start.Equal(want) {
		t.Fatalf("last start = %v, want %v", last.Start, want)
	}
	if string(last.Min) != strconv.Itoa(cellCount-2) || string(last.Max) != strconv.Itoa(cellCount-1) {
		t.Fatalf("last extreme = %s..%s, want integer encoding", last.Min, last.Max)
	}

	_, err = f.service.ReadFieldMinuteExtremes(context.Background(), devices.FieldMinuteExtremesQuery{
		EntityID: entityID,
		Field:    "",
		Range: devices.HistoryRange{
			From: start,
			To:   start.Add(time.Duration(cellCount) * time.Minute),
		},
	})
	var queryErr *devices.HistoryQueryError
	if !errors.As(err, &queryErr) || queryErr.Code != "query_limit" {
		t.Fatalf("overflow error = %v, want query_limit", err)
	}

	// A retained cell with no numeric sample is not an entry.
	emptyStart := start.Add(100 * time.Minute)
	if _, err = f.database.Exec(`
		UPDATE observation_rollups SET sample_count = 0, min_value = NULL, max_value = NULL, sum_value = '0'
		WHERE entity_id = ? AND field_path = '' AND cell_start = ?`,
		string(entityID), emptyStart.Unix(),
	); err != nil {
		t.Fatal(err)
	}
	window, err := f.service.ReadFieldMinuteExtremes(context.Background(), devices.FieldMinuteExtremesQuery{
		EntityID: entityID,
		Field:    "",
		Range: devices.HistoryRange{
			From: emptyStart.Add(-time.Minute),
			To:   emptyStart.Add(2 * time.Minute),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(window) != 2 || !window[0].Start.Equal(emptyStart.Add(-time.Minute)) ||
		!window[1].Start.Equal(emptyStart.Add(time.Minute)) {
		t.Fatalf("cells with samples around an empty minute = %#v", window)
	}
}

func TestReadFieldMinuteExtremesRejectsUnknownAndUnsupportedInputs(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	from := f.at.Add(-time.Hour).Truncate(time.Minute)
	window := devices.HistoryRange{From: from, To: from.Add(time.Hour)}
	_, err := f.service.ReadFieldMinuteExtremes(context.Background(), devices.FieldMinuteExtremesQuery{
		EntityID: "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab", Range: window,
	})
	if !errors.Is(err, devices.ErrEntityNotFound) {
		t.Fatalf("unknown entity error = %v, want entity not found", err)
	}
	_, err = f.service.ReadFieldMinuteExtremes(context.Background(), devices.FieldMinuteExtremesQuery{
		EntityID: f.entityID, Field: "/missing", Range: window,
	})
	var queryErr *devices.HistoryQueryError
	if !errors.As(err, &queryErr) || queryErr.Code != "invalid_query" || queryErr.Field != "select_field" {
		t.Fatalf("unsupported field error = %v, want invalid_query/select_field", err)
	}
	_, err = f.service.ReadFieldMinuteExtremes(context.Background(), devices.FieldMinuteExtremesQuery{
		EntityID: f.entityID,
		Range:    devices.HistoryRange{From: from.Add(time.Second), To: from.Add(time.Hour)},
	})
	if !errors.As(err, &queryErr) || queryErr.Code != "invalid_query" || queryErr.Field != "range" {
		t.Fatalf("unaligned range error = %v, want invalid_query/range", err)
	}
}

// TestReadAvailabilityTimelineFoldsContiguousIntervals protects A7: contiguous
// intervals cover the range and the stretch before the first retained
// transition is unknown.
func TestReadAvailabilityTimelineFoldsContiguousIntervals(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	unknownAt := f.at.Add(-30 * time.Minute)
	unavailableAt := f.at.Add(-20 * time.Minute)
	availableAt := f.at.Add(-10 * time.Minute)
	seedHealthTransition(t, f.database, f.entityID, unknownAt, "unknown", "core", "hearth.awaiting_entity_report")
	seedHealthTransition(
		t,
		f.database,
		f.entityID,
		unavailableAt,
		"unavailable",
		"adapter_health",
		"adapter.simulator.offline",
	)
	seedHealthTransition(t, f.database, f.entityID, availableAt, "available", "entity_report", "")

	window := devices.HistoryRange{From: f.at.Add(-35 * time.Minute), To: f.at.Add(-5 * time.Minute)}
	intervals, err := f.service.ReadAvailabilityTimeline(context.Background(), devices.AvailabilityTimelineQuery{
		EntityID: f.entityID, Range: window,
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []devices.AvailabilityInterval{
		{Range: devices.HistoryRange{From: window.From, To: unknownAt}},
		{Range: devices.HistoryRange{From: unknownAt, To: unavailableAt}, Known: true,
			Status: devices.EntityAvailabilityUnknown, ReasonCode: "hearth.awaiting_entity_report"},
		{Range: devices.HistoryRange{From: unavailableAt, To: availableAt}, Known: true,
			Status: devices.EntityAvailabilityUnavailable, ReasonCode: "adapter.simulator.offline"},
		{Range: devices.HistoryRange{From: availableAt, To: window.To}, Known: true,
			Status: devices.EntityAvailabilityAvailable},
	}
	assertAvailabilityIntervals(t, intervals, want)

	// A seed before the range makes the opening stretch known without a gap.
	seeded, err := f.service.ReadAvailabilityTimeline(context.Background(), devices.AvailabilityTimelineQuery{
		EntityID: f.entityID,
		Range:    devices.HistoryRange{From: unavailableAt.Add(time.Minute), To: availableAt.Add(time.Minute)},
	})
	if err != nil {
		t.Fatal(err)
	}
	wantSeeded := []devices.AvailabilityInterval{
		{Range: devices.HistoryRange{From: unavailableAt.Add(time.Minute), To: availableAt}, Known: true,
			Status: devices.EntityAvailabilityUnavailable, ReasonCode: "adapter.simulator.offline"},
		{Range: devices.HistoryRange{From: availableAt, To: availableAt.Add(time.Minute)}, Known: true,
			Status: devices.EntityAvailabilityAvailable},
	}
	assertAvailabilityIntervals(t, seeded, wantSeeded)
}

func TestReadAvailabilityTimelineReportsUnknownWithoutRetainedTransitions(t *testing.T) {
	t.Parallel()
	f := newProjectionFixture(t)
	window := devices.HistoryRange{From: f.at.Add(-2 * time.Hour), To: f.at.Add(-time.Hour)}
	intervals, err := f.service.ReadAvailabilityTimeline(context.Background(), devices.AvailabilityTimelineQuery{
		EntityID: f.entityID, Range: window,
	})
	if err != nil {
		t.Fatal(err)
	}
	assertAvailabilityIntervals(t, intervals, []devices.AvailabilityInterval{{Range: window}})
	_, err = f.service.ReadAvailabilityTimeline(context.Background(), devices.AvailabilityTimelineQuery{
		EntityID: "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab", Range: window,
	})
	if !errors.Is(err, devices.ErrEntityNotFound) {
		t.Fatalf("unknown entity error = %v, want entity not found", err)
	}
}

func seedRollupCells(
	t *testing.T,
	database *sql.DB,
	entityID devices.EntityID,
	start time.Time,
	count int,
) {
	t.Helper()
	tx, err := database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	statement, err := tx.Prepare(`
		INSERT INTO observation_rollups (
			entity_id, field_path, cell_start, sample_count, null_count, invalid_count,
			sum_value, min_value, max_value
		) VALUES (?, '', ?, 1, 0, 0, ?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = statement.Close() }()
	for index := range count {
		cellStart := start.Unix() + int64(index)*60
		if _, err = statement.Exec(
			string(entityID), cellStart, strconv.Itoa(index), index, index+1,
		); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func seedHealthTransition(
	t *testing.T,
	database *sql.DB,
	entityID devices.EntityID,
	at time.Time,
	status, source, reason string,
) {
	t.Helper()
	var reasonValue any
	if reason != "" {
		reasonValue = reason
	}
	if _, err := database.Exec(`
		INSERT INTO health_transitions (
			resource_kind, adapter_id, entity_id, status, source, reason_code, observed_at
		) VALUES ('entity', 'simulator', ?, ?, ?, ?, ?)`,
		string(entityID), status, source, reasonValue, formatTime(at),
	); err != nil {
		t.Fatal(err)
	}
}

func assertAvailabilityIntervals(
	t *testing.T,
	got, want []devices.AvailabilityInterval,
) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("intervals = %d, want %d: %#v", len(got), len(want), got)
	}
	for index := range want {
		if !got[index].Range.From.Equal(want[index].Range.From) ||
			!got[index].Range.To.Equal(want[index].Range.To) ||
			got[index].Known != want[index].Known ||
			got[index].Status != want[index].Status ||
			got[index].ReasonCode != want[index].ReasonCode {
			t.Fatalf("interval %d = %#v, want %#v", index, got[index], want[index])
		}
	}
}
