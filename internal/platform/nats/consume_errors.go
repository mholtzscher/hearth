package nats

import (
	"context"
	"errors"
	"log/slog"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// Fixed codes for asynchronous durable consumer errors.
const (
	// ConsumeErrorConnectionLost covers broker disconnects, drains, missed
	// heartbeats, and timeouts that the consumer recovers from on reconnect.
	ConsumeErrorConnectionLost = "connection_lost"
	// ConsumeErrorCancelled is a consume loop ended by its own context.
	ConsumeErrorCancelled = "consume_cancelled"
	// ConsumeErrorConsumerMissing means the durable consumer no longer exists.
	ConsumeErrorConsumerMissing = "consumer_missing"
	// ConsumeErrorUnexpected is any other consume failure.
	ConsumeErrorUnexpected = "consumer_error"
)

// ClassifyConsumeError maps an asynchronous consume error to a fixed code and
// the level it deserves: a lost connection or cancellation is a Warn the
// consumer recovers from, while a missing consumer or an unknown failure is an
// Error. Error text is never part of the result.
func ClassifyConsumeError(err error) (string, slog.Level) {
	switch {
	case errors.Is(err, context.Canceled):
		return ConsumeErrorCancelled, slog.LevelWarn
	case errors.Is(err, natsgo.ErrConnectionClosed), errors.Is(err, natsgo.ErrDisconnected),
		errors.Is(err, natsgo.ErrConnectionDraining), errors.Is(err, natsgo.ErrTimeout),
		errors.Is(err, context.DeadlineExceeded), errors.Is(err, jetstream.ErrNoHeartbeat):
		return ConsumeErrorConnectionLost, slog.LevelWarn
	case errors.Is(err, jetstream.ErrConsumerDeleted), errors.Is(err, jetstream.ErrConsumerNotFound):
		return ConsumeErrorConsumerMissing, slog.LevelError
	default:
		return ConsumeErrorUnexpected, slog.LevelError
	}
}
