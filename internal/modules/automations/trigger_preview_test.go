package automations_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// previewHistory serves scripted retained evidence and records no reads.
type previewHistory struct {
	stateChanges map[string][]devices.StateChangeInterval
	minutes      map[string][]devices.FieldMinuteExtreme
	availability []devices.AvailabilityInterval
	hourly       []devices.HistorySummaryBucket
}

func (history *previewHistory) QueryHistory(
	_ context.Context, query devices.HistoryQuery,
) (devices.HistoryQueryResult, error) {
	if query.Bucket != nil &&
		query.Range.To.Sub(query.Range.From) >
			time.Duration(devices.HistoryMaxBuckets)*query.Bucket.Duration {
		return devices.HistoryQueryResult{}, &devices.HistoryQueryError{
			Code: "query_limit", Field: "result.bucket",
		}
	}
	return devices.HistoryQueryResult{
		EntityID: query.EntityID, Range: query.Range,
		Data: devices.HistoryBucketedSummaryResult{Bucket: *query.Bucket, Buckets: history.hourly},
	}, nil
}

func (history *previewHistory) QueryStateChanges(
	_ context.Context, query devices.StateChangeQuery,
) (devices.StateChangeQueryResult, error) {
	return devices.StateChangeQueryResult{
		EntityID: query.EntityID, Field: query.Field, Range: query.Range,
		Data: devices.StateChangeTimeline{Intervals: history.stateChanges[query.Field]},
	}, nil
}

func (history *previewHistory) ReadFieldMinuteExtremes(
	_ context.Context, query devices.FieldMinuteExtremesQuery,
) ([]devices.FieldMinuteExtreme, error) {
	return history.minutes[query.Field], nil
}

func (history *previewHistory) ReadAvailabilityTimeline(
	_ context.Context, _ devices.AvailabilityTimelineQuery,
) ([]devices.AvailabilityInterval, error) {
	return history.availability, nil
}

// previewFields reports one scripted catalogued field kind per pointer.
type previewFields struct {
	automations.AutomationDevices

	kinds map[string]devices.StateFieldKind
	err   error
}

func (fields previewFields) HistoryFieldInfo(
	_ context.Context, _ devices.EntityID, pointer string,
) (devices.HistoryFieldInfo, error) {
	if fields.err != nil {
		return devices.HistoryFieldInfo{}, fields.err
	}
	kind, present := fields.kinds[pointer]
	if !present {
		return devices.HistoryFieldInfo{}, devices.ErrAutomationTriggerSource
	}
	return devices.HistoryFieldInfo{Kind: kind, Quantity: devices.QuantityMetadata{Unit: "1"}}, nil
}

const previewEntity = "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab"

func previewService(
	t *testing.T,
	history *previewHistory,
	fields previewFields,
	now time.Time,
) *automations.Service {
	t.Helper()
	return automations.NewService(nil, fields, automations.Dependencies{
		History: history, ObservationRetention: 30 * 24 * time.Hour,
		HouseholdLocation: time.UTC, Now: func() time.Time { return now },
	})
}

func previewStateTrigger() automations.Trigger {
	return automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
		EntityID: previewEntity, ForSeconds: 28800,
		Comparisons: []automations.ObservationComparison{
			{Operator: automations.ComparisonEqual, Operand: json.RawMessage(`true`)},
		},
	}}
}

