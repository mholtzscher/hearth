package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"reflect"
	"strconv"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// Automation problem documents and request bodies share two content types across
// this package's operations.
const (
	problemContentType = "application/problem+json"
	jsonContentType    = "application/json"
)

// automationProblemError is one RFC 9457 problem with a stable machine-readable
// code and optional safe, structured diagnostics.
type automationProblemError struct {
	huma.ErrorModel

	Code        string                 `json:"code"`
	Diagnostics []definitionDiagnostic `json:"diagnostics,omitempty"`
}

// Schema retains the domain's required base fields despite native omitempty tags.
func (automationProblemError) Schema(registry huma.Registry) *huma.Schema {
	type fields automationProblemError
	schema := huma.SchemaFromType(registry, reflect.TypeFor[fields]())
	schema.Required = append(schema.Required, "type", "title", "status", "detail")
	return schema
}

// previewNotFoundResponse publishes the domain 404 beside Huma's standard body
// for preview and proposal only, without widening other operations' 404 schema.
func previewNotFoundResponse(api huma.API) *huma.Response {
	registry := api.OpenAPI().Components.Schemas
	domain := registry.Schema(reflect.TypeFor[automationProblemError](), false, "")
	framework := registry.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")
	return &huma.Response{
		Description: http.StatusText(http.StatusNotFound),
		Content: map[string]*huma.MediaType{problemContentType: {
			Schema: &huma.Schema{AnyOf: []*huma.Schema{domain, framework}},
		}},
	}
}

// previewHTTPError maps a preview or proposal domain failure; nil means the
// caller's ordinary mapError owns the unexpected failure and its diagnostic.
func previewHTTPError(err error) error {
	switch {
	case errors.Is(err, automations.ErrPreviewInvalidQuery):
		return newProblem(http.StatusBadRequest, "invalid_query", "invalid trigger request")
	case errors.Is(err, devices.ErrEntityNotFound):
		return newProblem(http.StatusNotFound, "entity_not_found", "Entity not found")
	case errors.Is(err, automations.ErrPreviewInvalidTrigger),
		errors.Is(err, automations.ErrInvalidAutomation):
		return newProblem(http.StatusUnprocessableEntity, "invalid_trigger", "invalid preview Trigger")
	case errors.Is(err, automations.ErrPreviewUnsupportedTriggerKind):
		return newProblem(
			http.StatusUnprocessableEntity,
			"unsupported_trigger_kind",
			"only hold Triggers can be previewed",
		)
	case errors.Is(err, automations.ErrPreviewUnsupportedField):
		return newProblem(http.StatusUnprocessableEntity, "unsupported_field", "Trigger field is not supported")
	case errors.Is(err, automations.ErrPreviewUnsupportedComparison):
		return newProblem(
			http.StatusUnprocessableEntity,
			"unsupported_comparison",
			"Trigger comparison is not supported",
		)
	case errors.Is(err, automations.ErrPreviewInvalidRange):
		return newProblem(http.StatusUnprocessableEntity, "invalid_range", "trigger range is invalid")
	case errors.Is(err, automations.ErrPreviewQueryLimit):
		return newProblem(http.StatusUnprocessableEntity, "query_limit", "trigger evidence exceeds its row bound")
	case errors.Is(err, automations.ErrPreviewInsufficientHistory):
		return newProblem(
			http.StatusUnprocessableEntity,
			"insufficient_history",
			"history is insufficient for a proposal",
		)
	default:
		return nil
	}
}

func (handler *handler) mapError(ctx context.Context, operation string, err error) error {
	prefix := ""
	if operation == "replace-automation" {
		prefix = "/definition"
	}
	problem := mapDomainErrorAt(err, prefix)
	status, ok := errors.AsType[huma.StatusError](problem)
	if ok && status.GetStatus() == http.StatusInternalServerError {
		// Manual admission already diagnoses unusable Condition State in the
		// service, before returning. Other operations do not share that owner.
		if operation != "start-automation-run" || !errors.Is(err, devices.ErrEntityStateSnapshotCorrupt) {
			handler.logInternalFailure(ctx, operation, "service", err)
		}
	}
	return problem
}

func (handler *handler) logInternalFailure(ctx context.Context, operation, stage string, cause error) {
	if expectedRequestCancellation(ctx, cause) {
		return
	}
	handler.logger.ErrorContext(ctx, "automation HTTP operation failed",
		slog.String("event", "automation.http_internal_failure"),
		slog.String("operation", operation), slog.String("stage", stage),
		slog.String("error_code", "internal_error"), slog.String("error_type", fmt.Sprintf("%T", cause)),
	)
}

