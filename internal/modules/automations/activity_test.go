package automations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

const activityAutomationID = "aut_01980000-0000-7000-8000-000000000001"

type historyReader struct {
	automations.Repository

	reads []automations.ListHistoryParams
	err   error
}

func (reader *historyReader) ListHistory(
	_ context.Context, params automations.ListHistoryParams,
) (automations.HistoryPage, error) {
	reader.reads = append(reader.reads, params)
	return automations.HistoryPage{}, reader.err
}

// Invalid filters and incomplete cursors must never fall back to an unfiltered first page.
func TestListHistoryRejectsInvalidReadsBeforeStorage(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	id := "arn_01980000-0000-7000-8000-000000000002"
	tests := []struct {
		name   string
		scope  automations.AutomationID
		filter automations.ActivityFilter
		limit  int
		before *time.Time
		id     *string
	}{
		{name: "invalid automation", scope: "bad", filter: "all"},
		{name: "plain invalid automation", scope: "bad"},
		{name: "plain negative limit", scope: activityAutomationID, limit: -1},
		{name: "plain missing time", scope: activityAutomationID, id: &id},
		{name: "plain missing ID", scope: activityAutomationID, before: &at},
		{name: "unknown filter", scope: activityAutomationID, filter: "failed"},
		{name: "negative limit", scope: activityAutomationID, filter: "all", limit: -1},
		{name: "oversized limit", scope: activityAutomationID, filter: "all", limit: 201},
		{name: "missing time", scope: activityAutomationID, filter: "all", id: &id},
		{name: "missing ID", scope: activityAutomationID, filter: "all", before: &at},
		{name: "zero time", scope: activityAutomationID, filter: "all", before: new(time.Time), id: &id},
		{name: "empty ID", scope: activityAutomationID, filter: "all", before: &at, id: new(string)},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			reader := &historyReader{}
			service := automations.NewService(reader, nil, automations.Dependencies{})
			_, err := service.ListHistory(t.Context(), automations.ListHistoryParams{
				AutomationID:     test.scope,
				Limit:            test.limit,
				BeforeRecordedAt: test.before,
				BeforeID:         test.id,
				Filter:           test.filter,
			})
			if !errors.Is(err, automations.ErrInvalidAutomation) || len(reader.reads) != 0 {
				t.Fatalf("error = %v, reads = %v; want invalid automation without reads", err, reader.reads)
			}
		})
	}
}

// The service resolves omitted limits without losing the selected filter or keyset.
func TestListHistoryScopesReadsAndPreservesStorageErrors(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 2, 12, 0, 0, 0, time.UTC)
	id := "ask_01980000-0000-7000-8000-000000000002"
	tests := []struct {
		filter    automations.ActivityFilter
		limit     int
		wantLimit int
		before    *time.Time
		id        *string
	}{
		{wantLimit: 50},
		// Plain history accepts any paired keyset position, including zero values.
		{limit: 1, wantLimit: 1, before: new(time.Time), id: new(string)},
		{filter: "all", wantLimit: 50},
		{filter: "problems", limit: 200, wantLimit: 200, before: &at, id: &id},
		{filter: "completed", limit: 1, wantLimit: 1},
		{filter: "skipped", wantLimit: 50},
		{filter: "running", wantLimit: 50},
	}
	for _, test := range tests {
		name := string(test.filter)
		if name == "" {
			name = "plain"
			if test.before != nil {
				name = "plain continuation"
			}
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			reader := &historyReader{err: errors.New("history unavailable")}
			service := automations.NewService(reader, nil, automations.Dependencies{})
			params := automations.ListHistoryParams{
				AutomationID:     activityAutomationID,
				Limit:            test.limit,
				BeforeRecordedAt: test.before,
				BeforeID:         test.id,
				Filter:           test.filter,
			}
			_, err := service.ListHistory(t.Context(), params)
			if !errors.Is(err, reader.err) {
				t.Fatalf("error = %v, want %v", err, reader.err)
			}
			params.Limit = test.wantLimit
			if len(reader.reads) != 1 || reader.reads[0] != params {
				t.Fatalf("reads = %+v, want one read with %+v", reader.reads, params)
			}
		})
	}
}
