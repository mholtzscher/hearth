// Package requestdiag holds the caller-cancellation predicate shared by the
// HTTP, MCP, and agent turn boundaries.
package requestdiag

import (
	"context"
	"errors"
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
