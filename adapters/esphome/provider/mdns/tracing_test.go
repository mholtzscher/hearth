package mdns //nolint:testpackage // Tests the browser's unexported discovery pass boundary.

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// This test protects the discovery cycle: one scheduled pass is one span that
// records how many endpoints it emitted.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestDiscoverPassRecordsFoundEndpoints(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	now := time.Unix(1000, 0)
	state := newBrowserState([]string{"eth0"}, time.Hour, now)
	packetAt(t, state, now,
		rr(t, "_esphomelib._tcp.local. 120 IN PTR room._esphomelib._tcp.local."),
		rr(t, "room._esphomelib._tcp.local. 120 IN SRV 0 0 6053 room.local."),
		rr(t, `room._esphomelib._tcp.local. 120 IN TXT "mac=aabbccddeeff"`),
		rr(t, "room.local. 120 IN A 192.0.2.10"))
	// The packet already published this endpoint; a fresh pass reports it again.
	clear(state.sent)

	effects, err := discoverPass(context.Background(), state, now)
	require.NoError(t, err)
	require.Len(t, effects.endpoints, 1)

	spans := recorder.Ended()
	require.Len(t, spans, 1)
	require.Equal(t, "adapter.discover", spans[0].Name())
	attrs := make(map[attribute.Key]attribute.Value, len(spans[0].Attributes()))
	for _, attr := range spans[0].Attributes() {
		attrs[attr.Key] = attr.Value
	}
	require.Equal(t, int64(1), attrs["hearth.discover.found"].AsInt64())
	require.Equal(t, "succeeded", attrs["hearth.outcome"].AsString())
}
