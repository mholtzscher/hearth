package natswire

import (
	"context"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// Settlement attribute values name a consumer's acknowledgement decision.
const (
	settlementKey = "hearth.messaging.settlement"
	settlementAck = "ack"
	settlementNak = "nak"
	// settlementTerm stops redelivery of a message the consumer can never process.
	settlementTerm = "term"
)

// TraceSettlement records message's delivery attempt on span and returns the
// message wrapped so its Ack, Nak, or Term decision is recorded there too. A
// failed settlement call sets error.type, such as "ack_failed", and fails the
// span, because the broker will redeliver the message. Nak and Term are
// recorded without failing the span: the consumer marks the processing
// failure that caused them.
func TraceSettlement(span trace.Span, message jetstream.Msg) jetstream.Msg {
	if metadata, err := message.Metadata(); err == nil {
		span.SetAttributes(
			attribute.Int64("messaging.message.delivery_attempt", saturatingInt64(metadata.NumDelivered)),
		)
	}
	return settledMessage{Msg: message, span: span}
}

type settledMessage struct {
	jetstream.Msg

	span trace.Span
}

func (message settledMessage) Ack() error {
	return message.record(settlementAck, message.Msg.Ack())
}

func (message settledMessage) DoubleAck(ctx context.Context) error {
	return message.record(settlementAck, message.Msg.DoubleAck(ctx))
}

func (message settledMessage) Nak() error {
	return message.record(settlementNak, message.Msg.Nak())
}

func (message settledMessage) NakWithDelay(delay time.Duration) error {
	return message.record(settlementNak, message.Msg.NakWithDelay(delay))
}

func (message settledMessage) Term() error {
	return message.record(settlementTerm, message.Msg.Term())
}

func (message settledMessage) TermWithReason(reason string) error {
	return message.record(settlementTerm, message.Msg.TermWithReason(reason))
}

func (message settledMessage) record(settlement string, err error) error {
	message.span.SetAttributes(attribute.String(settlementKey, settlement))
	if err != nil {
		code := settlement + "_failed"
		message.span.SetAttributes(attribute.String("error.type", code))
		message.span.SetStatus(codes.Error, code)
	}
	return err
}

func saturatingInt64(value uint64) int64 {
	if value > uint64(1<<63-1) {
		return 1<<63 - 1
	}
	return int64(value)
}
