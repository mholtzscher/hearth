package mcpapi

import (
	"context"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// Automations exposes definition management, manual admission, and history to MCP handlers.
type Automations interface {
	PresentAutomation(context.Context, automations.Presentation) (automations.Artifact, error)
	CreateAutomation(context.Context, automations.Definition) (automations.Record, error)
	GetAutomation(context.Context, automations.AutomationID) (automations.Record, error)
	ListAutomations(
		context.Context,
		automations.ListAutomationsParams,
	) (automations.Page[automations.Record], error)
	ReplaceAutomation(
		context.Context,
		automations.AutomationID,
		int64,
		automations.Definition,
	) (automations.Record, error)
	DeleteAutomation(context.Context, automations.AutomationID, int64) error
	StartManualRun(context.Context, automations.ManualRunInput) (automations.Run, error)
	GetHistoryEntry(context.Context, automations.AutomationID, string) (automations.HistoryEntry, error)
	ListHistory(
		context.Context,
		automations.ListHistoryParams,
	) (automations.Page[automations.HistorySummary], error)
	PreviewTrigger(
		context.Context,
		automations.TriggerPreviewInput,
	) (automations.TriggerPreview, error)
	ProposeTrigger(
		context.Context,
		automations.TriggerProposalInput,
	) (automations.TriggerProposal, error)
}

// handler owns the Automation MCP operations.
type handler struct {
	automations Automations
}