// A8: yes/no true intervals of 551, 501, 420, and 290 minutes with an
// eight-hour hold produce exactly the two long-enough matches.
func TestPreviewHeldStateYesNoIntervals(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(2000 * time.Minute)
	trueStretches := []int{551, 501, 420, 290}
	var intervals []devices.StateChangeInterval
	cursor := start
	appendInterval := func(value string, minutes int) {
		to := cursor.Add(time.Duration(minutes) * time.Minute)
		intervals = append(intervals, devices.StateChangeInterval{
			Range: devices.HistoryRange{From: cursor, To: to}, Known: true, Value: json.RawMessage(value),
		})
		cursor = to
	}
	appendInterval("false", 10)
	for _, minutes := range trueStretches {
		appendInterval("true", minutes)
		appendInterval("false", 20)
	}
	if cursor.Before(end) {
		intervals = append(intervals, devices.StateChangeInterval{
			Range: devices.HistoryRange{From: cursor, To: end}, Known: true, Value: json.RawMessage("false"),
		})
	}
	history := &previewHistory{stateChanges: map[string][]devices.StateChangeInterval{"": intervals}}
	service := previewService(
		t,
		history,
		previewFields{kinds: map[string]devices.StateFieldKind{"": devices.StateFieldBoolean}},
		end,
	)
	preview, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: previewStateTrigger(),
		Range:   devices.HistoryRange{From: start, To: end},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.MatchCount != 2 || len(preview.Matches) != 2 || preview.Truncated {
		t.Fatalf("preview = %#v", preview)
	}
	secondStart := start.Add(10*time.Minute + 551*time.Minute + 20*time.Minute)
	if preview.Matches[0].StartedAt != secondStart ||
		preview.Matches[0].DueAt != secondStart.Add(8*time.Hour) ||
		preview.Matches[0].EndedAt == nil {
		t.Fatalf("newest match = %#v", preview.Matches[0])
	}
	if preview.Matches[1].StartedAt != start.Add(10*time.Minute) ||
		preview.Matches[1].EndedAt == nil ||
		string(preview.Matches[1].Evidence) != "true" {
		t.Fatalf("oldest match = %#v", preview.Matches[1])
	}
}

// A9: gt uses the minute minimum, a minute with no sample continues the previous
// result, and an empty minute before any sample never matches.
func TestPreviewHeldStateNumericMinuteRules(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 11, 2, 0, 0, 0, 0, time.UTC)
	cells := []devices.FieldMinuteExtreme{
		{Start: start, Min: json.RawMessage("3"), Max: json.RawMessage("5")},
		{Start: start.Add(3 * time.Minute), Min: json.RawMessage("1"), Max: json.RawMessage("4")},
		{Start: start.Add(4 * time.Minute), Min: json.RawMessage("3"), Max: json.RawMessage("5")},
		{Start: start.Add(5 * time.Minute), Min: json.RawMessage("3"), Max: json.RawMessage("5")},
		{Start: start.Add(7 * time.Minute), Min: json.RawMessage("1"), Max: json.RawMessage("2")},
	}
	history := &previewHistory{minutes: map[string][]devices.FieldMinuteExtreme{"": cells}}
	service := previewService(
		t,
		history,
		previewFields{kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric}},
		start.Add(10*time.Minute),
	)
	trigger := automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
		EntityID: previewEntity, ForSeconds: 120,
		Comparisons: []automations.ObservationComparison{{
			Operator: automations.ComparisonGreaterThan, Operand: json.RawMessage("2"),
		}},
	}}
	preview, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: trigger, Range: devices.HistoryRange{From: start, To: start.Add(8 * time.Minute)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.MatchCount != 2 || len(preview.Matches) != 2 {
		t.Fatalf("numeric preview = %#v", preview)
	}
	if preview.Matches[0].StartedAt != start.Add(4*time.Minute) ||
		preview.Matches[0].DueAt != start.Add(6*time.Minute) ||
		preview.Matches[0].EndedAt == nil || !preview.Matches[0].EndedAt.Equal(start.Add(7*time.Minute)) {
		t.Fatalf("newest numeric match = %#v", preview.Matches[0])
	}
	if preview.Matches[1].StartedAt != start || preview.Matches[1].EndedAt == nil ||
		!preview.Matches[1].EndedAt.Equal(start.Add(3*time.Minute)) ||
		string(preview.Matches[1].Evidence) != "3" {
		t.Fatalf("oldest numeric match = %#v", preview.Matches[1])
	}
	if preview.Quantity == nil || preview.Quantity.Unit != "1" {
		t.Fatalf("quantity = %#v", preview.Quantity)
	}
}

