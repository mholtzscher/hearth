package natswire //nolint:testpackage // Tests exercise package-private tracing integration behavior.

import (
	"context"
	"errors"
	"testing"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/codes"
)

type fakeMsg struct {
	jetstream.Msg

	ackErr error
}

func (fakeMsg) Metadata() (*jetstream.MsgMetadata, error) {
	return &jetstream.MsgMetadata{NumDelivered: 3}, nil
}
func (message fakeMsg) Ack() error { return message.ackErr }
func (fakeMsg) Term() error        { return nil }

// This test protects consumer outcomes: the delivery attempt and the
// acknowledgement decision land on the consumer span, and only a failed
// settlement call fails it.
//
//nolint:paralleltest // installRecorder replaces the process-wide TracerProvider.
func TestTraceSettlementRecordsDecision(t *testing.T) {
	recorder := installRecorder(t)
	for _, message := range []fakeMsg{{}, {ackErr: errors.New("closed")}} {
		_, span := StartConsumerSpan(context.Background(), "consume", nil)
		_ = TraceSettlement(span, message).Ack()
		span.End()
	}
	_, span := StartConsumerSpan(context.Background(), "consume", nil)
	_ = TraceSettlement(span, fakeMsg{}).Term()
	span.End()

	spans := recorder.Ended()
	want := []struct {
		settlement string
		status     codes.Code
	}{{"ack", codes.Unset}, {"ack", codes.Error}, {"term", codes.Unset}}
	for i, span := range spans {
		attrs := map[string]string{}
		for _, attr := range span.Attributes() {
			attrs[string(attr.Key)] = attr.Value.String()
		}
		if attrs["hearth.messaging.settlement"] != want[i].settlement || span.Status().Code != want[i].status ||
			attrs["messaging.message.delivery_attempt"] != "3" {
			t.Errorf("span %d attrs=%v status=%v, want %+v", i, attrs, span.Status(), want[i])
		}
	}
}
