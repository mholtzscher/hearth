package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/internal/apicursor"
)

//nolint:goconst // Operation metadata stays literal at registration.
func registerListHistory(api huma.API, handler *handler) {
	huma.Register(api, huma.Operation{
		OperationID: "list-automation-history",
		Method:      http.MethodGet,
		Path:        "/automations/{automation_id}/history",
		Summary:     "List Automation history",
		Tags:        []string{"Automations"},
		Responses: problemResponses(api,
			http.StatusBadRequest, http.StatusUnprocessableEntity, http.StatusInternalServerError),
	}, handler.listHistory)
}

// ListHistoryInput pages newest-first history for one Automation.
type ListHistoryInput struct {
	AutomationID string `path:"automation_id" doc:"Canonical Hearth Automation ID"`
	Limit        int    `                                                          query:"limit"  default:"50" minimum:"1" maximum:"200"`
	Cursor       string `                                                          query:"cursor"`

	Filter string `query:"filter" enum:"all,problems,completed,skipped,running" doc:"Run evidence and first-page counts"`
}

// AutomationHistoryCollectionOutput is a history page.
type AutomationHistoryCollectionOutput struct {
	Body AutomationHistoryCollectionBody
}

func (handler *handler) listHistory(
	ctx context.Context,
	input *ListHistoryInput,
) (*AutomationHistoryCollectionOutput, error) {
	id, err := automations.ParseAutomationID(input.AutomationID)
	if err != nil {
		return nil, newProblem(http.StatusBadRequest, "invalid_automation_id", "automation_id is not canonical")
	}
	params := automations.ListHistoryParams{
		AutomationID: id, Limit: input.Limit, Filter: automations.ActivityFilter(input.Filter),
	}
	if input.Cursor != "" {
		recordedAt, entryID, cursorErr := apicursor.DecodeHistory(input.Cursor, id)
		if cursorErr != nil {
			return nil, newProblem(http.StatusBadRequest, "invalid_cursor", "history cursor is invalid")
		}
		params.BeforeRecordedAt = recordedAt
		params.BeforeID = entryID
	}
	page, err := handler.automations.ListHistory(ctx, params)
	if err != nil {
		return nil, handler.mapError(ctx, "list-automation-history", err)
	}
	output := &AutomationHistoryCollectionOutput{}
	output.Body.Items = make([]AutomationHistorySummaryBody, len(page.Items))
	for index, item := range page.Items {
		output.Body.Items[index] = historySummaryBody(item)
	}
	output.Body.Counts = (*ActivityCountsBody)(page.Counts)
	if page.HasMore && len(page.Items) > 0 {
		last := page.Items[len(page.Items)-1]
		cursor, cursorErr := apicursor.EncodeHistory(last.AutomationID, last.RecordedAt, last.ID)
		if cursorErr != nil {
			handler.logInternalFailure(ctx, "list-automation-history", "mapping", cursorErr)
			return nil, newProblem(http.StatusInternalServerError, "internal_error", "internal error")
		}
		output.Body.NextCursor = &cursor
	}
	return output, nil
}

// AutomationHistorySummaryFields are the shared lightweight history projection.
type AutomationHistorySummaryFields struct {
	ID             string                  `json:"id"`
	AutomationID   string                  `json:"automation_id"`
	AutomationName string                  `json:"automation_name"`
	Revision       int64                   `json:"revision"`
	RecordedAt     time.Time               `json:"recorded_at"`
	Cause          HistorySummaryCauseBody `json:"cause"`
}

// AutomationHistoryCollectionBody is one newest-first history page.
type AutomationHistoryCollectionBody struct {
	Items      []AutomationHistorySummaryBody `json:"items"`
	NextCursor *string                        `json:"next_cursor,omitempty"`
	Counts     *ActivityCountsBody            `json:"counts,omitempty"`
}

// ActivityCountsBody reports overlapping totals across all retained history.
type ActivityCountsBody struct {
	All       int64 `json:"all"       minimum:"0"`
	Problems  int64 `json:"problems"  minimum:"0"`
	Completed int64 `json:"completed" minimum:"0"`
	Skipped   int64 `json:"skipped"   minimum:"0"`
	Running   int64 `json:"running"   minimum:"0"`
}

// HistorySummaryCauseBody omits sequence confirmations, which are checked on detail reads.
type HistorySummaryCauseBody struct {
	value json.Marshaler
}

func historySummaryCause(cause automations.AdmissionCause) HistorySummaryCauseBody {
	if _, ok := cause.(automations.SequenceCause); ok {
		return HistorySummaryCauseBody{value: json.RawMessage(`{"kind":"sequence"}`)}
	}
	return HistorySummaryCauseBody{value: admissionCauseBody(cause)}
}

func (body HistorySummaryCauseBody) MarshalJSON() ([]byte, error) {
	return body.value.MarshalJSON()
}

func historySummaryBody(summary automations.HistorySummary) AutomationHistorySummaryBody {
	body := AutomationHistorySummaryFields{
		ID:             summary.ID,
		AutomationID:   string(summary.AutomationID),
		AutomationName: summary.AutomationName,
		Revision:       summary.Revision,
		RecordedAt:     summary.RecordedAt,
		Cause:          historySummaryCause(summary.Cause),
	}
	return historySummaryVariantBody(body, summary)
}

