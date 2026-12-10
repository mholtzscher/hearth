package mcpapi

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func registerPreviewAutomationTrigger(server *mcptools.Server, handler *handler) {
	mcptools.Register(server, mcptools.Tool[previewAutomationTriggerInput, TriggerPreview]{
		Name:        "preview_automation_trigger",
		Description: "Estimate what one unsaved hold Trigger would have done over retained history",
		Handler:     handler.previewAutomationTrigger,
	})
}

type previewAutomationTriggerInput struct {
	Trigger json.RawMessage `json:"trigger"         doc:"One canonical definition Trigger object"`
	Range   *previewRange   `json:"range,omitempty" doc:"Retained evidence range; defaults to the Observation retention window"`
}

type previewRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

func (handler *handler) previewAutomationTrigger(
	ctx context.Context,
	input previewAutomationTriggerInput,
) (TriggerPreview, error) {
	if len(input.Trigger) == 0 {
		return TriggerPreview{}, &mcptools.ToolError{
			Code: failureInvalidQuery, Message: "trigger preview request is invalid",
		}
	}
	trigger, err := automations.DecodeTrigger(input.Trigger)
	if err != nil {
		return TriggerPreview{}, &mcptools.ToolError{
			Code: failureInvalidTrigger, Message: "invalid preview Trigger",
		}
	}
	var window devices.HistoryRange
	if input.Range != nil {
		window = devices.HistoryRange{From: input.Range.From, To: input.Range.To}
	}
	preview, err := handler.automations.PreviewTrigger(ctx, automations.TriggerPreviewInput{
		Trigger: trigger, Range: window,
	})
	if err != nil {
		return TriggerPreview{}, previewToolError(err)
	}
	return previewResult(preview), nil
}

// TriggerPreview is the snake_case MCP projection of one trigger preview.
type TriggerPreview struct {
	Range        TriggerPreviewRange       `json:"range"`
	EvidenceFrom *time.Time                `json:"evidence_from,omitempty"`
	MatchCount   int                       `json:"match_count"`
	Matches      []TriggerPreviewMatch     `json:"matches"                 nullable:"false"`
	Truncated    bool                      `json:"truncated"`
	Quantity     *devices.QuantityMetadata `json:"quantity,omitempty"`
}

type TriggerPreviewRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type TriggerPreviewMatch struct {
	StartedAt time.Time       `json:"started_at"`
	DueAt     time.Time       `json:"due_at"`
	EndedAt   *time.Time      `json:"ended_at,omitempty"`
	Evidence  json.RawMessage `json:"evidence"`
}

func previewResult(preview automations.TriggerPreview) TriggerPreview {
	matches := make([]TriggerPreviewMatch, len(preview.Matches))
	for index, match := range preview.Matches {
		matches[index] = TriggerPreviewMatch{
			StartedAt: match.StartedAt, DueAt: match.DueAt, EndedAt: match.EndedAt,
			Evidence: append(json.RawMessage(nil), match.Evidence...),
		}
	}
	return TriggerPreview{
		Range:        TriggerPreviewRange{From: preview.Range.From, To: preview.Range.To},
		EvidenceFrom: evidenceFrom(preview.EvidenceFrom), MatchCount: preview.MatchCount,
		Matches: matches, Truncated: preview.Truncated, Quantity: preview.Quantity,
	}
}

// evidenceFrom omits the earliest-evidence time when the range held no retained evidence.
func evidenceFrom(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

func previewToolError(err error) *mcptools.ToolError {
	switch {
	case errors.Is(err, automations.ErrPreviewInvalidQuery):
		return &mcptools.ToolError{Code: failureInvalidQuery, Message: "trigger preview request is invalid"}
	case errors.Is(err, devices.ErrEntityNotFound):
		return &mcptools.ToolError{Code: "entity_not_found", Message: "Entity not found"}
	case errors.Is(err, automations.ErrPreviewInvalidTrigger),
		errors.Is(err, automations.ErrInvalidAutomation):
		return &mcptools.ToolError{Code: failureInvalidTrigger, Message: "invalid preview Trigger"}
	case errors.Is(err, automations.ErrPreviewUnsupportedTriggerKind):
		return &mcptools.ToolError{Code: "unsupported_trigger_kind", Message: "only hold Triggers can be previewed"}
	case errors.Is(err, automations.ErrPreviewUnsupportedField):
		return &mcptools.ToolError{Code: "unsupported_field", Message: "Trigger field is not supported"}
	case errors.Is(err, automations.ErrPreviewUnsupportedComparison):
		return &mcptools.ToolError{Code: "unsupported_comparison", Message: "Trigger comparison is not supported"}
	case errors.Is(err, automations.ErrPreviewInvalidRange):
		return &mcptools.ToolError{Code: "invalid_range", Message: "trigger preview range is invalid"}
	case errors.Is(err, automations.ErrPreviewQueryLimit):
		return &mcptools.ToolError{Code: "query_limit", Message: "trigger preview evidence exceeds its row bound"}
	default:
		return mcptools.InternalToolError(err)
	}
}
