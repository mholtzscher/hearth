package mcpapi

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func registerProposeAutomationTrigger(server *mcptools.Server, handler *handler) {
	mcptools.Register(server, mcptools.Tool[proposeAutomationTriggerInput, AutomationTriggerProposal]{
		Name: "propose_automation_trigger",
		Description: "Choose a hold Trigger threshold by match count before presenting a detection. " +
			"Returns the solved Trigger, its preview, and the candidate ladder.",
		Handler: handler.proposeAutomationTrigger,
	})
}

type proposeAutomationTriggerInput struct {
	Trigger    json.RawMessage `json:"trigger"               doc:"One canonical definition Trigger object"`
	Solve      string          `json:"solve"                 doc:"for_seconds, operand, or deviations"`
	MaxMatches int             `json:"max_matches,omitempty" doc:"Most matches accepted up to the proposal maximum; omitted means 2"`
	Range      *previewRange   `json:"range,omitempty"       doc:"Retained evidence range; defaults to the Observation retention window"`
}

func (handler *handler) proposeAutomationTrigger(
	ctx context.Context,
	input proposeAutomationTriggerInput,
) (AutomationTriggerProposal, error) {
	if len(input.Trigger) == 0 || input.Solve == "" {
		return AutomationTriggerProposal{}, &mcptools.ToolError{
			Code: failureInvalidQuery, Message: "trigger proposal request is invalid",
		}
	}
	trigger, err := automations.DecodeTrigger(input.Trigger)
	if err != nil {
		return AutomationTriggerProposal{}, &mcptools.ToolError{
			Code: failureInvalidTrigger, Message: "invalid proposal Trigger",
		}
	}
	var window devices.HistoryRange
	if input.Range != nil {
		window = devices.HistoryRange{From: input.Range.From, To: input.Range.To}
	}
	proposal, err := handler.automations.ProposeTrigger(ctx, automations.TriggerProposalInput{
		Trigger: trigger, Solve: automations.TriggerSolveField(input.Solve),
		MaxMatches: input.MaxMatches, Range: window,
	})
	if err != nil {
		return AutomationTriggerProposal{}, proposalToolError(err)
	}
	result, err := automationTriggerProposal(proposal)
	if err != nil {
		return AutomationTriggerProposal{}, mcptools.InternalToolError(err)
	}
	return result, nil
}

// AutomationTriggerProposal is one solved Trigger, its preview, and the ladder.
type AutomationTriggerProposal struct {
	Trigger  json.RawMessage           `json:"trigger"`
	Preview  TriggerPreview            `json:"preview"`
	Ladder   []TriggerLadderEntry      `json:"ladder"             nullable:"false"`
	Quantity *devices.QuantityMetadata `json:"quantity,omitempty"`
}

type TriggerLadderEntry struct {
	Value      json.RawMessage `json:"value"`
	MatchCount int             `json:"match_count"`
}

func automationTriggerProposal(proposal automations.TriggerProposal) (AutomationTriggerProposal, error) {
	trigger, err := automations.EncodeTrigger(proposal.Trigger)
	if err != nil {
		return AutomationTriggerProposal{}, err
	}
	ladder := make([]TriggerLadderEntry, len(proposal.Ladder))
	for index, candidate := range proposal.Ladder {
		ladder[index] = TriggerLadderEntry{
			Value: append(json.RawMessage(nil), candidate.Value...), MatchCount: candidate.MatchCount,
		}
	}
	return AutomationTriggerProposal{
		Trigger: trigger, Preview: previewResult(proposal.Preview), Ladder: ladder,
		Quantity: proposal.Preview.Quantity,
	}, nil
}

func proposalToolError(err error) *mcptools.ToolError {
	if errors.Is(err, automations.ErrPreviewInsufficientHistory) {
		return &mcptools.ToolError{Code: "insufficient_history", Message: "history is insufficient for a proposal"}
	}
	return previewToolError(err)
}
