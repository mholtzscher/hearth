package automations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// TriggerPreviewMaxMatches bounds the matches one preview returns.
const TriggerPreviewMaxMatches = 100

const (
	previewReasonCodeKey = "reason_code"
	previewValueKey      = "value"
)

// TriggerPreviewInput asks what one unsaved hold Trigger would have done.
type TriggerPreviewInput struct {
	Trigger Trigger
	Range   devices.HistoryRange // defaults to the Observation retention window ending now
}

// TriggerPreviewMatch is one hold that would have completed.
type TriggerPreviewMatch struct {
	StartedAt time.Time
	DueAt     time.Time
	EndedAt   *time.Time      // nil when the match still held at Range.To
	Evidence  json.RawMessage // the value, status, or reading and Baseline at DueAt
}

// TriggerPreview is an estimate from retained evidence, not a replay of admission.
type TriggerPreview struct {
	Range        devices.HistoryRange
	EvidenceFrom time.Time
	MatchCount   int
	Matches      []TriggerPreviewMatch // newest first, at most TriggerPreviewMaxMatches
	Truncated    bool
	// Quantity is the canonical field metadata for a numeric Trigger field.
	Quantity *devices.QuantityMetadata
}

// PreviewTrigger replays one unsaved hold Trigger over retained history.
func (service *Service) PreviewTrigger(
	ctx context.Context,
	input TriggerPreviewInput,
) (TriggerPreview, error) {
	trigger, err := normalizeAutomationTriggerValue(input.Trigger)
	if err != nil {
		return TriggerPreview{}, fmt.Errorf("%w: %w", ErrPreviewInvalidTrigger, err)
	}
	switch trigger.Body.(type) {
	case HeldStateTrigger, HeldBaselineTrigger, HeldAvailabilityTrigger:
	case ObservationTrigger, EntityEventTrigger, CronTrigger:
		return TriggerPreview{}, ErrPreviewUnsupportedTriggerKind
	default:
		return TriggerPreview{}, ErrPreviewUnsupportedTriggerKind
	}
	window, err := service.previewRange(input.Range)
	if err != nil {
		return TriggerPreview{}, err
	}
	windows := previewWindows{
		ctx: ctx, rangeValue: window, deviceID: trigger.EntityID(),
	}
	var preview TriggerPreview
	switch body := trigger.Body.(type) {
	case HeldStateTrigger:
		preview, err = service.previewHeldState(windows, body)
	case HeldBaselineTrigger:
		preview, err = service.previewHeldBaseline(windows, body)
	case HeldAvailabilityTrigger:
		preview, err = service.previewHeldAvailability(windows, body)
	case ObservationTrigger, EntityEventTrigger, CronTrigger:
		return TriggerPreview{}, ErrPreviewUnsupportedTriggerKind
	default:
		return TriggerPreview{}, ErrPreviewUnsupportedTriggerKind
	}
	if err != nil {
		return TriggerPreview{}, err
	}
	preview.Range = window
	return preview, nil
}

type previewWindows struct {
	ctx        context.Context
	rangeValue devices.HistoryRange
	deviceID   devices.EntityID
}

func (service *Service) previewRange(requested devices.HistoryRange) (devices.HistoryRange, error) {
	retention := service.dependencies.ObservationRetention
	if retention <= 0 {
		return devices.HistoryRange{}, errors.New("automation Observation retention is not configured")
	}
	now := service.dependencies.Now().UTC()
	if requested.From.IsZero() || requested.To.IsZero() {
		to := now.Truncate(time.Minute)
		return devices.HistoryRange{From: to.Add(-retention), To: to}, nil
	}
	from, to := requested.From.UTC(), requested.To.UTC()
	if !from.Before(to) || to.After(now) || from.Before(now.Add(-retention)) {
		return devices.HistoryRange{}, ErrPreviewInvalidRange
	}
	return devices.HistoryRange{From: from, To: to}, nil
}

