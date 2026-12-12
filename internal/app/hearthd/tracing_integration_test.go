//go:build integration

package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
)

// tracingSentinel is planted where a careless span could copy request data.
const tracingSentinel = "SENTINEL-TRACE-LEAK"

// forbiddenSpanKeys lists attributes that would carry paths, queries, SQL, or
// subjects. Any of them on a Hearth span breaks the logging safety rules.
func forbiddenSpanKeys() []attribute.Key {
	return []attribute.Key{
		"url.full", "url.path", "url.query", "http.target", "db.query.text", "db.statement",
		"messaging.destination.name", "client.address", "user_agent.original",
	}
}

// This test protects the end-to-end trace shape an agent relies on: one HTTP
// Command is one trace from Core's route through dispatch, the adapter's
// handler, and SQLite, while the adapter's linked Observation starts a new
// Core ingest trace that links back to it. It also checks that no span copies
// request data, SQL, or subjects. The test replaces the global provider, so it
// does not run in parallel.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestTracingFollowsCommandAcrossCoreAndAdapter(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the previous provider cannot detach a delegate already bound to
	// the global, so install a no-op one instead.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	harness := newSimulatorMatrixHarness(
		t,
		[]scripted.DeviceSpec{simulatorMatrixPowerDevice()},
		simulatorMatrixOptions{},
	)
	harness.waitForState(t)
	request, err := http.NewRequestWithContext(harness.ctx, http.MethodPost,
		harness.httpServer.URL+"/v1/entities/"+string(harness.entityID)+"/commands?note="+tracingSentinel,
		strings.NewReader(`{"operation":"set","parameters":{"value":true}}`),
	)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Note", tracingSentinel)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", response.StatusCode)
	}

	var spans []sdktrace.ReadOnlySpan
	var ingest sdktrace.ReadOnlySpan
	waitForMatrixCondition(t, 5*time.Second, func() (bool, error) {
		spans = recorder.Ended()
		ingest = findCommandIngest(spans)
		return ingest != nil && findSpan(spans, "adapter.command.handle") != nil &&
			findSpanWithPrefix(spans, "POST /v1/entities/") != nil, nil
	})

	route := assertCommandTrace(t, spans)
	assertObservationIngestLinked(t, spans, route, ingest)
	assertNoUntracedWork(t, spans)
	assertSpansAreSafe(t, spans)
}

// Core notifies the Command waiter before the consumer ends its span. The
// initial State's ingest can already be in the recorder when HTTP returns.
func findCommandIngest(spans []sdktrace.ReadOnlySpan) sdktrace.ReadOnlySpan {
	execute := findSpan(spans, "devices.execute_command")
	if execute == nil {
		return nil
	}
	commandID := spanAttribute(execute, "hearth.command.id")
	if commandID == "" {
		return nil
	}
	for _, span := range spans {
		if span.Name() == "devices.observation.ingest" && spanAttribute(span, "hearth.command.id") == commandID {
			return span
		}
	}
	return nil
}

// assertCommandTrace checks the request/reply chain inside one trace and
// returns the HTTP route span at its root.
func assertCommandTrace(t *testing.T, spans []sdktrace.ReadOnlySpan) sdktrace.ReadOnlySpan {
	t.Helper()
	route := findSpanWithPrefix(spans, "POST /v1/entities/")
	execute := findSpan(spans, "devices.execute_command")
	dispatch := findSpan(spans, "nats.command.request")
	handle := findSpan(spans, "adapter.command.handle")
	if execute == nil || dispatch == nil {
		t.Fatalf("missing Core Command spans in %v", spanNames(spans))
	}
	assertChild(t, execute, route)
	assertDescendant(t, spans, dispatch, execute)
	assertChild(t, handle, dispatch)
	if !hasDescendantWithPrefix(spans, execute, "sqlite ") {
		t.Fatalf("no sqlite span under devices.execute_command in %v", spanNames(spans))
	}
	// An accepted Command carries no outcome or failure on the SDK boundary span.
	for _, key := range []attribute.Key{"hearth.outcome", "error.type"} {
		if got := spanAttribute(handle, key); got != "" {
			t.Fatalf("adapter.command.handle %s = %q, want none", key, got)
		}
	}
	return route
}

// assertObservationIngestLinked checks that the Command's evidence Observation
// is published inside the Command trace and ingested by Core in a new trace
// that links back to it.
func assertObservationIngestLinked(t *testing.T, spans []sdktrace.ReadOnlySpan, route, ingest sdktrace.ReadOnlySpan) {
	t.Helper()
	var publish sdktrace.ReadOnlySpan
	for _, span := range spans {
		if span.Name() == "adapter.observation.publish" &&
			span.SpanContext().TraceID() == route.SpanContext().TraceID() {
			publish = span
		}
	}
	if publish == nil {
		t.Fatalf("no linked Observation publish in the Command trace: %v", spanNames(spans))
	}
	for _, span := range spans {
		if span.Name() != "devices.observation.ingest" {
			continue
		}
		if span.Parent().IsValid() {
			t.Fatal("devices.observation.ingest has a parent, want a new root")
		}
	}
	if ingest.SpanContext().TraceID() == route.SpanContext().TraceID() {
		t.Fatal("devices.observation.ingest reused the Command trace")
	}
	if !linksTo(ingest, publish) {
		t.Fatal("devices.observation.ingest does not link to the Command's Observation publish")
	}
}

