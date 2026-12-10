package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// triggerPreviewRequestMaxBytes bounds one preview request.
const triggerPreviewRequestMaxBytes = 131072

const (
	triggerMemberKey     = "trigger"
	dateTimeSchemaFormat = "date-time"
)

//nolint:goconst // Operation metadata stays literal at registration.
func registerPreviewTrigger(api huma.API, handler *handler) {
	responses := problemResponses(api, http.StatusBadRequest, http.StatusUnprocessableEntity,
		http.StatusInternalServerError)
	responses["404"] = previewNotFoundResponse(api)
	huma.Register(api, huma.Operation{
		OperationID:      "preview-automation-trigger",
		Method:           http.MethodPost,
		Path:             "/automations/trigger-previews",
		Summary:          "Estimate what one hold Trigger would have done",
		Tags:             []string{"Automations"},
		DefaultStatus:    http.StatusOK,
		MaxBodyBytes:     triggerPreviewRequestMaxBytes,
		SkipValidateBody: true,
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			jsonContentType: {Schema: triggerRequestSchema()},
		}},
		Responses: responses,
	}, handler.previewTrigger)
}

// previewNotFoundResponse publishes the domain 404 beside Huma's standard body
// for this operation only, without widening other operations' 404 schema.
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

// triggerRequestSchema publishes the request wrapper used by preview and
// proposal. The Trigger member refs the canonical Trigger component.
func triggerRequestSchema() *huma.Schema {
	return &huma.Schema{
		Type: huma.TypeObject, AdditionalProperties: false, Required: []string{triggerMemberKey},
		Properties: map[string]*huma.Schema{
			triggerMemberKey: {Ref: "#/components/schemas/AutomationTrigger"},
			"range": {
				Type: huma.TypeObject, AdditionalProperties: false,
				Required: []string{"from", "to"},
				Properties: map[string]*huma.Schema{
					"from": {Type: huma.TypeString, Format: dateTimeSchemaFormat},
					"to":   {Type: huma.TypeString, Format: dateTimeSchemaFormat},
				},
			},
		},
	}
}

// PreviewTriggerInput owns bounded raw-body decoding so malformed JSON is a
// 400 invalid_query rather than a framework validation problem.
type PreviewTriggerInput struct {
	RawBody []byte
}

func (handler *handler) previewTrigger(
	ctx context.Context,
	input *PreviewTriggerInput,
) (*TriggerPreviewOutput, error) {
	request, err := decodePreviewRequest(input.RawBody)
	if err != nil {
		return nil, newProblem(http.StatusBadRequest, "invalid_query", "invalid trigger preview request")
	}
	trigger, err := automations.DecodeTrigger(request.Trigger)
	if err != nil {
		return nil, newProblem(http.StatusUnprocessableEntity, "invalid_trigger", "invalid preview Trigger")
	}
	var window devices.HistoryRange
	if request.Range != nil {
		window = devices.HistoryRange{From: request.Range.From, To: request.Range.To}
	}
	preview, err := handler.automations.PreviewTrigger(ctx, automations.TriggerPreviewInput{
		Trigger: trigger, Range: window,
	})
	if err != nil {
		return nil, previewHTTPError(err)
	}
	return &TriggerPreviewOutput{Body: newTriggerPreviewBody(preview)}, nil
}

type previewRequest struct {
	Trigger json.RawMessage      `json:"trigger"`
	Range   *previewRequestRange `json:"range,omitempty"`
}

type previewRequestRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

func decodePreviewRequest(raw []byte) (previewRequest, error) {
	var request previewRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return previewRequest{}, err
	}
	if len(request.Trigger) == 0 {
		return previewRequest{}, errors.New("trigger is required")
	}
	return request, nil
}

// TriggerPreviewOutput carries one snake_case preview response.
type TriggerPreviewOutput struct {
	Body triggerPreviewBody
}

type triggerPreviewBody struct {
	Range        triggerPreviewRange       `json:"range"`
	EvidenceFrom *time.Time                `json:"evidence_from,omitempty"`
	MatchCount   int                       `json:"match_count"`
	Matches      []triggerPreviewMatch     `json:"matches"                 nullable:"false"`
	Truncated    bool                      `json:"truncated"`
	Quantity     *devices.QuantityMetadata `json:"quantity,omitempty"`
}

type triggerPreviewRange struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type triggerPreviewMatch struct {
	StartedAt time.Time       `json:"started_at"`
	DueAt     time.Time       `json:"due_at"`
	EndedAt   *time.Time      `json:"ended_at,omitempty"`
	Evidence  json.RawMessage `json:"evidence"`
}

func newTriggerPreviewBody(preview automations.TriggerPreview) triggerPreviewBody {
	matches := make([]triggerPreviewMatch, len(preview.Matches))
	for index, match := range preview.Matches {
		matches[index] = triggerPreviewMatch{
			StartedAt: match.StartedAt, DueAt: match.DueAt, EndedAt: match.EndedAt,
			Evidence: append(json.RawMessage(nil), match.Evidence...),
		}
	}
	return triggerPreviewBody{
		Range:        triggerPreviewRange{From: preview.Range.From, To: preview.Range.To},
		EvidenceFrom: evidenceFrom(preview.EvidenceFrom),
		MatchCount:   preview.MatchCount,
		Matches:      matches,
		Truncated:    preview.Truncated,
		Quantity:     preview.Quantity,
	}
}

// evidenceFrom omits the earliest-evidence time when the range held no retained evidence.
func evidenceFrom(at time.Time) *time.Time {
	if at.IsZero() {
		return nil
	}
	return &at
}

func previewHTTPError(err error) error {
	switch {
	case errors.Is(err, automations.ErrPreviewInvalidQuery):
		return newProblem(http.StatusBadRequest, "invalid_query", "invalid trigger preview request")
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
		return newProblem(http.StatusUnprocessableEntity, "invalid_range", "trigger preview range is invalid")
	case errors.Is(err, automations.ErrPreviewQueryLimit):
		return newProblem(
			http.StatusUnprocessableEntity,
			"query_limit",
			"trigger preview evidence exceeds its row bound",
		)
	case errors.Is(err, automations.ErrPreviewInsufficientHistory):
		return newProblem(
			http.StatusUnprocessableEntity,
			"insufficient_history",
			"history is insufficient for a proposal",
		)
	default:
		return newProblem(http.StatusInternalServerError, "internal_error", "internal error")
	}
}
