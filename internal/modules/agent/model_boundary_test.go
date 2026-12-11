package agent //nolint:testpackage // Tests exercise the model boundary and its span status.

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// boundaryChatModel returns whatever the model call decides for one request.
type boundaryChatModel struct {
	generate func(context.Context) (*schema.Message, error)
}

func (boundary boundaryChatModel) Generate(
	ctx context.Context,
	_ []*schema.Message,
	_ ...model.Option,
) (*schema.Message, error) {
	return boundary.generate(ctx)
}

func (boundaryChatModel) Stream(
	context.Context,
	[]*schema.Message,
	...model.Option,
) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("stream is not used by the model boundary")
}

func newBoundaryModel(generate func(context.Context) (*schema.Message, error)) turnModel {
	return turnModel{
		BaseChatModel: boundaryChatModel{generate: generate},
		trace:         &turnTrace{service: &Service{provider: Provider("test")}},
	}
}

func installBoundarySpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	return recorder
}

func requireModelSpan(t *testing.T, recorder *tracetest.SpanRecorder) sdktrace.ReadOnlySpan {
	t.Helper()
	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Name() != "agent.model.generate" {
		t.Fatalf("spans = %v, want one agent.model.generate", spans)
	}
	return spans[0]
}

func requireSpanError(t *testing.T, span sdktrace.ReadOnlySpan, code string) {
	t.Helper()
	if span.Status().Code != codes.Error {
		t.Fatalf("span status = %v, want Error", span.Status().Code)
	}
	found := false
	for _, attr := range span.Attributes() {
		if attr.Key == "error.type" && attr.Value.AsString() == code {
			found = true
		}
	}
	if !found {
		t.Fatalf("span attributes = %v, want error.type %q", span.Attributes(), code)
	}
}

func requireSpanUnset(t *testing.T, span sdktrace.ReadOnlySpan) {
	t.Helper()
	if span.Status().Code != codes.Unset {
		t.Fatalf("span status = %v, want Unset", span.Status().Code)
	}
	for _, attr := range span.Attributes() {
		if attr.Key == attribute.Key("error.type") {
			t.Fatalf("span carries error.type %q for an owner-ending", attr.Value.AsString())
		}
	}
}

// This test protects the boundary rule: a model call the turn's own cancellation
// or deadline ended is not a provider fault, so it records no Error status and
// no error.type.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestModelSpanLeavesOwnerEndingUnset(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		ended func() context.Context
	}{
		{name: "cancelled", ended: func() context.Context {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return ctx
		}},
		{name: "deadline", ended: func() context.Context {
			ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			defer cancel()
			return ctx
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := installBoundarySpans(t)
			ctx := testCase.ended()
			boundary := newBoundaryModel(func(ctx context.Context) (*schema.Message, error) {
				return nil, ctx.Err()
			})
			if _, err := boundary.Generate(ctx, nil); err == nil {
				t.Fatal("owner-ended model call succeeded")
			}
			requireSpanUnset(t, requireModelSpan(t, recorder))
		})
	}
}

// This test protects the other half of the boundary rule: a provider failure, and
// a dependency context error with a live turn context, keep their own code.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestModelSpanKeepsProviderFailureCode(t *testing.T) {
	for _, testCase := range []struct {
		name string
		err  error
		code string
	}{
		{name: "provider", err: errors.New("provider unavailable"), code: "unclassified"},
		{name: "dependency cancellation", err: context.Canceled, code: "canceled"},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			recorder := installBoundarySpans(t)
			boundary := newBoundaryModel(func(context.Context) (*schema.Message, error) {
				return nil, testCase.err
			})
			if _, err := boundary.Generate(context.Background(), nil); err == nil {
				t.Fatal("failed model call succeeded")
			}
			requireSpanError(t, requireModelSpan(t, recorder), testCase.code)
		})
	}
}

// The stream path exists only to satisfy the model interface in this test.
var _ model.BaseChatModel = boundaryChatModel{}
