package automations_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func proposalIntervals(t *testing.T, start time.Time) []devices.StateChangeInterval {
	t.Helper()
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
	for _, minutes := range []int{551, 501, 420, 290} {
		appendInterval("true", minutes)
		appendInterval("false", 20)
	}
	for index := range 72 {
		appendInterval("true", 30+(index%7)*20)
		appendInterval("false", 10)
	}
	return intervals
}

// A11: proposing for_seconds with MaxMatches 2 over the extended A8 fixture
// chooses eight hours and exposes a non-increasing ladder.
func TestProposeForSecondsLadder(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(20 * 24 * time.Hour)
	intervals := proposalIntervals(t, start)
	history := &previewHistory{stateChanges: map[string][]devices.StateChangeInterval{"": intervals}}
	service := previewService(t, history, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldBoolean},
	}, end)
	proposal, err := service.ProposeTrigger(context.Background(), automations.TriggerProposalInput{
		Trigger: automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
			EntityID: previewEntity, ForSeconds: 60,
			Comparisons: []automations.ObservationComparison{{
				Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
			}},
		}},
		Solve: automations.SolveForSeconds, MaxMatches: 2,
		Range: devices.HistoryRange{From: start, To: end},
	})
	if err != nil {
		t.Fatal(err)
	}
	body, ok := proposal.Trigger.Body.(automations.HeldStateTrigger)
	if !ok || body.ForSeconds != 28800 {
		t.Fatalf("solved Trigger = %#v", proposal.Trigger.Body)
	}
	if proposal.Preview.MatchCount != 2 {
		t.Fatalf("chosen preview count = %d, want 2", proposal.Preview.MatchCount)
	}
	if len(proposal.Ladder) < 10 {
		t.Fatalf("ladder = %#v", proposal.Ladder)
	}
	for index := 1; index < len(proposal.Ladder); index++ {
		if proposal.Ladder[index].MatchCount > proposal.Ladder[index-1].MatchCount {
			t.Fatalf("ladder counts rise at %d: %#v", index, proposal.Ladder)
		}
	}
}

// A12: fewer than fourteen days of evidence is insufficient.
func TestProposeRejectsShortHistory(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	history := &previewHistory{stateChanges: map[string][]devices.StateChangeInterval{}}
	service := previewService(t, history, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldBoolean},
	}, start.Add(20*24*time.Hour))
	_, err := service.ProposeTrigger(context.Background(), automations.TriggerProposalInput{
		Trigger: automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
			EntityID: previewEntity, ForSeconds: 60,
			Comparisons: []automations.ObservationComparison{{
				Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
			}},
		}},
		Solve: automations.SolveForSeconds,
		Range: devices.HistoryRange{From: start, To: start.Add(10 * 24 * time.Hour)},
	})
	if !errors.Is(err, automations.ErrPreviewInsufficientHistory) {
		t.Fatalf("short history error = %v", err)
	}
}

// insufficient_history uses retained evidence, so a wide range whose evidence
// begins five days before To is rejected even when the requested range is 30 days.
func TestProposeRequiresFourteenDaysOfRetainedEvidence(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(30 * 24 * time.Hour)
	firstKnown := end.Add(-5 * 24 * time.Hour)
	intervals := []devices.StateChangeInterval{
		{Range: devices.HistoryRange{From: start, To: firstKnown}, Known: false},
		{Range: devices.HistoryRange{From: firstKnown, To: end}, Known: true, Value: json.RawMessage("true")},
	}
	history := &previewHistory{stateChanges: map[string][]devices.StateChangeInterval{"": intervals}}
	service := previewService(t, history, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldBoolean},
	}, end)
	trigger := automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
		EntityID: previewEntity, ForSeconds: 60,
		Comparisons: []automations.ObservationComparison{{
			Operator: automations.ComparisonEqual, Operand: json.RawMessage("true"),
		}},
	}}
	if _, err := service.ProposeTrigger(context.Background(), automations.TriggerProposalInput{
		Trigger: trigger, Solve: automations.SolveForSeconds,
		Range: devices.HistoryRange{From: start, To: end},
	}); !errors.Is(err, automations.ErrPreviewInsufficientHistory) {
		t.Fatalf("five days of evidence error = %v", err)
	}

	empty := previewService(t, &previewHistory{}, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldBoolean},
	}, end)
	if _, err := empty.ProposeTrigger(context.Background(), automations.TriggerProposalInput{
		Trigger: trigger, Solve: automations.SolveForSeconds,
	}); !errors.Is(err, automations.ErrPreviewInsufficientHistory) {
		t.Fatalf("new Entity default range error = %v", err)
	}
}