//nolint:gocognit // The closed comparison and field-kind matrix stays explicit here.
func (service *Service) previewHeldState(
	windows previewWindows,
	trigger HeldStateTrigger,
) (TriggerPreview, error) {
	if service.history == nil {
		return TriggerPreview{}, errors.New("automation preview history source is unavailable")
	}
	sources := make([]previewComparisonSource, 0, len(trigger.Comparisons))
	var quantity *devices.QuantityMetadata
	for _, comparison := range trigger.Comparisons {
		info, fieldErr := service.previewFieldInfo(windows.ctx, trigger.EntityID, comparison.Pointer)
		if fieldErr != nil {
			return TriggerPreview{}, fieldErr
		}
		switch info.Kind {
		case devices.StateFieldNumeric:
			switch comparison.Operator {
			case ComparisonEqual, ComparisonNotEqual:
				return TriggerPreview{}, ErrPreviewUnsupportedComparison
			case ComparisonLessThan, ComparisonLessThanOrEqual,
				ComparisonGreaterThan, ComparisonGreaterThanOrEqual:
			default:
				return TriggerPreview{}, ErrPreviewUnsupportedComparison
			}
			if quantity == nil {
				quantity = new(info.Quantity)
			}
			cells, cellErr := service.previewMinutes(windows, comparison.Pointer)
			if cellErr != nil {
				return TriggerPreview{}, cellErr
			}
			sources = append(sources, previewComparisonSource{
				comparison: comparison, numeric: true, cells: cells,
			})
		case devices.StateFieldBoolean, devices.StateFieldText:
			switch comparison.Operator {
			case ComparisonEqual, ComparisonNotEqual:
			case ComparisonLessThan, ComparisonLessThanOrEqual,
				ComparisonGreaterThan, ComparisonGreaterThanOrEqual:
				return TriggerPreview{}, ErrPreviewUnsupportedField
			default:
				return TriggerPreview{}, ErrPreviewUnsupportedField
			}
			intervals, err := service.previewStateIntervals(windows, comparison.Pointer)
			if err != nil {
				return TriggerPreview{}, err
			}
			sources = append(sources, previewComparisonSource{
				comparison: comparison, intervals: intervals,
			})
		default:
			return TriggerPreview{}, ErrPreviewUnsupportedField
		}
	}
	matches, count, err := evaluatePreview(windows.rangeValue, trigger.ForSeconds, sources)
	if err != nil {
		return TriggerPreview{}, err
	}
	return finishPreview(windows.rangeValue, matches, count, quantity, sources), nil
}

func (service *Service) previewHeldAvailability(
	windows previewWindows,
	trigger HeldAvailabilityTrigger,
) (TriggerPreview, error) {
	if service.history == nil {
		return TriggerPreview{}, errors.New("automation preview history source is unavailable")
	}
	intervals, err := service.previewAvailabilityIntervals(windows)
	if err != nil {
		return TriggerPreview{}, err
	}
	sources := []previewComparisonSource{{availability: intervals, statuses: trigger.Statuses}}
	matches, count, err := evaluatePreview(windows.rangeValue, trigger.ForSeconds, sources)
	if err != nil {
		return TriggerPreview{}, err
	}
	return finishPreview(windows.rangeValue, matches, count, nil, sources), nil
}

func (service *Service) previewHeldBaseline(
	windows previewWindows,
	trigger HeldBaselineTrigger,
) (TriggerPreview, error) {
	if service.history == nil {
		return TriggerPreview{}, errors.New("automation preview history source is unavailable")
	}
	info, err := service.previewFieldInfo(windows.ctx, trigger.EntityID, trigger.Pointer)
	if err != nil {
		return TriggerPreview{}, err
	}
	if info.Kind != devices.StateFieldNumeric {
		return TriggerPreview{}, ErrPreviewUnsupportedField
	}
	location := service.dependencies.HouseholdLocation
	if location == nil {
		return TriggerPreview{}, errors.New("household location is required to preview a Baseline Trigger")
	}
	cells, err := service.previewMinutes(windows, trigger.Pointer)
	if err != nil {
		return TriggerPreview{}, err
	}
	baselines, err := service.previewBaselines(windows, trigger.Pointer, location)
	if err != nil {
		return TriggerPreview{}, err
	}
	source := previewComparisonSource{
		baseline: &trigger, cells: cells, baselines: baselines, location: location, numeric: true,
	}
	matches, count, err := evaluatePreview(
		windows.rangeValue, trigger.ForSeconds, []previewComparisonSource{source},
	)
	if err != nil {
		return TriggerPreview{}, err
	}
	return finishPreview(windows.rangeValue, matches, count, new(info.Quantity), []previewComparisonSource{source}), nil
}