func linksTo(span, target sdktrace.ReadOnlySpan) bool {
	for _, link := range span.Links() {
		if link.SpanContext.TraceID() == target.SpanContext().TraceID() &&
			link.SpanContext.SpanID() == target.SpanContext().SpanID() {
			return true
		}
	}
	return false
}

// assertNoUntracedWork checks that background pollers, which run SQLite
// outside any trace, start no trace, and that lease heartbeats are not traced.
func assertNoUntracedWork(t *testing.T, spans []sdktrace.ReadOnlySpan) {
	t.Helper()
	for _, span := range spans {
		if strings.Contains(span.Name(), "heartbeat") {
			t.Fatalf("heartbeat span %q recorded; heartbeats must not be traced", span.Name())
		}
		if strings.HasPrefix(span.Name(), "sqlite ") && !span.Parent().IsValid() {
			t.Fatalf("%q started a root trace; SQLite spans must only join existing traces", span.Name())
		}
	}
}

func assertSpansAreSafe(t *testing.T, spans []sdktrace.ReadOnlySpan) {
	t.Helper()
	for _, span := range spans {
		check := func(where, value string) {
			if strings.Contains(value, tracingSentinel) || strings.Contains(value, "hearth.v1.") {
				t.Fatalf("span %q %s leaked request data or a subject: %q", span.Name(), where, value)
			}
		}
		check("name", span.Name())
		check("status", span.Status().Description)
		for _, attr := range span.Attributes() {
			for _, forbidden := range forbiddenSpanKeys() {
				if attr.Key == forbidden {
					t.Fatalf("span %q has forbidden attribute %s", span.Name(), attr.Key)
				}
			}
			check(string(attr.Key), attr.Value.String())
		}
		for _, event := range span.Events() {
			t.Fatalf("span %q has event %q; spans must not record events", span.Name(), event.Name)
		}
	}
}

func findSpan(spans []sdktrace.ReadOnlySpan, name string) sdktrace.ReadOnlySpan {
	for _, span := range spans {
		if span.Name() == name {
			return span
		}
	}
	return nil
}

func findSpanWithPrefix(spans []sdktrace.ReadOnlySpan, prefix string) sdktrace.ReadOnlySpan {
	for _, span := range spans {
		if strings.HasPrefix(span.Name(), prefix) {
			return span
		}
	}
	return nil
}

func spanNames(spans []sdktrace.ReadOnlySpan) []string {
	names := make([]string, 0, len(spans))
	for _, span := range spans {
		names = append(names, span.Name())
	}
	return names
}

func spanAttribute(span sdktrace.ReadOnlySpan, key attribute.Key) string {
	for _, attr := range span.Attributes() {
		if attr.Key == key {
			return attr.Value.String()
		}
	}
	return ""
}

func assertChild(t *testing.T, child, parent sdktrace.ReadOnlySpan) {
	t.Helper()
	if child.Parent().SpanID() != parent.SpanContext().SpanID() {
		t.Fatalf("%q is not a child of %q", child.Name(), parent.Name())
	}
}

func assertDescendant(t *testing.T, spans []sdktrace.ReadOnlySpan, descendant, ancestor sdktrace.ReadOnlySpan) {
	t.Helper()
	if !isDescendant(spans, descendant, ancestor.SpanContext().SpanID()) {
		t.Fatalf("%q is not a descendant of %q", descendant.Name(), ancestor.Name())
	}
}

func hasDescendantWithPrefix(spans []sdktrace.ReadOnlySpan, ancestor sdktrace.ReadOnlySpan, prefix string) bool {
	for _, span := range spans {
		if strings.HasPrefix(span.Name(), prefix) && isDescendant(spans, span, ancestor.SpanContext().SpanID()) {
			return true
		}
	}
	return false
}

func isDescendant(spans []sdktrace.ReadOnlySpan, span sdktrace.ReadOnlySpan, ancestor trace.SpanID) bool {
	byID := make(map[trace.SpanID]sdktrace.ReadOnlySpan, len(spans))
	for _, candidate := range spans {
		byID[candidate.SpanContext().SpanID()] = candidate
	}
	for current := span; current != nil; current = byID[current.Parent().SpanID()] {
		if current.Parent().SpanID() == ancestor {
			return true
		}
		if !current.Parent().IsValid() {
			return false
		}
	}
	return false
}
