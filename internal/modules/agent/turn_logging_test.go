package agent //nolint:testpackage // Tests drive the real service with a fake model.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

// rejectedModelKey is the sentinel a failed model call carries. The log record
// must never contain it.
const rejectedModelKey = "sk-test-rejected-key-must-not-be-logged"

// lockedBuffer is a mutex-guarded log sink: the agent logs from the turn
// goroutine, and the test reads the record afterwards.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (buffer *lockedBuffer) Write(record []byte) (int, error) {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buf.Write(record)
}

func (buffer *lockedBuffer) String() string {
	buffer.mu.Lock()
	defer buffer.mu.Unlock()
	return buffer.buf.String()
}

// Dependency context errors retain their failure origin rather than implying
// the owning caller was canceled. Expected cancellation is not logged.
func TestTurnFailureCodePreservesDependencyOrigins(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "dependency cancellation", err: modelError{err: context.Canceled}, want: "model_call_failed"},
		{name: "dependency deadline", err: modelError{err: context.DeadlineExceeded}, want: "model_call_failed"},
		{name: "unknown conversation", err: ErrConversationNotFound, want: "conversation_not_found"},
		{name: "closed admission", err: ErrAdmissionUnavailable, want: "admission_unavailable"},
		{name: "model call", err: modelError{err: errors.New("upstream text")}, want: "model_call_failed"},
		{name: "persistence", err: errors.New("agent persist message: disk"), want: "turn_failed"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			if got := turnFailureCode(testCase.err); got != testCase.want {
				t.Fatalf("turnFailureCode(%v) = %q, want %q", testCase.err, got, testCase.want)
			}
		})
	}
}

// Provider fixtures cover statuses and rejected responses; these origins have
// no provider response to script.
func TestModelFailureNamesOriginsWithoutProviderText(t *testing.T) {
	t.Parallel()
	for _, testCase := range []struct {
		name string
		err  error
		want string
	}{
		{name: "dependency cancellation", err: modelError{err: context.Canceled}, want: "canceled"},
		{name: "dependency deadline", err: modelError{err: context.DeadlineExceeded}, want: "deadline_exceeded"},
		{name: "unknown", err: modelError{err: errors.New(rejectedModelKey)}, want: "unclassified"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			attrs := modelFailureAttrs(testCase.err)
			if len(attrs) != 1 || attrs[0].Key != "model_failure" || attrs[0].Value.String() != testCase.want {
				t.Fatalf("modelFailureAttrs(%v) = %v, want model_failure=%s", testCase.err, attrs, testCase.want)
			}
		})
	}
}

// logRecords decodes captured JSON log lines so a test can find records by
// event. A turn reports its fault diagnostic and its completion separately.
func logRecords(t *testing.T, raw string) []map[string]any {
	t.Helper()
	records := []map[string]any{}
	decoder := json.NewDecoder(strings.NewReader(raw))
	for {
		record := map[string]any{}
		err := decoder.Decode(&record)
		if errors.Is(err, io.EOF) {
			return records
		}
		if err != nil {
			t.Fatalf("decode log records %q: %v", raw, err)
		}
		records = append(records, record)
	}
}

// recordWithEvent returns the one record with event, failing when it is absent.
func recordWithEvent(t *testing.T, raw, event string) map[string]any {
	t.Helper()
	var found map[string]any
	for _, record := range logRecords(t, raw) {
		if record["event"] != event {
			continue
		}
		if found != nil {
			t.Fatalf("more than one %s record in %q", event, raw)
		}
		found = record
	}
	if found == nil {
		t.Fatalf("no %s record in %q", event, raw)
	}
	return found
}

// assertNoRecordWithEvent fails when a captured log contains event.
func assertNoRecordWithEvent(t *testing.T, raw, event string) {
	t.Helper()
	for _, record := range logRecords(t, raw) {
		if record["event"] == event {
			t.Fatalf("unexpected %s record in %q", event, raw)
		}
	}
}