func (service *Service) previewFieldInfo(
	ctx context.Context,
	entityID devices.EntityID,
	pointer string,
) (devices.HistoryFieldInfo, error) {
	if service.devices == nil {
		return devices.HistoryFieldInfo{}, errors.New("automation preview field catalog is unavailable")
	}
	info, err := service.devices.HistoryFieldInfo(ctx, entityID, pointer)
	if err != nil {
		return devices.HistoryFieldInfo{}, previewDeviceError(err)
	}
	return info, nil
}

func (service *Service) previewStateIntervals(
	windows previewWindows,
	pointer string,
) ([]devices.StateChangeInterval, error) {
	result, err := service.history.QueryStateChanges(windows.ctx, devices.StateChangeQuery{
		EntityID: windows.deviceID, Field: pointer, Range: windows.rangeValue,
	})
	if err != nil {
		return nil, previewDeviceError(err)
	}
	timeline, ok := result.Data.(devices.StateChangeTimeline)
	if !ok {
		return nil, errors.New("preview state-change read returned a summary")
	}
	return timeline.Intervals, nil
}

func (service *Service) previewMinutes(
	windows previewWindows,
	pointer string,
) ([]devices.FieldMinuteExtreme, error) {
	from := windows.rangeValue.From.Truncate(time.Minute)
	cells, err := service.history.ReadFieldMinuteExtremes(windows.ctx, devices.FieldMinuteExtremesQuery{
		EntityID: windows.deviceID, Field: pointer,
		Range: devices.HistoryRange{From: from, To: windows.rangeValue.To},
	})
	if err != nil {
		return nil, previewDeviceError(err)
	}
	return cells, nil
}

func (service *Service) previewAvailabilityIntervals(
	windows previewWindows,
) ([]devices.AvailabilityInterval, error) {
	intervals, err := service.history.ReadAvailabilityTimeline(windows.ctx, devices.AvailabilityTimelineQuery{
		EntityID: windows.deviceID, Range: windows.rangeValue,
	})
	if err != nil {
		return nil, previewDeviceError(err)
	}
	return intervals, nil
}

// previewBaselines reads hourly means once and computes every target hour's
// Baseline in memory, matching the live Baseline rules without per-hour reads.
func (service *Service) previewBaselines(
	windows previewWindows,
	pointer string,
	location *time.Location,
) (map[time.Time]Baseline, error) {
	firstHour := BaselineHourStart(windows.rangeValue.From, location)
	lastHour := BaselineHourStart(windows.rangeValue.To.Add(-time.Nanosecond), location)
	earliest, _ := baselineExpectedHours(firstHour.In(location), firstHour.In(location).Hour(), location)
	if earliest.IsZero() || !earliest.Before(lastHour) {
		return map[time.Time]Baseline{}, nil
	}
	result, err := service.history.QueryHistory(windows.ctx, devices.HistoryQuery{
		EntityID: windows.deviceID,
		Range:    devices.HistoryRange{From: earliest, To: lastHour},
		Field:    pointer,
		Metrics:  map[string]devices.HistoryMetric{"sample_mean": devices.HistorySampleMean{}},
		Bucket:   &devices.HistoryBucket{Duration: time.Hour, Alignment: "range_start"},
	})
	if err != nil {
		return nil, previewDeviceError(err)
	}
	bucketed, ok := result.Data.(devices.HistoryBucketedSummaryResult)
	if !ok {
		return nil, errors.New("preview Baseline history returned a summary instead of hourly buckets")
	}
	baselines := make(map[time.Time]Baseline)
	for hour := firstHour; !hour.After(lastHour); hour = hour.Add(time.Hour) {
		key := BaselineKey{EntityID: windows.deviceID, Pointer: pointer, HourStart: hour}
		baseline, exists, baselineErr := baselineFromBuckets(key, bucketed.Buckets, location)
		if baselineErr != nil {
			return nil, baselineErr
		}
		if exists {
			baselines[hour] = baseline
		}
	}
	return baselines, nil
}

