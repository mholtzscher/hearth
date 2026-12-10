package nats_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	platformnats "github.com/mholtzscher/hearth/internal/platform/nats"
)

// This test protects consumer diagnostics: a broker restart reads as a
// recoverable lost connection at Warn, not as an application Error, while a
// missing consumer and unknown failures stay Errors with fixed codes.
func TestClassifyConsumeError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		err   error
		code  string
		level slog.Level
	}{
		{natsgo.ErrConnectionClosed, platformnats.ConsumeErrorConnectionLost, slog.LevelWarn},
		{fmt.Errorf("pull: %w", natsgo.ErrDisconnected), platformnats.ConsumeErrorConnectionLost, slog.LevelWarn},
		{jetstream.ErrNoHeartbeat, platformnats.ConsumeErrorConnectionLost, slog.LevelWarn},
		{context.Canceled, platformnats.ConsumeErrorCancelled, slog.LevelWarn},
		{jetstream.ErrConsumerDeleted, platformnats.ConsumeErrorConsumerMissing, slog.LevelError},
		{errors.New("surprise"), platformnats.ConsumeErrorUnexpected, slog.LevelError},
	}
	for _, test := range tests {
		code, level := platformnats.ClassifyConsumeError(test.err)
		if code != test.code || level != test.level {
			t.Errorf("ClassifyConsumeError(%v) = %s/%s, want %s/%s", test.err, code, level, test.code, test.level)
		}
	}
}
