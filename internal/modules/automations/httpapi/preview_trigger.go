package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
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
		http.StatusRequestEntityTooLarge, http.StatusInternalServerError)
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
	if errors.Is(err, errOneSidedRange) {
		return nil, newProblem(http.StatusUnprocessableEntity, "invalid_range", "trigger preview range is invalid")
	}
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
		if problem := previewHTTPError(err); problem != nil {
			return nil, problem
		}
		return nil, handler.mapError(ctx, "preview-automation-trigger", err)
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
	if err := requireJSONEOF(decoder); err != nil {
		return previewRequest{}, err
	}
	if len(request.Trigger) == 0 {
		return previewRequest{}, errors.New("trigger is required")
	}
	if request.Range != nil && request.Range.From.IsZero() != request.Range.To.IsZero() {
		return previewRequest{}, errOneSidedRange
	}
	return request, nil
}

var errOneSidedRange = errors.New("range needs both from and to")

// requireJSONEOF rejects trailing bytes after the one request document.
func requireJSONEOF(decoder *json.Decoder) error {
	var trailing any
	err := decoder.Decode(&trailing)
	if errors.Is(err, io.EOF) {
		return nil
	}
	if err == nil {
		return errors.New("trailing JSON document")
	}
	return err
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
