package automations_test

import (
	"context"
	"encoding/json"
	"math"
	"strconv"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// baselineHistoryFake answers one hourly baseline read from a sample map keyed
// by bucket start and records the query it received.
type baselineHistoryFake struct {
	samples map[time.Time]float64
	queries []devices.HistoryQuery
}

func (fake *baselineHistoryFake) QueryHistory(
	_ context.Context,
	query devices.HistoryQuery,
) (devices.HistoryQueryResult, error) {
	fake.queries = append(fake.queries, query)
	buckets := make([]devices.HistorySummaryBucket, 0, devices.HistoryMaxBuckets)
	for from := query.Range.From; from.Before(query.Range.To); {
		to := from.Add(query.Bucket.Duration)
		metrics := devices.HistoryMetricValues{"sample_mean": json.RawMessage("null")}
		if value, present := fake.samples[from]; present {
			metrics["sample_mean"] = json.RawMessage(strconv.FormatFloat(value, 'f', -1, 64))
		}
		buckets = append(buckets, devices.HistorySummaryBucket{
			Range: devices.HistoryRange{From: from, To: to}, Metrics: metrics,
		})
		from = to
	}
	return devices.HistoryQueryResult{
		EntityID: query.EntityID, Range: query.Range,
		Data: devices.HistoryBucketedSummaryResult{Bucket: *query.Bucket, Buckets: buckets},
	}, nil
}

func (*baselineHistoryFake) QueryStateChanges(
	context.Context, devices.StateChangeQuery,
) (devices.StateChangeQueryResult, error) {
	return devices.StateChangeQueryResult{}, nil
}

func (*baselineHistoryFake) ReadFieldMinuteExtremes(
	context.Context, devices.FieldMinuteExtremesQuery,
) ([]devices.FieldMinuteExtreme, error) {
	return nil, nil
}

func (*baselineHistoryFake) ReadAvailabilityTimeline(
	context.Context, devices.AvailabilityTimelineQuery,
) ([]devices.AvailabilityInterval, error) {
	return nil, nil
}

const baselineEntity = "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab"

func baselineService(
	t *testing.T,
	history automations.AutomationHistory,
	location *time.Location,
) *automations.Service {
	t.Helper()
	return automations.NewService(nil, nil, automations.Dependencies{
		History: history, HouseholdLocation: location, Now: func() time.Time { return time.Now().UTC() },
	})
}

// A13: 20 daily means give the hand-computed median and spread; nine samples or
// a zero spread give no Baseline.
func TestReadBaselineMedianSpreadAndMinimumSamples(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	key := automations.BaselineKey{
		EntityID: baselineEntity, Pointer: "",
		HourStart: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC),
	}
	history := &baselineHistoryFake{samples: map[time.Time]float64{}}
	for day := 1; day <= 20; day++ {
		history.samples[key.HourStart.AddDate(0, 0, -day)] = float64(day)
	}
	baseline, exists, err := baselineService(t, history, time.UTC).ReadBaseline(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("20 daily means produced no Baseline")
	}
	if baseline.Samples != 20 || baseline.Center != 10.5 ||
		math.Abs(baseline.Spread-7.413) > 1e-12 ||
		!baseline.From.Equal(key.HourStart.AddDate(0, 0, -20)) {
		t.Fatalf("Baseline = %#v, want center 10.5 spread 7.413 from the twentieth day", baseline)
	}
	if len(history.queries) != 1 {
		t.Fatalf("Baseline reads = %d, want one", len(history.queries))
	}
	query := history.queries[0]
	if query.Field != "" || query.Bucket == nil || query.Bucket.Duration != time.Hour ||
		!query.Range.To.Equal(key.HourStart) ||
		!query.Range.From.Equal(key.HourStart.AddDate(0, 0, -30)) {
		t.Fatalf("Baseline history query = %#v", query)
	}

	nineKey := key
	nineKey.HourStart = key.HourStart.Add(time.Hour)
	nineHistory := &baselineHistoryFake{samples: map[time.Time]float64{}}
	for day := 1; day <= 9; day++ {
		nineHistory.samples[nineKey.HourStart.AddDate(0, 0, -day)] = float64(day)
	}
	if _, exists, err = baselineService(t, nineHistory, time.UTC).ReadBaseline(ctx, nineKey); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("nine daily means produced a Baseline")
	}

	zeroKey := key
	zeroKey.HourStart = key.HourStart.Add(2 * time.Hour)
	zeroHistory := &baselineHistoryFake{samples: map[time.Time]float64{}}
	for day := 1; day <= 20; day++ {
		zeroHistory.samples[zeroKey.HourStart.AddDate(0, 0, -day)] = 0
	}
	if _, exists, err = baselineService(t, zeroHistory, time.UTC).ReadBaseline(ctx, zeroKey); err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("zero spread produced a Baseline")
	}
}

// A local hour that DST skips contributes no sample; the remaining earlier days
// still form the Baseline.
func TestReadBaselineSkipsADSTGapDay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	localTarget := time.Date(2026, 3, 10, 2, 0, 0, 0, location)
	key := automations.BaselineKey{
		EntityID: baselineEntity, Pointer: "/temperature",
		HourStart: localTarget.UTC(),
	}
	history := &baselineHistoryFake{samples: map[time.Time]float64{}}
	for instant := range historyDays(key.HourStart, 30, location, 2) {
		history.samples[instant] = 10
	}
	baseline, exists, err := baselineService(t, history, location).ReadBaseline(ctx, key)
	if err != nil {
		t.Fatal(err)
	}
	if !exists || baseline.Samples != 29 {
		t.Fatalf("DST-gap Baseline = %#v exists=%t, want 29 samples", baseline, exists)
	}
}

// historyDays yields the UTC instants of one local hour on the previous days,
// omitting days where that local clock hour does not exist.
func historyDays(end time.Time, days int, location *time.Location, hour int) map[time.Time]struct{} {
	local := end.In(location)
	result := make(map[time.Time]struct{}, days)
	for offset := 1; offset <= days; offset++ {
		day := local.AddDate(0, 0, -offset)
		start := time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, location)
		if start.Hour() != hour {
			continue
		}
		result[start.UTC()] = struct{}{}
	}
	return result
}
