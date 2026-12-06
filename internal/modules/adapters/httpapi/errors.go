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

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

func (h *handler) internalAPIError(ctx context.Context, operation, stage string, cause error) error {
	h.logInternalFailure(ctx, operation, stage, cause)
	return huma.NewError(http.StatusInternalServerError, "internal error")
}

func (h *handler) logInternalFailure(ctx context.Context, operation, stage string, cause error) {
	if expectedRequestCancellation(ctx, cause) {
		return
	}
	h.logger.ErrorContext(ctx, "adapter HTTP operation failed",
		slog.String("event", "adapter.http_internal_failure"),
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

// adapterRetireConflictError is the 409 problem Adapter retirement returns
// when the Adapter is online, owns Devices, or has a running Function invocation.
type adapterRetireConflictError struct {
	huma.ErrorModel

	Code string `json:"code" enum:"adapter_online,adapter_owns_devices,adapter_function_running"`
}

// adapterRetireConflictResponses publishes the coded 409 problem, which Huma's
// standard error model cannot describe.
func adapterRetireConflictResponses(api huma.API) map[string]*huma.Response {
	// A direct schema reference enables Huma's schema-link transformer and adds
	// $schema/Link to the problem. Inline publication preserves the plain body.
	schema := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[adapterRetireConflictError](), false, "")
	return map[string]*huma.Response{
		strconv.Itoa(http.StatusConflict): {
			Description: http.StatusText(http.StatusConflict),
			Content:     map[string]*huma.MediaType{"application/problem+json": {Schema: schema}},
		},
	}
}

// adapterRetireConflict maps a retirement refusal to its coded 409 problem and
// returns nil for any other error.
func adapterRetireConflict(err error) *adapterRetireConflictError {
	var code, detail string
	switch {
	case errors.Is(err, adapters.ErrAdapterActive):
		code, detail = "adapter_online", "adapter has an active runtime"
	case errors.Is(err, adapters.ErrAdapterOwnsDevices):
		code, detail = "adapter_owns_devices", "adapter still owns devices"
	case errors.Is(err, adapters.ErrAdapterFunctionRunning):
		code, detail = "adapter_function_running", "adapter has a running function invocation"
	default:
		return nil
	}
	return &adapterRetireConflictError{
		Status: http.StatusConflict, Title: http.StatusText(http.StatusConflict), Detail: detail,
		Code: code,
	}
}
