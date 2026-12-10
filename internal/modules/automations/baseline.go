package automations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// Baseline is the usual level of one numeric State field for one
// household-local hour, derived from earlier retained days.
type Baseline struct {
	HourStart time.Time // UTC instant of the household-local hour it applies to
	Center    float64   // median of the samples, canonical unit
	Spread    float64   // max(1.4826 * median absolute deviation, 0.02 * |Center|)
	Samples   int       // earlier days that had a mean for this hour
	From      time.Time // start of the earliest day used
}

const (
	// BaselineMinimumSamples is the fewest earlier days a Baseline needs.
	BaselineMinimumSamples = 10
	// BaselineMaximumDays bounds how far back samples are read.
	BaselineMaximumDays = 30
	// baselineCacheMaxAge bounds how long the Service reuses one computed Baseline.
	baselineCacheMaxAge = 2 * time.Hour
)

const (
	baselineMedianDivisor = 2
	baselineMADScale      = 1.4826
	baselineRelativeFloor = 0.02
	baselineNullMetric    = "null"
)

// BaselineKey identifies the Baseline one Trigger evaluation needs.
type BaselineKey struct {
	EntityID  devices.EntityID
	Pointer   string
	HourStart time.Time
}

// BaselineEvidence records one prepared Baseline, including a prepared absence.
type BaselineEvidence struct {
	Baseline Baseline
	Exists   bool
}

// Baselines carries the Baselines one admission transaction was prepared for.
// A present key with Exists false records that no Baseline exists for it.
type Baselines map[BaselineKey]BaselineEvidence

// BaselineHourStart returns the UTC instant of the household-local hour
// containing at. A repeated autumn hour resolves to one deterministic instant,
// because [time.Date] is a pure function of the local clock fields.
func BaselineHourStart(at time.Time, location *time.Location) time.Time {
	local := at.In(location)
	start := time.Date(local.Year(), local.Month(), local.Day(), local.Hour(), 0, 0, 0, location)
	return start.UTC()
}

// baselineCacheEntry is one cached Baseline read, including a prepared absence.
type baselineCacheEntry struct {
	baseline Baseline
	exists   bool
	readAt   time.Time
}

// ReadBaseline computes or returns the cached Baseline for key.
// The second result is false when the Baseline does not exist.
func (service *Service) ReadBaseline(ctx context.Context, key BaselineKey) (Baseline, bool, error) {
	if err := validateBaselineKey(key); err != nil {
		return Baseline{}, false, err
	}
	if service.history == nil {
		return Baseline{}, false, errors.New("automation Baseline history source is unavailable")
	}
	now := service.dependencies.Now().UTC()
	service.baselineMutex.Lock()
	entry, cached := service.baselineCache[key]
	service.baselineMutex.Unlock()
	if cached && now.Sub(entry.readAt) < baselineCacheMaxAge {
		return entry.baseline, entry.exists, nil
	}
	baseline, exists, err := service.computeBaseline(ctx, key)
	if err != nil {
		return Baseline{}, false, err
	}
	service.baselineMutex.Lock()
	service.baselineCache[key] = baselineCacheEntry{baseline: baseline, exists: exists, readAt: now}
	for cachedKey, cachedEntry := range service.baselineCache {
		if now.Sub(cachedEntry.readAt) >= baselineCacheMaxAge {
			delete(service.baselineCache, cachedKey)
		}
	}
	service.baselineMutex.Unlock()
	return baseline, exists, nil
}

func validateBaselineKey(key BaselineKey) error {
	if _, err := devices.ParseEntityID(string(key.EntityID)); err != nil {
		return fmt.Errorf("%w: Baseline entity: %w", ErrInvalidAutomation, err)
	}
	if !validBaselinePointer(key.Pointer) {
		return fmt.Errorf("%w: Baseline value_pointer is not a catalogued numeric field", ErrInvalidAutomation)
	}
	if key.HourStart.IsZero() || key.HourStart.Nanosecond() != 0 {
		return fmt.Errorf("%w: Baseline hour must be a whole local hour", ErrInvalidAutomation)
	}
	return nil
}

// validBaselinePointer accepts the empty scalar pointer or one lower-case
// catalogued field path, matching the Devices history field contract.
func validBaselinePointer(pointer string) bool {
	if pointer == "" {
		return true
	}
	if len(pointer) < 2 || pointer[0] != '/' || len(pointer) > 256 {
		return false
	}
	for index := 1; index < len(pointer); index++ {
		character := pointer[index]
		if (character >= 'a' && character <= 'z') ||
			(index > 1 && ((character >= '0' && character <= '9') || character == '_')) {
			continue
		}
		return false
	}
	return true
}

// baselineFromBuckets computes one Baseline from already-read hourly means.
// Preview reuses one read for every hour in a range; live admission uses the
// same sample, median, spread, and absence rules.
func baselineFromBuckets(
	key BaselineKey,
	buckets []devices.HistorySummaryBucket,
	location *time.Location,
) (Baseline, bool, error) {
	local := key.HourStart.In(location)
	_, expected := baselineExpectedHours(local, local.Hour(), location)
	samples, err := baselineSamples(buckets, expected)
	if err != nil {
		return Baseline{}, false, err
	}
	baseline, exists := baselineFromSamples(key, samples)
	return baseline, exists, nil
}