func expectedRequestCancellation(ctx context.Context, err error) bool {
	ownerErr := ctx.Err()
	if ownerErr == nil {
		return false
	}
	for err != nil {
		if err == ownerErr { //nolint:errorlint // Require the exact owner sentinel in a single-cause chain.
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

func newProblem(status int, code, detail string) *automationProblemError {
	return &automationProblemError{
		Type: "about:blank", Title: http.StatusText(status), Status: status, Detail: detail, Code: code,
	}
}

// problemResponses publishes domain problems alongside framework failures for
// statuses that Huma can return before or outside the operation handler.
func problemResponses(api huma.API, statuses ...int) map[string]*huma.Response {
	registry := api.OpenAPI().Components.Schemas
	domain := registry.Schema(reflect.TypeFor[automationProblemError](), false, "")
	responses := make(map[string]*huma.Response, len(statuses))
	for _, status := range statuses {
		schema := domain
		switch status {
		case http.StatusBadRequest,
			http.StatusUnprocessableEntity,
			http.StatusRequestEntityTooLarge,
			http.StatusInternalServerError:
			schema = &huma.Schema{AnyOf: []*huma.Schema{
				domain, registry.Schema(reflect.TypeFor[huma.ErrorModel](), true, ""),
			}}
		case http.StatusUnsupportedMediaType:
			schema = registry.Schema(reflect.TypeFor[huma.ErrorModel](), true, "")
		}
		responses[strconv.Itoa(status)] = &huma.Response{
			Description: http.StatusText(status),
			Content:     map[string]*huma.MediaType{problemContentType: {Schema: schema}},
		}
	}
	return responses
}

// mapDomainError translates one module error into an HTTP problem without leaking internal text.
func mapDomainError(err error) error {
	return mapDomainErrorAt(err, "")
}

func mapDomainErrorAt(err error, prefix string) error {
	if definition, ok := errors.AsType[*automations.DefinitionError](
		err,
	); ok && len(definition.Issues) > 0 {
		detail := "invalid automation request"
		if definition.Issues[0].Path != "" {
			detail += " at " + prefix + definition.Issues[0].Path
		}
		problem := newProblem(
			http.StatusBadRequest,
			"invalid_automation",
			detail,
		)
		problem.Diagnostics = definitionDiagnostics(definition.Issues, prefix)
		return problem
	}
	if reference, ok := errors.AsType[*automations.FunctionReferenceError](err); ok {
		problem := newProblem(
			http.StatusUnprocessableEntity,
			"invalid_function_reference",
			"invalid automation Function reference",
		)
		problem.Errors = []*huma.ErrorDetail{
			{
				Location: definitionLocation(
					prefix + functionReferencePath(reference),
				),
				Message: "step " + string(reference.StepID) + ": " + reference.ReasonCode,
			},
		}
		problem.Diagnostics = []definitionDiagnostic{
			{
				Code:   reference.ReasonCode,
				Path:   prefix + functionReferencePath(reference),
				StepID: string(reference.StepID),
			},
		}
		return problem
	}
	switch {
	case errors.Is(err, automations.ErrAutomationNotFound), errors.Is(err, automations.ErrHistoryNotFound):
		return newProblem(http.StatusNotFound, "not_found", "automation resource not found")
	case errors.Is(err, automations.ErrRevisionConflict):
		return newProblem(http.StatusConflict, "revision_conflict", "automation revision conflict")
	case errors.Is(err, automations.ErrAutomationBusy):
		return newProblem(http.StatusConflict, "automation_busy", "automation already has a running run")
	case errors.Is(err, automations.ErrAutomationConditionsBlocked):
		if blocked, ok := errors.AsType[*automations.ConditionsBlockedError](err); ok {
			return newConditionBlockedProblem(blocked)
		}
		return newProblem(http.StatusConflict, "conditions_blocked", "automation conditions prevented manual admission")
	case errors.Is(err, automations.ErrConditionSnapshotRequired):
		return newProblem(
			http.StatusServiceUnavailable,
			"condition_snapshot_unavailable",
			"automation condition state is unavailable",
		)
	case errors.Is(err, automations.ErrAdmissionUnavailable):
		return newProblem(
			http.StatusServiceUnavailable, "admission_unavailable", "automation admission is unavailable",
		)
	case errors.Is(err, automations.ErrInvalidAutomation):
		return newProblem(http.StatusBadRequest, "invalid_automation", "invalid automation request")
	default:
		return newProblem(http.StatusInternalServerError, "internal_error", "internal error")
	}
}
