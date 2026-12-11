//go:build integration

package nats_test

import (
	"context"
	"reflect"
	"testing"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

// This test protects the Function request boundary: a modeled Adapter failure
// records nothing on the span, while a request Core cannot trust fails it with
// the boundary's own code. The span keeps the invocation and Adapter IDs.
//
//nolint:paralleltest,gocognit // Replaces the provider; the table drives independent boundary faults.
func TestFunctionRequestSpanFailsOnlyOnTransportFaults(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	for _, scenario := range []struct {
		name         string
		errorType    string
		status       codes.Code
		wantEvidence adapters.Evidence
		subscribe    bool
	}{
		{"failed", "", codes.Unset, adapters.Failed{ReasonCode: "adapter_busy"}, true},
		{"invalid_schema", "invalid_response", codes.Error, adapters.Unknown{ReasonCode: "invalid_response"}, true},
		{
			"no_responders", "no_responders", codes.Error,
			adapters.NotExecuted{ReasonCode: "adapter_unavailable"}, false,
		},
		{
			"missing_reply", "request_timeout", codes.Error,
			adapters.Unknown{ReasonCode: "outcome_timeout"}, true,
		},
	} {
		fixture := newFunctionWireFixture(t)
		if scenario.subscribe {
			_, err := fixture.connection.Subscribe(fixture.subject, func(message *natsgo.Msg) {
				if scenario.name == "missing_reply" {
					return
				}
				reply, replyErr := functionTestReply(message, scenario.name)
				if replyErr != nil {
					t.Error(replyErr)
					return
				}
				_ = message.Respond(reply)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err = fixture.connection.Flush(); err != nil {
				t.Fatal(err)
			}
		}
		invocation, err := fixture.service.Invoke(context.Background(), fixture.input)
		if err != nil {
			t.Fatalf("%s: %v", scenario.name, err)
		}
		if invocation.Completion == nil || !reflect.DeepEqual(invocation.Completion.Evidence, scenario.wantEvidence) {
			t.Fatalf("%s evidence = %+v", scenario.name, invocation.Completion)
		}
		span, ok := findInvocationSpan(recorder.Ended(), invocation.ID)
		if !ok {
			t.Fatalf("%s: no request span", scenario.name)
		}
		if span.Status().Code != scenario.status || spanAttribute(span, "error.type") != scenario.errorType ||
			spanAttribute(span, "hearth.adapter.id") != "bridge" {
			t.Fatalf("%s span attrs = %v status = %v", scenario.name, span.Attributes(), span.Status())
		}
	}
}

func findInvocationSpan(spans []sdktrace.ReadOnlySpan, id adapters.InvocationID) (sdktrace.ReadOnlySpan, bool) {
	for _, span := range spans {
		if span.Name() == "nats.function.request" &&
			spanAttribute(span, "hearth.function.invocation.id") == string(id) {
			return span, true
		}
	}
	return nil, false
}

func spanAttribute(span sdktrace.ReadOnlySpan, key string) string {
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			return attr.Value.String()
		}
	}
	return ""
}