// computeBaseline reads one sample_mean per earlier local day at the key's hour.
// A local hour that DST skips contributes no sample; a repeated hour contributes
// the one instant [time.Date] selects for that local clock hour.
func (service *Service) computeBaseline(ctx context.Context, key BaselineKey) (Baseline, bool, error) {
	location := service.dependencies.HouseholdLocation
	if location == nil {
		return Baseline{}, false, errors.New("household location is required to compute a Baseline")
	}
	local := key.HourStart.In(location)
	earliest, expected := baselineExpectedHours(local, local.Hour(), location)
	if len(expected) == 0 || !earliest.Before(key.HourStart) {
		return Baseline{}, false, nil
	}
	result, err := service.history.QueryHistory(ctx, devices.HistoryQuery{
		EntityID: key.EntityID,
		Range:    devices.HistoryRange{From: earliest, To: key.HourStart},
		Field:    key.Pointer,
		Metrics:  map[string]devices.HistoryMetric{"sample_mean": devices.HistorySampleMean{}},
		Bucket:   &devices.HistoryBucket{Duration: time.Hour, Alignment: "range_start"},
	})
	if err != nil {
		return Baseline{}, false, fmt.Errorf("read Baseline history: %w", err)
	}
	bucketed, ok := result.Data.(devices.HistoryBucketedSummaryResult)
	if !ok {
		return Baseline{}, false, errors.New("Baseline history returned a summary instead of hourly buckets")
	}
	samples, err := baselineSamples(bucketed.Buckets, expected)
	if err != nil {
		return Baseline{}, false, err
	}
	baseline, exists := baselineFromSamples(key, samples)
	return baseline, exists, nil
}

// baselineExpectedHours returns the earliest instant and every earlier-day
// instant of one local clock hour, omitting days where DST skips the hour.
func baselineExpectedHours(
	local time.Time,
	hour int,
	location *time.Location,
) (time.Time, map[time.Time]struct{}) {
	expected := make(map[time.Time]struct{}, BaselineMaximumDays)
	var earliest time.Time
	for offset := BaselineMaximumDays; offset >= 1; offset-- {
		day := local.AddDate(0, 0, -offset)
		start := time.Date(day.Year(), day.Month(), day.Day(), hour, 0, 0, 0, location)
		if start.Hour() != hour || start.Minute() != 0 || start.Second() != 0 {
			continue
		}
		instant := start.UTC()
		if !baselineOnHistoryGrid(instant) {
			continue
		}
		expected[instant] = struct{}{}
		if earliest.IsZero() || instant.Before(earliest) {
			earliest = instant
		}
	}
	return earliest, expected
}

func baselineSamples(
	buckets []devices.HistorySummaryBucket,
	expected map[time.Time]struct{},
) ([]baselineSample, error) {
	samples := make([]baselineSample, 0, len(expected))
	for _, bucket := range buckets {
		if _, wanted := expected[bucket.Range.From]; !wanted {
			continue
		}
		raw, present := bucket.Metrics["sample_mean"]
		if !present || string(raw) == baselineNullMetric {
			continue
		}
		value, err := baselineNumber(raw)
		if err != nil {
			return nil, err
		}
		samples = append(samples, baselineSample{at: bucket.Range.From, value: value})
	}
	return samples, nil
}

func baselineFromSamples(key BaselineKey, samples []baselineSample) (Baseline, bool) {
	if len(samples) < BaselineMinimumSamples {
		return Baseline{}, false
	}
	values := make([]float64, len(samples))
	from := samples[0].at
	for index, sample := range samples {
		values[index] = sample.value
		if sample.at.Before(from) {
			from = sample.at
		}
	}
	center := baselineMedian(values)
	deviations := make([]float64, len(values))
	for index, value := range values {
		deviations[index] = math.Abs(value - center)
	}
	spread := math.Max(baselineMADScale*baselineMedian(deviations), baselineRelativeFloor*math.Abs(center))
	if !isFinite(center) || !isFinite(spread) || spread == 0 {
		return Baseline{}, false
	}
	return Baseline{
		HourStart: key.HourStart, Center: center, Spread: spread, Samples: len(values), From: from,
	}, true
}

type baselineSample struct {
	at    time.Time
	value float64
}

func baselineNumber(raw json.RawMessage) (float64, error) {
	value, err := strconv.ParseFloat(string(raw), 64)
	if err != nil || !isFinite(value) {
		return 0, errors.New("Baseline history sample is not a finite number")
	}
	return value, nil
}

func baselineMedian(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := slices.Clone(values)
	slices.Sort(sorted)
	middle := len(sorted) / baselineMedianDivisor
	if len(sorted)%baselineMedianDivisor == 1 {
		return sorted[middle]
	}
	return (sorted[middle-1] + sorted[middle]) / baselineMedianDivisor
}

func isFinite(value float64) bool {
	return !math.IsNaN(value) && !math.IsInf(value, 0)
}

func baselineOnHistoryGrid(at time.Time) bool {
	return at.Nanosecond() == 0 && at.Unix()%60 == 0
}

// readBaselines prepares every key for one admission attempt, reusing the cache.
func (service *Service) readBaselines(ctx context.Context, keys []BaselineKey) (Baselines, error) {
	baselines := make(Baselines, len(keys))
	for _, key := range keys {
		if _, prepared := baselines[key]; prepared {
			continue
		}
		baseline, exists, err := service.ReadBaseline(ctx, key)
		if err != nil {
			return nil, err
		}
		baselines[key] = BaselineEvidence{Baseline: baseline, Exists: exists}
	}
	return baselines, nil
}