// AutomationHistorySummaryBody contains a concrete Run or Skip summary.
// Condition labels are flattened only after selecting a concrete summary mode.
type AutomationHistorySummaryBody struct {
	Variant AutomationHistorySummaryVariant
}

//sumtype:decl
type AutomationHistorySummaryVariant interface{ isAutomationHistorySummaryBody() }

func (body AutomationHistorySummaryBody) MarshalJSON() ([]byte, error) {
	switch body.Variant.(type) {
	case UnevaluatedRunHistorySummaryBody, EvaluatedRunHistorySummaryBody,
		UnevaluatedSkipHistorySummaryBody, EvaluatedSkipHistorySummaryBody:
		return json.Marshal(body.Variant)
	default:
		return nil, fmt.Errorf("invalid history summary DTO %T", body.Variant)
	}
}

type RunHistorySummaryFields struct {
	AutomationHistorySummaryFields

	Kind   string `json:"kind"   enum:"run"`
	Status string `json:"status" enum:"running,succeeded,failed,interrupted"`

	StartedAt   *time.Time `json:"started_at,omitempty"`
	CompletedAt *time.Time `json:"completed_at,omitempty"`
	Context     *string    `json:"context,omitempty"`
}

type SkipHistorySummaryFields struct {
	AutomationHistorySummaryFields

	Kind   string `json:"kind"   enum:"skip"`
	Reason string `json:"reason" enum:"automation_busy,stale_fact,conditions_false,conditions_unknown"`
}

type UnevaluatedConditionSummaryFields struct {
	ConditionMode   string `json:"condition_mode"   enum:"not_configured,not_evaluated,bypassed"`
	BypassRequested bool   `json:"bypass_requested"`
}

type EvaluatedConditionSummaryFields struct {
	ConditionMode   string `json:"condition_mode"   enum:"evaluated"`
	BypassRequested bool   `json:"bypass_requested"`
	ConditionResult string `json:"condition_result" enum:"true,false,unknown"`
}

type UnevaluatedRunHistorySummaryBody struct {
	RunHistorySummaryFields
	UnevaluatedConditionSummaryFields
}

type EvaluatedRunHistorySummaryBody struct {
	RunHistorySummaryFields
	EvaluatedConditionSummaryFields
}

type UnevaluatedSkipHistorySummaryBody struct {
	SkipHistorySummaryFields
	UnevaluatedConditionSummaryFields
}

type EvaluatedSkipHistorySummaryBody struct {
	SkipHistorySummaryFields
	EvaluatedConditionSummaryFields
}

func (UnevaluatedRunHistorySummaryBody) isAutomationHistorySummaryBody() {}

func (EvaluatedRunHistorySummaryBody) isAutomationHistorySummaryBody() {}

func (UnevaluatedSkipHistorySummaryBody) isAutomationHistorySummaryBody() {}

func (EvaluatedSkipHistorySummaryBody) isAutomationHistorySummaryBody() {}

func historySummaryVariantBody(
	fields AutomationHistorySummaryFields,
	summary automations.HistorySummary,
) AutomationHistorySummaryBody {
	var unevaluated UnevaluatedConditionSummaryFields
	var evaluated *EvaluatedConditionSummaryFields
	switch condition := summary.ConditionSummary.(type) {
	case automations.NotConfiguredSummary:
		unevaluated.ConditionMode = "not_configured"
	case automations.NotEvaluatedSummary:
		unevaluated.ConditionMode = "not_evaluated"
	case automations.BypassedSummary:
		unevaluated = UnevaluatedConditionSummaryFields{ConditionMode: "bypassed", BypassRequested: true}
	case automations.EvaluatedSummary:
		evaluated = &EvaluatedConditionSummaryFields{
			ConditionMode: "evaluated", ConditionResult: string(condition.Result),
		}
	default:
		panic("invalid retained Condition summary")
	}

	var dto AutomationHistorySummaryVariant
	switch history := summary.Body.(type) {
	case automations.RunHistorySummary:
		run := RunHistorySummaryFields{
			AutomationHistorySummaryFields: fields,
			Kind:                           string(automations.HistoryRun),
			Status:                         string(history.Status),
			StartedAt:                      history.StartedAt,
			CompletedAt:                    history.CompletedAt,
			Context:                        (*string)(history.Context),
		}
		if evaluated != nil {
			dto = EvaluatedRunHistorySummaryBody{
				RunHistorySummaryFields: run, EvaluatedConditionSummaryFields: *evaluated,
			}
		} else {
			dto = UnevaluatedRunHistorySummaryBody{
				RunHistorySummaryFields: run, UnevaluatedConditionSummaryFields: unevaluated,
			}
		}
	case automations.SkipHistorySummary:
		skip := SkipHistorySummaryFields{
			AutomationHistorySummaryFields: fields,
			Kind:                           string(automations.HistorySkip),
			Reason:                         string(history.Reason),
		}
		if evaluated != nil {
			dto = EvaluatedSkipHistorySummaryBody{
				SkipHistorySummaryFields: skip, EvaluatedConditionSummaryFields: *evaluated,
			}
		} else {
			dto = UnevaluatedSkipHistorySummaryBody{
				SkipHistorySummaryFields: skip, UnevaluatedConditionSummaryFields: unevaluated,
			}
		}
	default:
		panic("invalid retained history summary")
	}
	return AutomationHistorySummaryBody{Variant: dto}
}
