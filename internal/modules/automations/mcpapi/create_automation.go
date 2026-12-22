package mcpapi

import (
	"context"

	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func registerCreateAutomation(server *mcptools.Server, handler *handler) {
	mcptools.Register(server, mcptools.Tool[createAutomationToolInput, AutomationReceipt]{
		Name:        "create_automation",
		Description: "Create an Automation and return its committed identity and revision receipt using definition schema v1. A sequence Trigger has 1–8 ordered stages, each containing only entity_id, comparisons and for_seconds. Only multi-stage sequences may set within_seconds, measured from first confirmation. Every Step requires kind, including command. Observation comparisons address the Observation value directly: use value_pointer \"\" for scalar values and never /state/value; the pointer alias is invalid." + dateTimeConditionHelp,
		Handler:     handler.createAutomation,
	})
}

type createAutomationToolInput struct {
	Definition definitionValue `json:"definition" doc:"The strict Automation definition document"`
}

func (handler *handler) createAutomation(
	ctx context.Context,
	input createAutomationToolInput,
) (AutomationReceipt, error) {
	record, err := handler.automations.CreateAutomation(ctx, input.Definition.value)
	if err != nil {
		return AutomationReceipt{}, automationFailure(err, failureNone)
	}
	return automationReceipt(record), nil
}