// previewComparisonSource is one Trigger predicate evaluated over time.
type previewComparisonSource struct {
	comparison   ObservationComparison
	numeric      bool
	cells        []devices.FieldMinuteExtreme
	intervals    []devices.StateChangeInterval
	baseline     *HeldBaselineTrigger
	baselines    map[time.Time]Baseline
	location     *time.Location
	availability []devices.AvailabilityInterval
	statuses     []devices.EntityAvailabilityStatus
}

// evaluatePreview folds one or more sources into completed hold stretches.
//
//nolint:gocognit,funlen // Boundary collection and stretch folding are one ordered pass.
func evaluatePreview(
	window devices.HistoryRange,
	forSeconds int64,
	sources []previewComparisonSource,
) ([]TriggerPreviewMatch, int, error) {
	duration, err := HeldStateDuration(forSeconds)
	if err != nil {
		return nil, 0, fmt.Errorf("%w: %w", ErrPreviewInvalidTrigger, err)
	}
	boundaries := map[time.Time]struct{}{window.From: {}}
	for _, source := range sources {
		if source.numeric {
			for _, cell := range source.cells {
				if !cell.Start.Before(window.From) && cell.Start.Before(window.To) {
					boundaries[cell.Start] = struct{}{}
				}
			}
			if source.baseline != nil {
				for hour := BaselineHourStart(window.From, source.location); !hour.After(window.To); hour = hour.Add(time.Hour) {
					boundaries[hour] = struct{}{}
				}
			}
			continue
		}
		if source.availability != nil {
			for _, interval := range source.availability {
				if !interval.Range.From.Before(window.From) && interval.Range.From.Before(window.To) {
					boundaries[interval.Range.From] = struct{}{}
				}
			}
			continue
		}
		for _, interval := range source.intervals {
			if !interval.Range.From.Before(window.From) && interval.Range.From.Before(window.To) {
				boundaries[interval.Range.From] = struct{}{}
			}
		}
	}
	ordered := make([]time.Time, 0, len(boundaries))
	for at := range boundaries {
		ordered = append(ordered, at)
	}
	slices.SortFunc(ordered, func(left, right time.Time) int { return left.Compare(right) })
	matches := make([]TriggerPreviewMatch, 0, TriggerPreviewMaxMatches)
	count := 0
	var started time.Time
	holding := false
	for _, at := range ordered {
		matched, _, matchErr := previewAt(sources, at)
		if matchErr != nil {
			return nil, 0, matchErr
		}
		if !holding && matched {
			started, holding = at, true
			continue
		}
		if !holding || matched {
			continue
		}
		if at.Sub(started) < duration {
			holding = false
			continue
		}
		count, matches, err = appendPreviewMatch(
			duration, sources, started, &at, count, matches,
		)
		if err != nil {
			return nil, 0, err
		}
		holding = false
	}
	if holding && window.To.Sub(started) >= duration {
		var ended *time.Time
		count, matches, err = appendPreviewMatch(
			duration, sources, started, ended, count, matches,
		)
		if err != nil {
			return nil, 0, err
		}
	}
	slices.Reverse(matches)
	return matches, count, nil
}

func appendPreviewMatch(
	duration time.Duration,
	sources []previewComparisonSource,
	started time.Time,
	ended *time.Time,
	count int,
	matches []TriggerPreviewMatch,
) (int, []TriggerPreviewMatch, error) {
	dueAt := started.Add(duration)
	_, evidence, err := previewAt(sources, dueAt)
	if err != nil {
		return 0, nil, err
	}
	match := TriggerPreviewMatch{
		StartedAt: started, DueAt: dueAt, EndedAt: ended, Evidence: evidence,
	}
	count++
	if len(matches) == TriggerPreviewMaxMatches {
		copy(matches, matches[1:])
		matches[len(matches)-1] = match
		return count, matches, nil
	}
	return count, append(matches, match), nil
}

