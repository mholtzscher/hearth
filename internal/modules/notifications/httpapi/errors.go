package httpapi

import (
	"context"
	"errors"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/notifications"
	"github.com/mholtzscher/hearth/internal/platform/requestdiag"
)

func (h *handler) mapError(ctx context.Context, operation string, err error) error {
	switch {
	case errors.Is(err, notifications.ErrInvalidInput):
		return huma.Error422UnprocessableEntity("invalid notification input")
	case errors.Is(err, notifications.ErrDestinationNotFound):
		return huma.Error404NotFound("notification destination not found")
	case errors.Is(err, notifications.ErrAttemptNotFound):
		return huma.Error404NotFound("notification attempt not found")
	case errors.Is(err, notifications.ErrAdmissionClosed):
		return huma.Error503ServiceUnavailable("notification admission closed")
	default:
		// Admitted sends outlive the caller. A joined persistence failure is
		// still diagnostic evidence even when it also matches caller cancellation.
		if errors.Is(err, notifications.ErrPersistence) || !requestdiag.IsCallerCancellation(ctx, err) {
			requestdiag.LogInternalFailure(
				ctx,
				h.logger,
				requestdiag.Failure{
					Event:     "notification.http_internal_failure",
					Message:   "notification HTTP operation failed",
					Operation: operation,
				},
				err,
			)
		}
		return huma.Error500InternalServerError("internal error")
	}
}