func numericProposalHistory(t *testing.T, start time.Time) (*previewHistory, time.Time) {
	t.Helper()
	cells := make([]devices.FieldMinuteExtreme, 0, 60)
	for minute := range 60 {
		value := float64(10 + minute%20)
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		cells = append(cells, devices.FieldMinuteExtreme{
			Start: start.Add(time.Duration(minute) * time.Minute),
			Min:   raw, Max: raw,
		})
	}
	return &previewHistory{minutes: map[string][]devices.FieldMinuteExtreme{"": cells}},
		start.Add(20 * 24 * time.Hour)
}

// The operand ladder rounds to two significant figures and orders rungs from
// least to most strict for both comparison directions.
//
//nolint:gocognit // One table keeps both comparison directions and ladder assertions together.
func TestProposeOperandLadder(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for _, operator := range []automations.ComparisonOperator{
		automations.ComparisonGreaterThan, automations.ComparisonLessThan,
	} {
		t.Run(string(operator), func(t *testing.T) {
			t.Parallel()
			history, now := numericProposalHistory(t, start)
			service := previewService(t, history, previewFields{
				kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric},
			}, now)
			proposal, err := service.ProposeTrigger(context.Background(), automations.TriggerProposalInput{
				Trigger: automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
					EntityID: previewEntity, ForSeconds: 60,
					Comparisons: []automations.ObservationComparison{{
						Operator: operator, Operand: json.RawMessage("1"),
					}},
				}},
				Solve: automations.SolveOperand,
				Range: devices.HistoryRange{From: start, To: start.Add(20 * 24 * time.Hour)},
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(proposal.Ladder) < 5 || len(proposal.Ladder) > 12 {
				t.Fatalf("ladder = %#v", proposal.Ladder)
			}
			values := make([]float64, len(proposal.Ladder))
			for index, candidate := range proposal.Ladder {
				if parseErr := json.Unmarshal(candidate.Value, &values[index]); parseErr != nil {
					t.Fatal(parseErr)
				}
			}
			seen := make(map[float64]bool, len(values))
			for index, value := range values {
				if seen[value] {
					t.Fatalf("duplicate rung %v: %v", value, values)
				}
				seen[value] = true
				scale := math.Pow(10, 1-math.Floor(math.Log10(math.Abs(value))))
				if math.Round(value*scale)/scale != value {
					t.Fatalf("rung %v is not two significant figures: %v", value, values)
				}
				if index == 0 {
					continue
				}
				ascending := values[index] > values[index-1]
				if operator == automations.ComparisonLessThan && ascending {
					t.Fatalf("lt ladder rises: %v", values)
				}
				if operator == automations.ComparisonGreaterThan && !ascending {
					t.Fatalf("gt ladder does not rise: %v", values)
				}
			}
			body := proposal.Trigger.Body.(automations.HeldStateTrigger)
			var chosen float64
			if parseErr := json.Unmarshal(body.Comparisons[0].Operand, &chosen); parseErr != nil {
				t.Fatal(parseErr)
			}
			var selected float64
			if parseErr := json.Unmarshal(proposal.Ladder[0].Value, &selected); parseErr != nil {
				t.Fatal(parseErr)
			}
			if chosen != selected && proposal.Preview.MatchCount > 2 {
				t.Fatalf("chosen operand = %v, first rung = %v", chosen, selected)
			}
		})
	}
}

// Baseline proposal carries the fixed deviation ladder and its preview evidence.
func TestProposeDeviationsLadder(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(20 * 24 * time.Hour)
	var hourly []devices.HistorySummaryBucket
	for at := start.Add(-31 * 24 * time.Hour); at.Before(end); at = at.Add(time.Hour) {
		value := "9"
		if (at.Unix()/86400)%2 == 0 {
			value = "11"
		}
		hourly = append(hourly, devices.HistorySummaryBucket{
			Range:   devices.HistoryRange{From: at, To: at.Add(time.Hour)},
			Metrics: devices.HistoryMetricValues{"sample_mean": json.RawMessage(value)},
		})
	}
	var cells []devices.FieldMinuteExtreme
	for index := range 5 {
		at := start.Add(time.Duration(index*10) * time.Minute)
		cells = append(
			cells,
			devices.FieldMinuteExtreme{Start: at, Min: json.RawMessage("16"), Max: json.RawMessage("16")},
			devices.FieldMinuteExtreme{
				Start: at.Add(2 * time.Minute),
				Min:   json.RawMessage("10"),
				Max:   json.RawMessage("10"),
			},
		)
	}
	history := &previewHistory{minutes: map[string][]devices.FieldMinuteExtreme{"": cells}, hourly: hourly}
	service := previewService(t, history, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric},
	}, end)
	proposal, err := service.ProposeTrigger(context.Background(), automations.TriggerProposalInput{
		Trigger: automations.Trigger{ID: "baseline", Body: automations.HeldBaselineTrigger{
			EntityID: previewEntity, Pointer: "", Direction: automations.BaselineAbove,
			Deviations: 3, ForSeconds: 60,
		}},
		Solve: automations.SolveDeviations, MaxMatches: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.Ladder) != len(automations.ProposalDeviationsLadder) {
		t.Fatalf("ladder = %#v", proposal.Ladder)
	}
	for index, candidate := range proposal.Ladder {
		var value float64
		if parseErr := json.Unmarshal(candidate.Value, &value); parseErr != nil {
			t.Fatal(parseErr)
		}
		if value != automations.ProposalDeviationsLadder[index] {
			t.Fatalf("ladder[%d] = %v", index, value)
		}
	}
	if proposal.Preview.MatchCount == 0 || proposal.Preview.Matches[0].Evidence == nil {
		t.Fatalf("preview = %#v", proposal.Preview)
	}
}

