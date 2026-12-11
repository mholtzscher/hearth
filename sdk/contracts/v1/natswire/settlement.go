package natswire

import (
	"context"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// SettlementAttribute records a consumer's acknowledgement decision on its span.
const SettlementAttribute = "hearth.messaging.settlement"

// DeliveryAttemptAttribute records the broker's attempt count for a message.
const DeliveryAttemptAttribute = "messaging.message.delivery_attempt"

// Settlement values name a consumer's acknowledgement decision.
const (
	SettlementAck = "ack"
	SettlementNak = "nak"
	// SettlementTerm stops redelivery of a message the consumer can never process.
	SettlementTerm = "term"
)

// TraceSettlement records message's delivery attempt on span and returns the
// message wrapped so its Ack, Nak, or Term decision is recorded there too.
// Every decision stays a hearth.messaging.settlement attribute; Nak and Term
// never fail the span, because the consumer marks the processing failure that
// caused them. Only a failed settlement call sets error.type, such as
// "ack_failed", and fails the span, because the broker will redeliver the
// message.
func TraceSettlement(span trace.Span, message jetstream.Msg) jetstream.Msg {
	if metadata, err := message.Metadata(); err == nil {
		span.SetAttributes(
			attribute.Int64(DeliveryAttemptAttribute, saturatingInt64(metadata.NumDelivered)),
		)
	}
	return settledMessage{Msg: message, span: span}
}

type settledMessage struct {
	jetstream.Msg

	span trace.Span
}

func (message settledMessage) Ack() error {
	return message.record(SettlementAck, message.Msg.Ack())
}

func (message settledMessage) DoubleAck(ctx context.Context) error {
	return message.record(SettlementAck, message.Msg.DoubleAck(ctx))
}

func (message settledMessage) Nak() error {
	return message.record(SettlementNak, message.Msg.Nak())
}

func (message settledMessage) NakWithDelay(delay time.Duration) error {
	return message.record(SettlementNak, message.Msg.NakWithDelay(delay))
}

func (message settledMessage) Term() error {
	return message.record(SettlementTerm, message.Msg.Term())
}

func (message settledMessage) TermWithReason(reason string) error {
	return message.record(SettlementTerm, message.Msg.TermWithReason(reason))
}

func (message settledMessage) record(settlement string, err error) error {
	message.span.SetAttributes(attribute.String(SettlementAttribute, settlement))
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
