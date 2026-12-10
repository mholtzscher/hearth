package automations

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// TriggerSolveField names the value a proposal chooses.
type TriggerSolveField string

const (
	// SolveForSeconds solves the hold duration.
	SolveForSeconds TriggerSolveField = "for_seconds"
	// SolveOperand solves one numeric comparison operand.
	SolveOperand TriggerSolveField = "operand"
	// SolveDeviations solves one Baseline deviation count.
	SolveDeviations TriggerSolveField = "deviations"
)

// TriggerProposalInput asks for one threshold chosen by match count.
type TriggerProposalInput struct {
	Trigger    Trigger // complete and valid; the value named by Solve is replaced
	Solve      TriggerSolveField
	MaxMatches int // 0 to 20; default 2
	Range      devices.HistoryRange
}

// TriggerCandidate is one rung of the ladder shown to the household.
type TriggerCandidate struct {
	Value      json.RawMessage
	MatchCount int
}

// TriggerProposal is one solved Trigger with its preview and full ladder.
type TriggerProposal struct {
	Trigger Trigger
	Preview TriggerPreview
	Ladder  []TriggerCandidate
}

const (
	// ProposalMinimumDays is the least retained evidence a proposal accepts.
	ProposalMinimumDays = 14
	// ProposalMinimumSamples is the fewest matches or samples a proposal accepts.
	ProposalMinimumSamples    = 5
	proposalDefaultMaxMatches = 2
	// ProposalMaximumMaxMatches is the largest accepted MaxMatches value.
	ProposalMaximumMaxMatches = 20
)

// ProposalForSecondsLadder is the fixed duration ladder, least strict first.
//
//nolint:gochecknoglobals // Fixed, read-only candidate ladder.
var ProposalForSecondsLadder = []int64{
	300, 600, 900, 1800,
	3600, 7200, 10800, 14400, 21600, 28800, 43200, 64800, 86400, 129600, 172800, 259200, 604800,
}

// ProposalDeviationsLadder is the fixed Baseline deviation ladder, least strict first.
//
//nolint:gochecknoglobals // Fixed, read-only candidate ladder.
var ProposalDeviationsLadder = []float64{2.5, 3, 3.5, 4, 5, 6, 8}

// ProposeTrigger solves one value so the Trigger would have completed at most MaxMatches.
func (service *Service) ProposeTrigger(
	ctx context.Context,
	input TriggerProposalInput,
) (TriggerProposal, error) {
	trigger, window, err := service.preparePreview(input.Trigger, input.Range)
	if err != nil {
		return TriggerProposal{}, err
	}
	maxMatches, err := proposalMaxMatches(input.MaxMatches)
	if err != nil {
		return TriggerProposal{}, err
	}
	solve := input.Solve
	switch solve {
	case SolveForSeconds, SolveOperand, SolveDeviations:
	default:
		return TriggerProposal{}, ErrPreviewInvalidQuery
	}
	evidence, err := service.loadPreviewEvidence(ctx, trigger, window)
	if err != nil {
		return TriggerProposal{}, err
	}
	initial, err := evidence.preview(trigger)
	if err != nil {
		return TriggerProposal{}, err
	}
	if initial.EvidenceFrom.IsZero() ||
		window.To.Sub(initial.EvidenceFrom) < ProposalMinimumDays*24*time.Hour {
		return TriggerProposal{}, ErrPreviewInsufficientHistory
	}
	candidates, err := proposalCandidates(trigger, evidence, solve)
	if err != nil {
		return TriggerProposal{}, err
	}
	ladder := make([]TriggerCandidate, 0, len(candidates))
	chosen := candidates[len(candidates)-1]
	chosenPreview := TriggerPreview{}
	found := false
	for _, candidate := range candidates {
		preview, previewErr := evidence.preview(candidate.trigger)
		if previewErr != nil {
			return TriggerProposal{}, previewErr
		}
		ladder = append(ladder, TriggerCandidate{
			Value: append(json.RawMessage(nil), candidate.value...), MatchCount: preview.MatchCount,
		})
		if !found && preview.MatchCount <= maxMatches {
			chosen = candidate
			chosenPreview = preview
			found = true
		}
	}
	if !found {
		// No candidate met MaxMatches: keep the strictest rung and say so through
		// the returned ladder and preview rather than inventing a new error.
		preview, previewErr := evidence.preview(chosen.trigger)
		if previewErr != nil {
			return TriggerProposal{}, previewErr
		}
		chosenPreview = preview
	}
	return TriggerProposal{Trigger: chosen.trigger, Preview: chosenPreview, Ladder: ladder}, nil
}

func proposalMaxMatches(value int) (int, error) {
	switch {
	case value == 0:
		return proposalDefaultMaxMatches, nil
	case value < 0 || value > ProposalMaximumMaxMatches:
		return 0, ErrPreviewInvalidQuery
	default:
		return value, nil
	}
}

type proposalCandidate struct {
	trigger Trigger
	value   json.RawMessage
}

func proposalCandidates(
	trigger Trigger,
	evidence previewEvidence,
	solve TriggerSolveField,
) ([]proposalCandidate, error) {
	switch solve {
	case SolveForSeconds:
		return forSecondsCandidates(trigger, evidence)
	case SolveOperand:
		return operandCandidates(trigger, evidence)
	case SolveDeviations:
		return deviationCandidates(trigger, evidence)
	default:
		return nil, ErrPreviewInvalidQuery
	}
}

