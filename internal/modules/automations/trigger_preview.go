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
	// previewDefaultMaximumDays caps a default range at the minute-extremes bound.
	previewDefaultMaximumDays = 30
	previewHoursPerDay        = 24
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
	trigger, window, err := service.preparePreview(input.Trigger, input.Range)
	if err != nil {
		return TriggerPreview{}, err
	}
	evidence, err := service.loadPreviewEvidence(ctx, trigger, window)
	if err != nil {
		return TriggerPreview{}, err
	}
	return evidence.preview(trigger)
}

func (service *Service) preparePreview(
	input Trigger,
	requested devices.HistoryRange,
) (Trigger, devices.HistoryRange, error) {
	trigger, err := normalizeAutomationTriggerValue(input)
	if err != nil {
		return Trigger{}, devices.HistoryRange{}, fmt.Errorf("%w: %w", ErrPreviewInvalidTrigger, err)
	}
	switch trigger.Body.(type) {
	case HeldStateTrigger, HeldBaselineTrigger, HeldAvailabilityTrigger:
	case ObservationTrigger, EntityEventTrigger, CronTrigger:
		return Trigger{}, devices.HistoryRange{}, ErrPreviewUnsupportedTriggerKind
	default:
		return Trigger{}, devices.HistoryRange{}, ErrPreviewUnsupportedTriggerKind
	}
	window, err := service.previewRange(requested)
	if err != nil {
		return Trigger{}, devices.HistoryRange{}, err
	}
	return trigger, window, nil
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
	if requested.From.IsZero() && requested.To.IsZero() {
		to := now.Truncate(time.Minute)
		window := retention
		if maximum := previewDefaultMaximumDays * previewHoursPerDay * time.Hour; window > maximum {
			window = maximum
		}
		return devices.HistoryRange{From: to.Add(-window), To: to}, nil
	}
	from, to := requested.From.UTC(), requested.To.UTC()
	earliest := now.Add(-retention).Truncate(time.Minute)
	if !from.Before(to) || to.After(now) || from.Before(earliest) {
		return devices.HistoryRange{}, ErrPreviewInvalidRange
	}
	return devices.HistoryRange{From: from, To: to}, nil
}

// previewFieldEvidence is one catalogued field's evidence loaded once per request.
type previewFieldEvidence struct {
	info      devices.HistoryFieldInfo
	cells     []devices.FieldMinuteExtreme
	intervals []devices.StateChangeInterval
}

// previewEvidence holds every retained read one evaluation needs. Proposal solves
// many candidate Triggers against one loaded value.
type previewEvidence struct {
	window       devices.HistoryRange
	quantity     *devices.QuantityMetadata
	fields       map[string]*previewFieldEvidence
	availability []devices.AvailabilityInterval
	baseline     *previewBaselineEvidence
}

type previewBaselineEvidence struct {
	cells     []devices.FieldMinuteExtreme
	baselines map[time.Time]Baseline
	location  *time.Location
}

//nolint:gocognit // The closed Trigger-kind matrix stays explicit here.
func (service *Service) loadPreviewEvidence(
	ctx context.Context,
	trigger Trigger,
	window devices.HistoryRange,
) (previewEvidence, error) {
	evidence := previewEvidence{window: window, fields: map[string]*previewFieldEvidence{}}
	windows := previewWindows{ctx: ctx, rangeValue: window, deviceID: trigger.EntityID()}
	switch body := trigger.Body.(type) {
	case HeldStateTrigger:
		for _, comparison := range body.Comparisons {
			if _, loaded := evidence.fields[comparison.Pointer]; loaded {
				continue
			}
			field, err := service.loadPreviewField(windows, comparison.Pointer)
			if err != nil {
				return previewEvidence{}, err
			}
			evidence.fields[comparison.Pointer] = field
			if evidence.quantity == nil && field.info.Kind == devices.StateFieldNumeric {
				evidence.quantity = new(field.info.Quantity)
			}
		}
		if err := validatePreviewComparisons(body, evidence.fields); err != nil {
			return previewEvidence{}, err
		}
	case HeldAvailabilityTrigger:
		intervals, err := service.previewAvailabilityIntervals(windows)
		if err != nil {
			return previewEvidence{}, err
		}
		evidence.availability = intervals
	case ObservationTrigger, EntityEventTrigger, CronTrigger:
		return previewEvidence{}, ErrPreviewUnsupportedTriggerKind
	case HeldBaselineTrigger:
		field, err := service.loadPreviewField(windows, body.Pointer)
		if err != nil {
			return previewEvidence{}, err
		}
		if field.info.Kind != devices.StateFieldNumeric {
			return previewEvidence{}, ErrPreviewUnsupportedField
		}
		evidence.quantity = new(field.info.Quantity)
		location := service.dependencies.HouseholdLocation
		if location == nil {
			return previewEvidence{}, errors.New("household location is required to preview a Baseline Trigger")
		}
		baselines, err := service.previewBaselines(windows, body.Pointer, location)
		if err != nil {
			return previewEvidence{}, err
		}
		evidence.baseline = &previewBaselineEvidence{
			cells: field.cells, baselines: baselines, location: location,
		}
	}
	return evidence, nil
}