// An omitted range defaults to the Observation retention window ending now.
func TestPreviewDefaultRangeUsesObservationRetention(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 7, 12, 34, 56, 0, time.UTC)
	service := previewService(t, &previewHistory{}, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldBoolean},
	}, now)
	preview, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: previewStateTrigger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Range.To.Equal(now.Truncate(time.Minute)) ||
		preview.Range.To.Sub(preview.Range.From) != 30*24*time.Hour {
		t.Fatalf("default range = %#v", preview.Range)
	}
	replayed, replayErr := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: previewStateTrigger(), Range: preview.Range,
	})
	if replayErr != nil {
		t.Fatalf("replay returned default range: %v", replayErr)
	}
	if !replayed.Range.From.Equal(preview.Range.From) {
		t.Fatalf("replayed range = %#v", replayed.Range)
	}
}

func TestPreviewTriggerErrorsAndTruncation(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 11, 3, 0, 0, 0, 0, time.UTC)
	history := &previewHistory{}
	service := previewService(t, history, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric},
	}, start.Add(24*time.Hour))
	rangeValue := devices.HistoryRange{From: start, To: start.Add(time.Hour)}
	check := func(trigger automations.Trigger, want error) {
		t.Helper()
		_, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
			Trigger: trigger, Range: rangeValue,
		})
		if !errors.Is(err, want) {
			t.Fatalf("error = %v, want %v", err, want)
		}
	}
	check(automations.Trigger{ID: "cron", Body: automations.CronTrigger{Expression: "* * * * *"}},
		automations.ErrPreviewUnsupportedTriggerKind)
	check(automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
		EntityID: previewEntity, ForSeconds: 60,
		Comparisons: []automations.ObservationComparison{{
			Pointer: "/missing", Operator: automations.ComparisonGreaterThan, Operand: json.RawMessage("1"),
		}},
	}}, automations.ErrPreviewUnsupportedField)
	check(automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
		EntityID:   previewEntity,
		ForSeconds: 60,
		Comparisons: []automations.ObservationComparison{
			{Operator: automations.ComparisonEqual, Operand: json.RawMessage("1")},
		},
	}}, automations.ErrPreviewUnsupportedComparison)
	_, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: previewStateTrigger(),
		Range:   devices.HistoryRange{From: start, To: start.Add(-time.Minute)},
	})
	if !errors.Is(err, automations.ErrPreviewInvalidRange) {
		t.Fatalf("invalid range error = %v", err)
	}
	for _, oneSided := range []devices.HistoryRange{
		{From: start},
		{To: start.Add(time.Hour)},
	} {
		_, oneSidedErr := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
			Trigger: previewStateTrigger(), Range: oneSided,
		})
		if !errors.Is(oneSidedErr, automations.ErrPreviewInvalidRange) {
			t.Fatalf("one-sided range error = %v", oneSidedErr)
		}
	}
}

// More than 100 completed stretches keeps 100 newest matches and sets Truncated.
func TestPreviewTruncatesNewestHundred(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC)
	var cells []devices.FieldMinuteExtreme
	for minute := range 404 {
		value := "1"
		if minute%4 < 2 {
			value = "3"
		}
		cells = append(cells, devices.FieldMinuteExtreme{
			Start: start.Add(time.Duration(minute) * time.Minute),
			Min:   json.RawMessage(value), Max: json.RawMessage(value),
		})
	}
	history := &previewHistory{minutes: map[string][]devices.FieldMinuteExtreme{"": cells}}
	service := previewService(
		t,
		history,
		previewFields{kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric}},
		start.Add(24*time.Hour),
	)
	preview, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
			EntityID: previewEntity, ForSeconds: 60,
			Comparisons: []automations.ObservationComparison{{
				Operator: automations.ComparisonGreaterThan, Operand: json.RawMessage("2"),
			}},
		}},
		Range: devices.HistoryRange{From: start, To: start.Add(404 * time.Minute)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.MatchCount != 101 || len(preview.Matches) != 100 || !preview.Truncated {
		t.Fatalf(
			"truncation = count %d len %d truncated %t",
			preview.MatchCount,
			len(preview.Matches),
			preview.Truncated,
		)
	}
	if !preview.Matches[0].StartedAt.After(preview.Matches[99].StartedAt) {
		t.Fatal("matches are not newest first")
	}
}