func forSecondsCandidates(
	trigger Trigger,
	evidence previewEvidence,
) ([]proposalCandidate, error) {
	switch body := trigger.Body.(type) {
	case HeldAvailabilityTrigger:
		candidates := make([]proposalCandidate, 0, len(ProposalForSecondsLadder))
		for _, seconds := range ProposalForSecondsLadder {
			candidate := trigger
			body.ForSeconds = seconds
			candidate.Body = body
			candidates = append(candidates, proposalCandidate{
				trigger: candidate, value: json.RawMessage(strconv.FormatInt(seconds, 10)),
			})
		}
		return withMinimumMatches(candidates, evidence)
	case HeldStateTrigger:
		for _, comparison := range body.Comparisons {
			field := evidence.fields[comparison.Pointer]
			if field == nil || field.info.Kind == devices.StateFieldNumeric {
				return nil, ErrPreviewUnsupportedField
			}
		}
		candidates := make([]proposalCandidate, 0, len(ProposalForSecondsLadder))
		for _, seconds := range ProposalForSecondsLadder {
			candidate := trigger
			body.ForSeconds = seconds
			candidate.Body = body
			candidates = append(candidates, proposalCandidate{
				trigger: candidate, value: json.RawMessage(strconv.FormatInt(seconds, 10)),
			})
		}
		return withMinimumMatches(candidates, evidence)
	case HeldBaselineTrigger:
		return nil, ErrPreviewUnsupportedComparison
	case ObservationTrigger, EntityEventTrigger, CronTrigger:
		return nil, ErrPreviewUnsupportedTriggerKind
	default:
		return nil, ErrPreviewUnsupportedTriggerKind
	}
}

// withMinimumMatches rejects a ladder whose least strict rung has too few matches.
func withMinimumMatches(
	candidates []proposalCandidate,
	evidence previewEvidence,
) ([]proposalCandidate, error) {
	if len(candidates) == 0 {
		return nil, ErrPreviewInsufficientHistory
	}
	preview, err := evidence.preview(candidates[0].trigger)
	if err != nil {
		return nil, err
	}
	if preview.MatchCount < ProposalMinimumSamples {
		return nil, ErrPreviewInsufficientHistory
	}
	return candidates, nil
}

func operandCandidates(
	trigger Trigger,
	evidence previewEvidence,
) ([]proposalCandidate, error) {
	body, ok := trigger.Body.(HeldStateTrigger)
	if !ok {
		return nil, ErrPreviewUnsupportedComparison
	}
	if len(body.Comparisons) != 1 {
		return nil, ErrPreviewUnsupportedComparison
	}
	comparison := body.Comparisons[0]
	switch comparison.Operator {
	case ComparisonGreaterThan, ComparisonGreaterThanOrEqual,
		ComparisonLessThan, ComparisonLessThanOrEqual:
	case ComparisonEqual, ComparisonNotEqual:
		return nil, ErrPreviewUnsupportedComparison
	default:
		return nil, ErrPreviewUnsupportedComparison
	}
	field := evidence.fields[comparison.Pointer]
	if field == nil || field.info.Kind != devices.StateFieldNumeric {
		return nil, ErrPreviewUnsupportedField
	}
	values := make([]float64, 0, len(field.cells))
	for _, cell := range field.cells {
		selected := cell.Min
		if comparison.Operator == ComparisonLessThan || comparison.Operator == ComparisonLessThanOrEqual {
			selected = cell.Max
		}
		value, numeric := jsonNumberValueFromRaw(selected)
		if numeric {
			values = append(values, value)
		}
	}
	if len(values) < ProposalMinimumSamples {
		return nil, ErrPreviewInsufficientHistory
	}
	center := baselineMedian(values)
	extreme := slices.Max(values)
	if comparison.Operator == ComparisonLessThan || comparison.Operator == ComparisonLessThanOrEqual {
		extreme = slices.Min(values)
	}
	const steps = 11
	seen := make(map[float64]bool, steps+1)
	candidates := make([]proposalCandidate, 0, steps+1)
	for index := 0; index <= steps; index++ {
		value := twoSignificantFigures(center + (extreme-center)*float64(index)/steps)
		if seen[value] {
			continue
		}
		seen[value] = true
		candidate := trigger
		bodyCopy := body
		comparisonCopy := comparison
		comparisonCopy.Operand = json.RawMessage(fmt.Sprintf("%g", value))
		bodyCopy.Comparisons = []ObservationComparison{comparisonCopy}
		candidate.Body = bodyCopy
		candidates = append(candidates, proposalCandidate{
			trigger: candidate, value: append(json.RawMessage(nil), comparisonCopy.Operand...),
		})
	}
	return candidates, nil
}

func deviationCandidates(
	trigger Trigger,
	evidence previewEvidence,
) ([]proposalCandidate, error) {
	body, ok := trigger.Body.(HeldBaselineTrigger)
	if !ok || evidence.baseline == nil {
		return nil, ErrPreviewUnsupportedComparison
	}
	if len(evidence.baseline.baselines) < ProposalMinimumSamples {
		return nil, ErrPreviewInsufficientHistory
	}
	candidates := make([]proposalCandidate, 0, len(ProposalDeviationsLadder))
	for _, deviations := range ProposalDeviationsLadder {
		candidate := trigger
		body.Deviations = deviations
		candidate.Body = body
		candidates = append(candidates, proposalCandidate{
			trigger: candidate, value: json.RawMessage(strconv.FormatFloat(deviations, 'g', -1, 64)),
		})
	}
	return withMinimumMatches(candidates, evidence)
}

// twoSignificantFigures rounds one value to two significant digits.
func twoSignificantFigures(value float64) float64 {
	if value == 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return value
	}
	const decimalBase = 10
	scale := math.Pow(decimalBase, 1-math.Floor(math.Log10(math.Abs(value))))
	return math.Round(value*scale) / scale
}