func validatePreviewComparisons(
	trigger HeldStateTrigger,
	fields map[string]*previewFieldEvidence,
) error {
	for _, comparison := range trigger.Comparisons {
		field := fields[comparison.Pointer]
		switch field.info.Kind {
		case devices.StateFieldNumeric:
			switch comparison.Operator {
			case ComparisonEqual, ComparisonNotEqual:
				return ErrPreviewUnsupportedComparison
			case ComparisonLessThan, ComparisonLessThanOrEqual,
				ComparisonGreaterThan, ComparisonGreaterThanOrEqual:
			default:
				return ErrPreviewUnsupportedComparison
			}
		case devices.StateFieldBoolean, devices.StateFieldText:
			switch comparison.Operator {
			case ComparisonEqual, ComparisonNotEqual:
			case ComparisonLessThan, ComparisonLessThanOrEqual,
				ComparisonGreaterThan, ComparisonGreaterThanOrEqual:
				return ErrPreviewUnsupportedField
			default:
				return ErrPreviewUnsupportedField
			}
		default:
			return ErrPreviewUnsupportedField
		}
	}
	return nil
}

func (service *Service) loadPreviewField(
	windows previewWindows,
	pointer string,
) (*previewFieldEvidence, error) {
	info, err := service.previewFieldInfo(windows.ctx, windows.deviceID, pointer)
	if err != nil {
		return nil, err
	}
	field := &previewFieldEvidence{info: info}
	switch info.Kind {
	case devices.StateFieldNumeric:
		field.cells, err = service.previewMinutes(windows, pointer)
	case devices.StateFieldBoolean, devices.StateFieldText:
		field.intervals, err = service.previewStateIntervals(windows, pointer)
	default:
		return nil, ErrPreviewUnsupportedField
	}
	if err != nil {
		return nil, err
	}
	return field, nil
}

// preview evaluates one Trigger against the loaded evidence.
func (evidence previewEvidence) preview(trigger Trigger) (TriggerPreview, error) {
	switch body := trigger.Body.(type) {
	case HeldStateTrigger:
		sources := make([]previewComparisonSource, len(body.Comparisons))
		for index, comparison := range body.Comparisons {
			field := evidence.fields[comparison.Pointer]
			sources[index] = previewComparisonSource{
				comparison: comparison, numeric: field.info.Kind == devices.StateFieldNumeric,
				cells: field.cells, intervals: field.intervals,
			}
		}
		return evidence.finish(body.ForSeconds, sources, evidence.quantity)
	case HeldAvailabilityTrigger:
		sources := []previewComparisonSource{{
			availability: evidence.availability, statuses: body.Statuses,
		}}
		return evidence.finish(body.ForSeconds, sources, nil)
	case ObservationTrigger, EntityEventTrigger, CronTrigger:
		return TriggerPreview{}, ErrPreviewUnsupportedTriggerKind
	case HeldBaselineTrigger:
		sources := []previewComparisonSource{{
			baseline: &body, cells: evidence.baseline.cells,
			baselines: evidence.baseline.baselines, location: evidence.baseline.location,
			numeric: true,
		}}
		return evidence.finish(body.ForSeconds, sources, evidence.quantity)
	default:
		return TriggerPreview{}, ErrPreviewUnsupportedTriggerKind
	}
}

func (evidence previewEvidence) finish(
	forSeconds int64,
	sources []previewComparisonSource,
	quantity *devices.QuantityMetadata,
) (TriggerPreview, error) {
	matches, count, err := evaluatePreview(evidence.window, forSeconds, sources)
	if err != nil {
		return TriggerPreview{}, err
	}
	return TriggerPreview{
		Range: evidence.window, EvidenceFrom: previewEvidenceFrom(evidence.window, sources),
		MatchCount: count, Matches: matches, Truncated: count > len(matches), Quantity: quantity,
	}, nil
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
	intervals, err := service.history.ReadAvailabilityTimeline(
		windows.ctx, devices.AvailabilityTimelineQuery{
			EntityID: windows.deviceID, Range: windows.rangeValue,
		},
	)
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
	buckets := make([]devices.HistorySummaryBucket, 0, devices.HistoryMaxBuckets)
	chunk := time.Duration(devices.HistoryMaxBuckets) * time.Hour
	for from := earliest; from.Before(lastHour); {
		to := from.Add(chunk)
		if to.After(lastHour) {
			to = lastHour
		}
		result, err := service.history.QueryHistory(windows.ctx, devices.HistoryQuery{
			EntityID: windows.deviceID,
			Range:    devices.HistoryRange{From: from, To: to},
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
		buckets = append(buckets, bucketed.Buckets...)
		from = to
	}
	baselines := make(map[time.Time]Baseline)
	for hour := firstHour; !hour.After(lastHour); hour = hour.Add(time.Hour) {
		key := BaselineKey{EntityID: windows.deviceID, Pointer: pointer, HourStart: hour}
		baseline, exists, baselineErr := baselineFromBuckets(key, buckets, location)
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
				for hour := BaselineHourStart(window.From, source.location); hour.Before(window.To); hour = hour.Add(time.Hour) {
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
		count, matches, err = appendPreviewMatch(duration, sources, started, &at, count, matches)
		if err != nil {
			return nil, 0, err
		}
		holding = false
	}
	if holding && window.To.Sub(started) >= duration {
		var ended *time.Time
		count, matches, err = appendPreviewMatch(duration, sources, started, ended, count, matches)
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
// evidence.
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