// Availability preview agrees with the recorded outage: unknown gaps extend one
// hold for ["unavailable","unknown"] and split seven for ["unavailable"].
func TestPreviewHeldAvailabilityMatchesOutage(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 11, 5, 0, 0, 0, 0, time.UTC)
	gaps := []time.Duration{
		5 * time.Minute,
		4 * time.Minute,
		3 * time.Minute,
		2 * time.Minute,
		time.Minute,
		30 * time.Second,
		454 * time.Second,
	}
	lengths := []time.Duration{
		2 * time.Hour,
		3 * time.Hour,
		5 * time.Hour,
		8 * time.Hour,
		12 * time.Hour,
		24 * time.Hour,
		66 * time.Hour,
	}
	var intervals []devices.AvailabilityInterval
	cursor := start
	for index, length := range lengths {
		intervals = append(intervals, devices.AvailabilityInterval{
			Range: devices.HistoryRange{From: cursor, To: cursor.Add(length)},
			Known: true, Status: devices.EntityAvailabilityUnavailable, ReasonCode: "adapter.offline",
		})
		cursor = cursor.Add(length)
		if index < len(gaps) {
			intervals = append(intervals, devices.AvailabilityInterval{
				Range: devices.HistoryRange{From: cursor, To: cursor.Add(gaps[index])},
				Known: true, Status: devices.EntityAvailabilityUnknown,
			})
			cursor = cursor.Add(gaps[index])
		}
	}
	end := cursor.Add(time.Hour)
	intervals = append(intervals, devices.AvailabilityInterval{
		Range: devices.HistoryRange{From: cursor, To: end}, Known: true, Status: devices.EntityAvailabilityAvailable,
	})
	for _, test := range []struct {
		name     string
		statuses []devices.EntityAvailabilityStatus
		want     int
	}{
		{"unavailable and unknown", []devices.EntityAvailabilityStatus{
			devices.EntityAvailabilityUnavailable, devices.EntityAvailabilityUnknown,
		}, 1},
		{"unavailable only", []devices.EntityAvailabilityStatus{devices.EntityAvailabilityUnavailable}, 7},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			history := &previewHistory{availability: intervals}
			service := previewService(t, history, previewFields{}, end)
			preview, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
				Trigger: automations.Trigger{ID: "offline", Body: automations.HeldAvailabilityTrigger{
					EntityID: previewEntity, Statuses: test.statuses, ForSeconds: 3600,
				}},
				Range: devices.HistoryRange{From: start, To: end},
			})
			if err != nil {
				t.Fatal(err)
			}
			if preview.MatchCount != test.want || len(preview.Matches) != test.want {
				t.Fatalf("availability preview = %d matches, want %d", preview.MatchCount, test.want)
			}
			if preview.Matches[0].Evidence == nil {
				t.Fatal("availability match has no evidence")
			}
		})
	}
}

