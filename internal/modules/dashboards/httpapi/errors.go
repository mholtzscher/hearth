package httpapi

import (
	"context"
	"errors"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/dashboards"
	"github.com/mholtzscher/hearth/internal/platform/requestdiag"
)

func (h *handler) mapError(ctx context.Context, operation string, err error) error {
	switch {
	case errors.Is(err, dashboards.ErrCorruptDashboard):
		return h.internalError(ctx, operation, err)
	case errors.Is(err, dashboards.ErrInvalidDefinition):
		return huma.Error400BadRequest("invalid dashboard input")
	case errors.Is(err, dashboards.ErrNotFound):
		return huma.Error404NotFound("dashboard not found")
	case errors.Is(err, dashboards.ErrRevisionConflict):
		return huma.Error409Conflict("dashboard revision conflict")
	default:
		return h.internalError(ctx, operation, err)
	}
}

func (h *handler) internalError(ctx context.Context, operation string, err error) error {
	if !requestdiag.IsCallerCancellation(ctx, err) {
		requestdiag.LogInternalFailure(
			ctx,
			h.logger,
			requestdiag.Failure{
				Event:     "dashboard.http_internal_failure",
				Message:   "dashboard HTTP operation failed",
				Operation: operation,
				Stage:     "service",
			},
			err,
		)
	}
	return huma.Error500InternalServerError("internal server error")
}
