package requestdiag_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/platform/requestdiag"
)

func TestIsCallerCancellationRequiresOwnerAndSingleCause(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name  string
		owner string
		cause error
		want  bool
	}{
		{"exact owner error", "canceled", context.Canceled, true},
		{"wrapped owner error", "canceled", fmt.Errorf("operation: %w", context.Canceled), true},
		{
			"multilevel wrapped owner error",
			"canceled",
			fmt.Errorf("outer: %w", fmt.Errorf("inner: %w", context.Canceled)),
			true,
		},
		{"deadline owner error", "deadline", context.DeadlineExceeded, true},
		{
			"joined fault",
			"canceled",
			errors.Join(context.Canceled, errors.New("storage failed")),
			false,
		},
		{
			"wrapped joined fault",
			"canceled",
			fmt.Errorf("operation: %w", errors.Join(context.Canceled, errors.New("storage failed"))),
			false,
		},
		{"unrelated fault", "canceled", errors.New("storage failed"), false},
		{"nil error", "canceled", nil, false},
		{"live context", "active", context.Canceled, false},
		{"live context deadline", "active", context.DeadlineExceeded, false},
		{"deadline class mismatch", "canceled", context.DeadlineExceeded, false},
		{"cancellation class mismatch", "deadline", context.Canceled, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			switch test.owner {
			case "canceled":
				owned, cancel := context.WithCancel(ctx)
				cancel()
				ctx = owned
			case "deadline":
				owned, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
				t.Cleanup(cancel)
				ctx = owned
			case "active":
			}
			if got := requestdiag.IsCallerCancellation(ctx, test.cause); got != test.want {
				t.Fatalf("caller cancellation = %t, want %t", got, test.want)
			}
		})
	}
}
