package homekit //nolint:testpackage // Drives the internal Fact feed against a stub JetStream message.

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

// This test protects the Device Fact apply span: each Fact starts a linked
// consumer root that carries its canonical Entity ID, and delivery work joins
// that span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestFactApplyStartsLinkedConsumerSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	validator, err := contractsv1.Compile()
	require.NoError(t, err)
	const entityID = "ent_01900000-0000-7000-8000-000000000001"
	observationID := "obs_01900000-0000-7000-8000-000000000003"
	factID := "fct_01900000-0000-7000-8000-000000000003"
	subject, err := natswire.ObservationFactSubject(entityID, natswire.ObservationFactApplied)
	require.NoError(t, err)
	payload := fmt.Sprintf(`{
		"id": %q, "schema": "urn:hearth:schema:observation-fact:v1",
		"emitted_at": "2026-11-19T10:00:01Z", "correlation_id": "cor_01900000-0000-7000-8000-000000000001",
		"causation_id": %q,
		"data": {
			"observation_id": %q, "entity_id": %q, "disposition": "applied", "value": true,
			"adapter_received_at": "2026-11-19T10:00:00Z", "observed_at": "2026-11-19T10:00:01Z"
		}}`, factID, observationID, observationID, entityID)

	headers := make(natsgo.Header)
	headers.Set(jetstream.MsgIDHeader, factID)
	_, producer := natswire.StartProducerSpan(t.Context(), "adapter.observation.publish", headers)
	natswire.EndSpan(producer, "")

	feed := &FactFeed{source: &FactSource{validator: validator, logger: slog.New(slog.DiscardHandler)}}
	message := &stubFactMessage{subject: subject, headers: headers, data: []byte(payload)}
	var delivered trace.SpanContext
	require.NoError(t, feed.apply(t.Context(), message, func(ctx context.Context, fact Fact) error {
		delivered = trace.SpanContextFromContext(ctx)
		assert.Equal(t, entityID, factEntityID(fact))
		return nil
	}))
	assert.True(t, message.acked, "a delivered Fact is acknowledged")

	spans := recorder.Ended()
	require.Len(t, spans, 2)
	applied := spans[1]
	assert.Equal(t, "adapter.homekit.fact.apply", applied.Name())
	assert.Equal(t, trace.SpanKindConsumer, applied.SpanKind())
	assert.Equal(t, entityID, spanAttribute(applied, "hearth.entity.id").AsString())
	assert.Equal(t, "nats", spanAttribute(applied, "messaging.system").AsString())
	assert.Equal(t, "ack", spanAttribute(applied, "hearth.messaging.settlement").AsString())
	assert.Equal(t, codes.Unset, applied.Status().Code)
	links := applied.Links()
	require.Len(t, links, 1)
	assert.Equal(t, spans[0].SpanContext().SpanID(), links[0].SpanContext.SpanID())
	assert.Equal(t, applied.SpanContext().SpanID(), delivered.SpanID())
}

type stubFactMessage struct {
	subject string
	headers natsgo.Header
	data    []byte
	acked   bool
}

func (message *stubFactMessage) Metadata() (*jetstream.MsgMetadata, error) {
	return &jetstream.MsgMetadata{}, nil
}

func (message *stubFactMessage) Data() []byte { return message.data }

func (message *stubFactMessage) Headers() natsgo.Header { return message.headers }

func (message *stubFactMessage) Subject() string { return message.subject }

func (message *stubFactMessage) Reply() string { return "" }

func (message *stubFactMessage) Ack() error {
	message.acked = true
	return nil
}

func (*stubFactMessage) DoubleAck(context.Context) error { return nil }

func (*stubFactMessage) Nak() error { return nil }

func (*stubFactMessage) NakWithDelay(time.Duration) error { return nil }

func (*stubFactMessage) InProgress() error { return nil }

func (*stubFactMessage) Term() error { return nil }

func (*stubFactMessage) TermWithReason(string) error { return nil }