// previewAt evaluates every source at one instant and returns its deciding
// evidence. Sources advance monotonically with ascending boundaries.
func previewAt(
	sources []previewComparisonSource,
	at time.Time,
) (bool, json.RawMessage, error) {
	matched := true
	var evidence json.RawMessage
	for index, source := range sources {
		sourceMatched, sourceEvidence, err := source.previewAt(at)
		if err != nil {
			return false, nil, err
		}
		if index == 0 {
			evidence = sourceEvidence
		}
		if !sourceMatched {
			matched = false
		}
	}
	return matched, evidence, nil
}

//nolint:gocognit // The closed source matrix stays explicit.
func (source previewComparisonSource) previewAt(
	at time.Time,
) (bool, json.RawMessage, error) {
	switch {
	case source.availability != nil:
		interval := availabilityAt(source.availability, at)
		if interval == nil || !interval.Known ||
			!slices.Contains(source.statuses, interval.Status) {
			return false, nil, nil
		}
		evidence, err := json.Marshal(map[string]string{
			"status": string(interval.Status), previewReasonCodeKey: interval.ReasonCode,
		})
		return true, evidence, err
	case source.baseline != nil:
		cell := cellAt(source.cells, at)
		if cell == nil {
			return false, nil, nil
		}
		key := BaselineHourStart(at, source.location)
		baseline, exists := source.baselines[key]
		if !exists {
			return false, nil, nil
		}
		reading, threshold, matched := baselineReading(*source.baseline, *cell, baseline)
		if !matched {
			return false, nil, nil
		}
		baselineBody := map[string]any{
			"hour_start": baseline.HourStart, "center": baseline.Center,
			"spread": baseline.Spread, "samples": baseline.Samples, "from": baseline.From,
		}
		evidence, err := json.Marshal(map[string]any{
			previewValueKey: reading, "threshold": threshold, "baseline": baselineBody,
		})
		return true, evidence, err
	case source.numeric:
		cell := cellAt(source.cells, at)
		if cell == nil {
			return false, nil, nil
		}
		reading, matched, err := numericComparisonReading(source.comparison, *cell)
		if err != nil || !matched {
			return false, nil, err
		}
		return true, reading, nil
	default:
		interval := stateChangeAt(source.intervals, at)
		if interval == nil || !interval.Known {
			return false, nil, nil
		}
		matched, err := MatchObservationComparison(source.comparison, devices.Value(interval.Value))
		if err != nil || !matched {
			return false, nil, err
		}
		return true, interval.Value, nil
	}
}

// cellAt returns the newest minute cell at or before at.
func cellAt(cells []devices.FieldMinuteExtreme, at time.Time) *devices.FieldMinuteExtreme {
	index, found := slices.BinarySearchFunc(cells, at, func(cell devices.FieldMinuteExtreme, target time.Time) int {
		return cell.Start.Compare(target)
	})
	if found {
		return &cells[index]
	}
	if index == 0 {
		return nil
	}
	return &cells[index-1]
}

func stateChangeAt(intervals []devices.StateChangeInterval, at time.Time) *devices.StateChangeInterval {
	index, found := slices.BinarySearchFunc(
		intervals, at, func(interval devices.StateChangeInterval, target time.Time) int {
			return interval.Range.From.Compare(target)
		},
	)
	if found {
		return &intervals[index]
	}
	if index == 0 {
		return nil
	}
	interval := intervals[index-1]
	if !at.Before(interval.Range.To) {
		return nil
	}
	return &interval
}

func availabilityAt(intervals []devices.AvailabilityInterval, at time.Time) *devices.AvailabilityInterval {
	index, found := slices.BinarySearchFunc(
		intervals, at, func(interval devices.AvailabilityInterval, target time.Time) int {
			return interval.Range.From.Compare(target)
		},
	)
	if found {
		return &intervals[index]
	}
	if index == 0 {
		return nil
	}
	interval := intervals[index-1]
	if !at.Before(interval.Range.To) {
		return nil
	}
	return &interval
}

