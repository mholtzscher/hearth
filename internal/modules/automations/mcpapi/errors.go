package mcpapi

import (
	"errors"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

type failureCode string

const (
	failureNone                 failureCode = ""
	failureAutomationNotFound   failureCode = "automation_not_found"
	failureHistoryEntryNotFound failureCode = "automation_history_entry_not_found"
	invalidAutomationCode                   = "invalid_automation"
	failureInvalidQuery                     = "invalid_query"
	failureInvalidTrigger                   = "invalid_trigger"
)

// automationFailure classifies domain outcomes without reconstructing HTTP errors.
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

func automationFailure(err error, missing failureCode) *mcptools.ToolError {
	if modeled, ok := errors.AsType[*mcptools.ToolError](err); ok {
		return modeled
	}
	if definition, ok := errors.AsType[*automations.DefinitionError](err); ok && len(definition.Issues) > 0 {
		return &mcptools.ToolError{
			Code:    invalidAutomationCode,
			Message: "invalid automation request",
			Details: map[string]any{
				"path":        definition.Issues[0].Path,
				"diagnostics": definitionDiagnostics(definition.Issues),
			},
		}
	}
	if reference, ok := errors.AsType[*automations.FunctionReferenceError](err); ok {
		return &mcptools.ToolError{
			Code:    invalidAutomationCode,
			Message: "invalid automation Function reference",
			Details: map[string]any{
				"step_id":     string(reference.StepID),
				"reason_code": reference.ReasonCode,
				"diagnostics": functionReferenceDiagnostics(reference),
			},
		}
	}
	var code, message string
	switch {
	case errors.Is(err, automations.ErrAutomationNotFound), errors.Is(err, automations.ErrHistoryNotFound):
		code, message = string(missing), "automation resource not found"
		if code == "" {
			code = "not_found"
		}
	case errors.Is(err, automations.ErrRevisionConflict):
		code, message = "revision_conflict", "automation revision conflict"
	case errors.Is(err, automations.ErrAutomationBusy):
		code, message = "automation_busy", "automation already has a running run"
	case errors.Is(err, automations.ErrAutomationConditionsBlocked):
		code, message = "conditions_blocked", "automation conditions prevented manual admission"
		if blocked, ok := errors.AsType[*automations.ConditionsBlockedError](err); ok {
			switch blocked.Reason {
			case automations.SkipConditionsFalse:
				code = "conditions_false"
			case automations.SkipConditionsUnknown:
				code = "conditions_unknown"
			case automations.SkipBusy, automations.SkipStaleFact:
			}
			return &mcptools.ToolError{Code: code, Message: message, Details: map[string]any{
				"history_id":  string(blocked.SkipID),
				"history_url": "/v1/automations/" + string(blocked.AutomationID) + "/history/" + string(blocked.SkipID),
			}}
		}
	case errors.Is(err, automations.ErrConditionSnapshotRequired):
		code, message = "condition_snapshot_unavailable", "automation condition state is unavailable"
	case errors.Is(err, automations.ErrAdmissionUnavailable):
		code, message = "admission_unavailable", "automation admission is unavailable"
	case errors.Is(err, automations.ErrInvalidAutomation):
		code, message = invalidAutomationCode, "invalid automation request"
	default:
		return mcptools.InternalToolError(err)
	}
	return &mcptools.ToolError{Code: code, Message: message}
}
