// Package requestdiag holds the caller-cancellation predicate shared by HTTP,
// MCP, and agent turn boundaries, plus the HTTP internal-failure record shape.
package requestdiag

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
)

// IsCallerCancellation reports whether err is ctx's own cancellation reached
// through a single-cause chain. Joined faults stay diagnostic.
func IsCallerCancellation(ctx context.Context, err error) bool {
	ownerErr := ctx.Err()
	if ownerErr == nil {
		return false
	}
	// Unwrap follows only a single cause. Joined faults must remain diagnostic,
	// even when another branch contains the owner's cancellation.
	for err != nil {
		if err == ownerErr { //nolint:errorlint // Require the exact owner sentinel, not a matching error class.
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

// LogInternalFailure records one internal failure with the fixed safe fields.
// It does not check for cancellation; the caller decides.
func LogInternalFailure(
	ctx context.Context,
	logger *slog.Logger,
	event, message, operation, stage string,
	err error,
) {
	attributes := []slog.Attr{
		slog.String("event", event),
		slog.String("operation", operation),
	}
	if stage != "" {
		attributes = append(attributes, slog.String("stage", stage))
	}
	attributes = append(attributes,
		slog.String("error_code", "internal_error"),
		slog.String("error_type", fmt.Sprintf("%T", err)),
	)
	logger.LogAttrs(ctx, slog.LevelError, message, attributes...)
}