func numericComparisonReading(
	comparison ObservationComparison,
	cell devices.FieldMinuteExtreme,
) (json.RawMessage, bool, error) {
	var selected json.RawMessage
	switch comparison.Operator {
	case ComparisonGreaterThan, ComparisonGreaterThanOrEqual:
		selected = cell.Min
	case ComparisonLessThan, ComparisonLessThanOrEqual:
		selected = cell.Max
	case ComparisonEqual, ComparisonNotEqual:
		return nil, false, ErrPreviewUnsupportedComparison
	default:
		return nil, false, ErrPreviewUnsupportedComparison
	}
	matched, err := MatchObservationComparison(comparison, devices.Value(selected))
	return selected, matched, err
}

func baselineReading(
	trigger HeldBaselineTrigger,
	cell devices.FieldMinuteExtreme,
	baseline Baseline,
) (json.RawMessage, float64, bool) {
	var selected json.RawMessage
	threshold := baseline.Center + trigger.Deviations*baseline.Spread
	if trigger.Direction == BaselineAbove {
		selected = cell.Min
	} else {
		selected = cell.Max
		threshold = baseline.Center - trigger.Deviations*baseline.Spread
	}
	value, numeric := jsonNumberValueFromRaw(selected)
	if !numeric {
		return nil, 0, false
	}
	matched := value > threshold
	if trigger.Direction == BaselineBelow {
		matched = value < threshold
	}
	return selected, threshold, matched
}

func jsonNumberValueFromRaw(raw json.RawMessage) (float64, bool) {
	value, err := decodeJSONValue(raw)
	if err != nil {
		return 0, false
	}
	number, numeric := jsonNumberValue(value)
	if !numeric {
		return 0, false
	}
	reading, _ := number.Float64()
	return reading, isFinite(reading)
}

func finishPreview(
	window devices.HistoryRange,
	matches []TriggerPreviewMatch,
	count int,
	quantity *devices.QuantityMetadata,
	sources []previewComparisonSource,
) TriggerPreview {
	return TriggerPreview{
		Range: window, EvidenceFrom: previewEvidenceFrom(window, sources),
		MatchCount: count, Matches: matches, Truncated: count > len(matches), Quantity: quantity,
	}
}

//nolint:gocognit // One pass keeps the earliest evidence rule beside each source kind.
func previewEvidenceFrom(window devices.HistoryRange, sources []previewComparisonSource) time.Time {
	var from time.Time
	for _, source := range sources {
		switch {
		case source.numeric:
			for _, cell := range source.cells {
				if !cell.Start.Before(window.From) && cell.Start.Before(window.To) &&
					(from.IsZero() || cell.Start.Before(from)) {
					from = cell.Start
				}
			}
		case source.availability != nil:
			for _, interval := range source.availability {
				if interval.Known && !interval.Range.From.Before(window.From) &&
					(from.IsZero() || interval.Range.From.Before(from)) {
					from = interval.Range.From
				}
			}
		default:
			for _, interval := range source.intervals {
				if interval.Known && !interval.Range.From.Before(window.From) &&
					(from.IsZero() || interval.Range.From.Before(from)) {
					from = interval.Range.From
				}
			}
		}
	}
	if from.IsZero() {
		return window.From
	}
	return from
}

func previewDeviceError(err error) error {
	if errors.Is(err, devices.ErrEntityNotFound) {
		return err
	}
	if errors.Is(err, devices.ErrAutomationTriggerSource) {
		return fmt.Errorf("%w: %w", ErrPreviewUnsupportedField, err)
	}
	if query, ok := errors.AsType[*devices.HistoryQueryError](err); ok {
		switch query.Code {
		case "query_limit":
			return ErrPreviewQueryLimit
		case "invalid_query", "select_field", "unsupported_source", "value_type":
			return fmt.Errorf("%w: %s", ErrPreviewUnsupportedField, query.Code)
		}
	}
	return err
}
