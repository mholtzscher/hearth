package mcpapi

import (
	"context"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func registerReplaceAutomation(server *mcptools.Server, handler *handler) {
	mcptools.Register(server, mcptools.Tool[replaceAutomationToolInput, AutomationReceipt]{
		Name:        "replace_automation",
		Description: "Replace an Automation and return its committed identity and revision receipt using definition schema v1. A sequence Trigger has 1–8 ordered stages, each containing only entity_id, comparisons and for_seconds. Only multi-stage sequences may set within_seconds, measured from first confirmation. Every Step requires kind, including command. Observation comparisons address the Observation value directly: use value_pointer \"\" for scalar values and never /state/value; the pointer alias is invalid." + dateTimeConditionHelp,
		Handler:     handler.replaceAutomation,
	})
}

type replaceAutomationToolInput struct {
	AutomationID     automationID     `json:"automation_id"     doc:"Canonical Hearth Automation ID"`
	ExpectedRevision expectedRevision `json:"expected_revision" doc:"Current revision the replacement expects"`
	Definition       definitionValue  `json:"definition"        doc:"The replacement strict Automation definition document"`
}

func (handler *handler) replaceAutomation(
	ctx context.Context,
	input replaceAutomationToolInput,
) (AutomationReceipt, error) {
	record, err := handler.automations.ReplaceAutomation(
		ctx,
		automations.AutomationID(input.AutomationID),
		int64(input.ExpectedRevision),
		input.Definition.value,
	)
	if err != nil {
		return AutomationReceipt{}, automationFailure(err, failureAutomationNotFound)
	}
	return automationReceipt(record), nil
}
