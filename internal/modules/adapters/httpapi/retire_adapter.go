package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

func registerRetireAdapter(api huma.API, handler *handler) {
	const adaptersTag = "Adapters"
	huma.Register(api, huma.Operation{
		OperationID: "retire-adapter", Method: http.MethodDelete, Path: "/adapters/{adapter_id}",
		Summary: "Retire an Adapter", Tags: []string{adaptersTag},
		Description:   "Sets retired_at without deleting Adapter data. Repeating it keeps the original retired_at.",
		DefaultStatus: http.StatusNoContent,
		Errors:        []int{http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError},
		Responses:     adapterRetireConflictResponses(api),
	}, handler.retireAdapter)
}

type RetireAdapterInput struct {
	AdapterID string `path:"adapter_id" doc:"Subject-safe Adapter ID"`
}

func (handler *handler) retireAdapter(ctx context.Context, input *RetireAdapterInput) (*struct{}, error) {
	if !validAdapterID(input.AdapterID) {
		return nil, huma.Error400BadRequest("adapter_id must be a subject-safe slug")
	}
	_, err := handler.adapters.RetireAdapter(ctx, input.AdapterID)
	switch {
	case err == nil:
		return nil, nil //nolint:nilnil // 204 has no body.
	case errors.Is(err, adapters.ErrAdapterNotFound):
		return nil, huma.Error404NotFound("adapter not found")
	}
	if conflict := adapterRetireConflict(err); conflict != nil {
		return nil, conflict
	}
	return nil, handler.internalAPIError(ctx, "retire-adapter", "service", err)
}
