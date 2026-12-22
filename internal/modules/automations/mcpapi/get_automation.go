package mcpapi

import (
	"context"
	"encoding/json"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/internal/wire"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func registerGetAutomation(server *mcptools.Server, handler *handler) {
	mcptools.Register(server, mcptools.Tool[getAutomationToolInput, AutomationDetail]{
		Name:        "get_automation",
		Description: "Inspect an Automation revision and its complete canonical definition and current sequence progress, including rearming while waiting for the final predicate to clear. A date_time Condition uses household time at evaluation.",
		Handler:     handler.getAutomation,
	})
}

type getAutomationToolInput struct {
	AutomationID automationID `json:"automation_id" doc:"Canonical Hearth Automation ID"`
}

func (handler *handler) getAutomation(
	ctx context.Context,
	input getAutomationToolInput,
) (AutomationDetail, error) {
	record, err := handler.automations.GetAutomation(ctx, automations.AutomationID(input.AutomationID))
	if err != nil {
		return AutomationDetail{}, automationFailure(err, failureAutomationNotFound)
	}
	result, err := automationDetail(record)
	if err != nil {
		return AutomationDetail{}, mcptools.InternalToolError(err)
	}
	return result, nil
}

// Schema returns the canonical success contract.
func (AutomationDetail) Schema(_ huma.Registry) *huma.Schema {
	schema := detailSchema()
	schema.Extensions = map[string]any{
		canonicalDefinitionsKeyword: canonicalResultDefinitions(automations.AutomationDefinitionSchema()),
	}
	return schema
}

// AutomationDetail owns the MCP inspection projection; definition is canonical v1 JSON.
type AutomationDetail struct {
	SequenceStatuses []wire.SequenceStatusBody `json:"sequence_statuses,omitempty"`
	AutomationID     string                    `json:"automation_id"`
	Revision         int64                     `json:"revision"`
	CreatedAt        time.Time                 `json:"created_at"`
	UpdatedAt        time.Time                 `json:"updated_at"`
	Definition       json.RawMessage           `json:"definition"`
}

func automationDetail(record automations.Record) (AutomationDetail, error) {
	definition, err := automations.EncodeDefinition(record.Definition)
	if err != nil {
		return AutomationDetail{}, err
	}
	return AutomationDetail{AutomationID: string(record.ID), Revision: record.Revision,
		CreatedAt: record.CreatedAt, UpdatedAt: record.UpdatedAt, Definition: definition,
		SequenceStatuses: wire.SequenceStatuses(record.SequenceStatuses)}, nil
}

//nolint:goconst // Wire field names stay literal beside this operation's result contract.
func detailSchema() *huma.Schema {
	const maxSequenceStatuses = 32
	const maxSequenceStage = 8

	return &huma.Schema{
		Type: "object", AdditionalProperties: false,
		Properties: map[string]*huma.Schema{
			automationIDField: {Type: "string", MinLength: new(1)},
			"revision":        {Type: "integer", Minimum: new(float64(1))},
			"created_at":      {Type: "string", Format: "date-time"},
			"updated_at":      {Type: "string", Format: "date-time"},
			"definition":      {Ref: "#/$defs/definition"},
			"sequence_statuses": {
				Type: "array", MinItems: new(1), MaxItems: new(maxSequenceStatuses),
				Items: &huma.Schema{
					Type: "object", AdditionalProperties: false, Required: []string{"trigger_id", "stage"},
					Properties: map[string]*huma.Schema{
						"trigger_id": {Ref: "#/$defs/evidence/$defs/slug"},
						"stage": {
							Type:    "integer",
							Minimum: new(float64(1)),
							Maximum: new(float64(maxSequenceStage)),
						},
						"rearming": {Type: "boolean", Enum: []any{true}},
						"due_at":   {Type: "string", Format: "date-time"},
						"deadline": {Type: "string", Format: "date-time"},
					},
				},
			},
		},
		Required: []string{automationIDField, "revision", "created_at", "updated_at", "definition"},
	}
}