func TestProposeRejectsUnsupportedSolve(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	history, now := numericProposalHistory(t, start)
	service := previewService(t, history, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric},
	}, now)
	base := automations.TriggerProposalInput{
		Trigger: automations.Trigger{ID: "held", Body: automations.HeldStateTrigger{
			EntityID: previewEntity, ForSeconds: 60,
			Comparisons: []automations.ObservationComparison{{
				Operator: automations.ComparisonGreaterThan, Operand: json.RawMessage("1"),
			}},
		}},
		MaxMatches: 2,
		Range:      devices.HistoryRange{From: start, To: start.Add(20 * 24 * time.Hour)},
	}
	checks := []struct {
		name  string
		solve automations.TriggerSolveField
		want  error
	}{
		{"for_seconds on numeric", automations.SolveForSeconds, automations.ErrPreviewUnsupportedField},
		{"deviations on held_state", automations.SolveDeviations, automations.ErrPreviewUnsupportedComparison},
	}
	for _, check := range checks {
		t.Run(check.name, func(t *testing.T) {
			t.Parallel()
			input := base
			input.Solve = check.solve
			if _, err := service.ProposeTrigger(context.Background(), input); !errors.Is(err, check.want) {
				t.Fatalf("error = %v, want %v", err, check.want)
			}
		})
	}
	input := base
	input.Solve = automations.SolveForSeconds
	input.MaxMatches = 21
	if _, err := service.ProposeTrigger(
		context.Background(),
		input,
	); !errors.Is(
		err,
		automations.ErrPreviewInvalidQuery,
	) {
		t.Fatalf("MaxMatches error = %v", err)
	}

	empty := previewService(t, &previewHistory{}, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric},
	}, now)
	bogus := base
	bogus.Solve = "bogus"
	if _, err := empty.ProposeTrigger(context.Background(), bogus); !errors.Is(
		err, automations.ErrPreviewInvalidQuery,
	) {
		t.Fatalf("bogus solve error = %v", err)
	}
}

// A fourteen-day deviations proposal reads its Baseline history in bounded
// hourly chunks without exceeding the Devices bucket bound.
func TestProposeDeviationsFourteenDays(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	end := start.Add(14 * 24 * time.Hour)
	var hourly []devices.HistorySummaryBucket
	for at := start.Add(-31 * 24 * time.Hour); at.Before(end.Add(24 * time.Hour)); at = at.Add(time.Hour) {
		value := "9"
		if (at.Unix()/86400)%2 == 0 {
			value = "11"
		}
		hourly = append(hourly, devices.HistorySummaryBucket{
			Range:   devices.HistoryRange{From: at, To: at.Add(time.Hour)},
			Metrics: devices.HistoryMetricValues{"sample_mean": json.RawMessage(value)},
		})
	}
	var cells []devices.FieldMinuteExtreme
	for index := range 5 {
		at := start.Add(time.Duration(index*10) * time.Minute)
		cells = append(cells,
			devices.FieldMinuteExtreme{Start: at, Min: json.RawMessage("16"), Max: json.RawMessage("16")},
			devices.FieldMinuteExtreme{
				Start: at.Add(2 * time.Minute),
				Min:   json.RawMessage("10"), Max: json.RawMessage("10"),
			},
		)
	}
	history := &previewHistory{minutes: map[string][]devices.FieldMinuteExtreme{"": cells}, hourly: hourly}
	service := previewService(t, history, previewFields{
		kinds: map[string]devices.StateFieldKind{"": devices.StateFieldNumeric},
	}, end)
	if _, err := service.ProposeTrigger(context.Background(), automations.TriggerProposalInput{
		Trigger: automations.Trigger{ID: "baseline", Body: automations.HeldBaselineTrigger{
			EntityID: previewEntity, Pointer: "", Direction: automations.BaselineAbove,
			Deviations: 3, ForSeconds: 60,
		}},
		Solve: automations.SolveDeviations, MaxMatches: 5,
		Range: devices.HistoryRange{From: start, To: end},
	}); err != nil {
		t.Fatalf("fourteen-day deviations proposal: %v", err)
	}
}