// Baseline preview computes each hour from the same hourly means live admission
// uses, and evidence carries the reading, threshold, and Baseline.
func TestPreviewHeldBaselineUsesHourlyBaseline(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	end := start.Add(3 * time.Hour)
	var hourly []devices.HistorySummaryBucket
	for at := start.Add(-31 * 24 * time.Hour); at.Before(end); at = at.Add(time.Hour) {
		hourly = append(hourly, devices.HistorySummaryBucket{
			Range:   devices.HistoryRange{From: at, To: at.Add(time.Hour)},
			Metrics: devices.HistoryMetricValues{"sample_mean": json.RawMessage("10")},
		})
	}
	cells := []devices.FieldMinuteExtreme{
		{Start: start.Add(30 * time.Minute), Min: json.RawMessage("11"), Max: json.RawMessage("12")},
		{Start: start.Add(32 * time.Minute), Min: json.RawMessage("10"), Max: json.RawMessage("10")},
	}
	history := &previewHistory{
		minutes: map[string][]devices.FieldMinuteExtreme{"": cells},
		hourly:  hourly,
	}
	service := previewService(
		t,
		history,
		previewFields{kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric}},
		end,
	)
	preview, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: automations.Trigger{ID: "baseline", Body: automations.HeldBaselineTrigger{
			EntityID: previewEntity, Pointer: "", Direction: automations.BaselineAbove,
			Deviations: 2, ForSeconds: 60,
		}},
		Range: devices.HistoryRange{From: start, To: end},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.MatchCount != 1 || len(preview.Matches) != 1 {
		t.Fatalf("baseline preview = %#v", preview)
	}
	var evidence struct {
		Value     float64 `json:"value"`
		Threshold float64 `json:"threshold"`
		Baseline  struct {
			Center float64 `json:"center"`
			Spread float64 `json:"spread"`
		} `json:"baseline"`
	}
	if err = json.Unmarshal(preview.Matches[0].Evidence, &evidence); err != nil {
		t.Fatal(err)
	}
	if evidence.Value != 11 || evidence.Baseline.Center != 10 ||
		evidence.Threshold <= evidence.Baseline.Center {
		t.Fatalf("baseline evidence = %s", preview.Matches[0].Evidence)
	}
}

// A default range never exceeds the minute-extremes read bound, even when the
// configured Observation retention is longer.
func TestPreviewDefaultRangeCapsAtThirtyDays(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 7, 12, 34, 56, 0, time.UTC)
	history := &previewHistory{stateChanges: map[string][]devices.StateChangeInterval{}}
	service := automations.NewService(nil, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldBoolean},
	}, automations.Dependencies{
		History: history, ObservationRetention: 60 * 24 * time.Hour,
		HouseholdLocation: time.UTC, Now: func() time.Time { return now },
	})
	preview, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: previewStateTrigger(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Range.To.Sub(preview.Range.From) != 30*24*time.Hour {
		t.Fatalf("capped default range = %#v", preview.Range)
	}
}

// A Baseline match that still holds exactly at Range.To has no EndedAt, even
// when To is an hour boundary with no Baseline of its own yet.
func TestPreviewBaselineHeldAtRangeEndHasNoEndedAt(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	end := start.Add(time.Hour)
	var hourly []devices.HistorySummaryBucket
	for offset := 1; offset <= 20; offset++ {
		at := start.AddDate(0, 0, -offset)
		hourly = append(hourly, devices.HistorySummaryBucket{
			Range:   devices.HistoryRange{From: at, To: at.Add(time.Hour)},
			Metrics: devices.HistoryMetricValues{"sample_mean": json.RawMessage("10")},
		})
	}
	cells := []devices.FieldMinuteExtreme{{
		Start: start.Add(30 * time.Minute), Min: json.RawMessage("11"), Max: json.RawMessage("11"),
	}}
	history := &previewHistory{minutes: map[string][]devices.FieldMinuteExtreme{"": cells}, hourly: hourly}
	service := previewService(t, history, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric},
	}, end)
	preview, err := service.PreviewTrigger(context.Background(), automations.TriggerPreviewInput{
		Trigger: automations.Trigger{ID: "baseline", Body: automations.HeldBaselineTrigger{
			EntityID: previewEntity, Pointer: "", Direction: automations.BaselineAbove,
			Deviations: 2, ForSeconds: 60,
		}},
		Range: devices.HistoryRange{From: start, To: end},
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.MatchCount != 1 || preview.Matches[0].EndedAt != nil {
		t.Fatalf("range-end baseline match = %#v", preview.Matches)
	}
}
