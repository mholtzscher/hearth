package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// triggerProposalRequestMaxBytes bounds one proposal request.
const triggerProposalRequestMaxBytes = 131072

const proposalMaxMatchesBound = 20

//nolint:goconst // Operation metadata stays literal at registration.
func registerProposeTrigger(api huma.API, handler *handler) {
	responses := problemResponses(api, http.StatusBadRequest, http.StatusUnprocessableEntity,
		http.StatusRequestEntityTooLarge, http.StatusInternalServerError)
	responses["404"] = previewNotFoundResponse(api)
	huma.Register(api, huma.Operation{
		OperationID:      "propose-automation-trigger",
		Method:           http.MethodPost,
		Path:             "/automations/trigger-proposals",
		Summary:          "Choose one hold Trigger value by match count",
		Tags:             []string{"Automations"},
		DefaultStatus:    http.StatusOK,
		MaxBodyBytes:     triggerProposalRequestMaxBytes,
		SkipValidateBody: true,
		RequestBody: &huma.RequestBody{Required: true, Content: map[string]*huma.MediaType{
			jsonContentType: {Schema: proposalRequestSchema()},
		}},
		Responses: responses,
	}, handler.proposeTrigger)
}

// ProposeTriggerInput owns bounded raw-body decoding while the published schema
// names the canonical Trigger, solve field, and range.
type ProposeTriggerInput struct {
	RawBody []byte
}

func (handler *handler) proposeTrigger(
	ctx context.Context,
	input *ProposeTriggerInput,
) (*TriggerProposalOutput, error) {
	request, err := decodeProposalRequest(input.RawBody)
	if errors.Is(err, errOneSidedRange) {
		return nil, newProblem(http.StatusUnprocessableEntity, "invalid_range", "trigger proposal range is invalid")
	}
	if err != nil {
		return nil, newProblem(http.StatusBadRequest, "invalid_query", "invalid trigger proposal request")
	}
	trigger, err := automations.DecodeTrigger(request.Trigger)
	if err != nil {
		return nil, newProblem(http.StatusUnprocessableEntity, "invalid_trigger", "invalid proposal Trigger")
	}
	var window devices.HistoryRange
	if request.Range != nil {
		window = devices.HistoryRange{From: request.Range.From, To: request.Range.To}
	}
	proposal, err := handler.automations.ProposeTrigger(ctx, automations.TriggerProposalInput{
		Trigger: trigger, Solve: automations.TriggerSolveField(request.Solve),
		MaxMatches: request.MaxMatches, Range: window,
	})
	if err != nil {
		if problem := previewHTTPError(err); problem != nil {
			return nil, problem
		}
		return nil, handler.mapError(ctx, "propose-automation-trigger", err)
	}
	body, err := proposalBody(proposal)
	if err != nil {
		return nil, newProblem(http.StatusInternalServerError, "internal_error", "internal error")
	}
	return &TriggerProposalOutput{Body: body}, nil
}

type proposalRequest struct {
	Trigger    json.RawMessage      `json:"trigger"`
	Solve      string               `json:"solve"`
	MaxMatches int                  `json:"max_matches,omitempty"`
	Range      *previewRequestRange `json:"range,omitempty"`
}

func decodeProposalRequest(raw []byte) (proposalRequest, error) {
	var request proposalRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return proposalRequest{}, err
	}
	if err := requireJSONEOF(decoder); err != nil {
		return proposalRequest{}, err
	}
	if len(request.Trigger) == 0 || request.Solve == "" {
		return proposalRequest{}, errors.New("trigger and solve are required")
	}
	if request.Range != nil && request.Range.From.IsZero() != request.Range.To.IsZero() {
		return proposalRequest{}, errOneSidedRange
	}
	return request, nil
}

// TriggerProposalOutput carries one typed proposal response.
type TriggerProposalOutput struct {
	Body triggerProposalBody
}

type triggerProposalBody struct {
	Trigger  json.RawMessage           `json:"trigger"`
	Preview  triggerPreviewBody        `json:"preview"`
	Ladder   []triggerLadderEntry      `json:"ladder"             nullable:"false"`
	Quantity *devices.QuantityMetadata `json:"quantity,omitempty"`
}

type triggerLadderEntry struct {
	Value      json.RawMessage `json:"value"`
	MatchCount int             `json:"match_count"`
}

func proposalBody(proposal automations.TriggerProposal) (triggerProposalBody, error) {
	trigger, err := automations.EncodeTrigger(proposal.Trigger)
	if err != nil {
		return triggerProposalBody{}, err
	}
	ladder := make([]triggerLadderEntry, len(proposal.Ladder))
	for index, candidate := range proposal.Ladder {
		ladder[index] = triggerLadderEntry{
			Value: append(json.RawMessage(nil), candidate.Value...), MatchCount: candidate.MatchCount,
		}
	}
	return triggerProposalBody{
		Trigger: trigger, Preview: newTriggerPreviewBody(proposal.Preview),
		Ladder: ladder, Quantity: proposal.Preview.Quantity,
	}, nil
}

func proposalRequestSchema() *huma.Schema {
	schema := triggerRequestSchema()
	schema.Required = []string{triggerMemberKey, "solve"}
	schema.Properties["solve"] = &huma.Schema{
		Type: huma.TypeString, Enum: []any{"for_seconds", "operand", "deviations"},
	}
	schema.Properties["max_matches"] = &huma.Schema{
		Type: huma.TypeInteger, Minimum: new(float64(0)), Maximum: new(float64(proposalMaxMatchesBound)),
	}
	return schema
}
