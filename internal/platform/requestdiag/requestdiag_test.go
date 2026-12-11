package requestdiag_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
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

func TestLogInternalFailureRecordsFixedSafeFields(t *testing.T) {
	t.Parallel()
	const (
		event      = "adapter.http_internal_failure"
		message    = "adapter HTTP operation failed"
		operation  = "get_entity"
		privateErr = "synthetic-private-diagnostic"
	)
	for _, test := range []struct {
		name      string
		stage     string
		canceled  bool
		cause     error
		errorType string
	}{
		{
			name:      "with stage",
			stage:     "persist",
			cause:     errors.New(privateErr),
			errorType: "*errors.errorString",
		},
		{
			name:      "without stage",
			cause:     errors.New(privateErr),
			errorType: "*errors.errorString",
		},
		{
			name:      "records caller cancellation",
			stage:     "service",
			canceled:  true,
			cause:     fmt.Errorf("%s: %w", privateErr, context.Canceled),
			errorType: "*fmt.wrapError",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			if test.canceled {
				owned, cancel := context.WithCancel(ctx)
				cancel()
				ctx = owned
			}
			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			requestdiag.LogInternalFailure(
				ctx,
				logger,
				requestdiag.Failure{
					Event:     event,
					Message:   message,
					Operation: operation,
					Stage:     test.stage,
				},
				test.cause,
			)
			raw := logs.String()
			assertLogRecord(t, raw, event, message, operation, test.stage, test.errorType)
			if strings.Contains(raw, privateErr) {
				t.Fatalf("diagnostic leaked the error text: %s", raw)
			}
		})
	}
}

func assertLogRecord(
	t *testing.T,
	raw, event, message, operation, stage, errorType string,
) {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		t.Fatalf("decode the diagnostic record: %v\n%s", err, raw)
	}
	want := map[string]any{
		"level":      "ERROR",
		"msg":        message,
		"event":      event,
		"operation":  operation,
		"error_code": "internal_error",
		"error_type": errorType,
	}
	if stage != "" {
		want["stage"] = stage
	}
	if len(record) != len(want)+1 {
		t.Fatalf("record fields = %v, want exactly %v and time", record, want)
	}
	if _, ok := record["time"]; !ok {
		t.Fatalf("record is missing time: %s", raw)
	}
	for key, value := range want {
		if record[key] != value {
			t.Fatalf("record[%q] = %v, want %v", key, record[key], value)
		}
	}
}
