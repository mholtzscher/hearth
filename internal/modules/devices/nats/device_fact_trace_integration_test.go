//go:build integration

package nats //nolint:testpackage // Tests exercise package-private transport trace capture.

import (
	"context"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// TestEntityEventConsumerCapturesTraceContextFromHeaders proves trace
// capture on the Entity Event transport mapping.
func TestEntityEventConsumerCapturesTraceContextFromHeaders(t *testing.T) {
	t.Parallel()
	entityID := mustEntityID(t)
	_, _, js := startJetStream(t)
	consumer, err := ProvisionEntityEventResources(context.Background(), js)
	if err != nil {
		t.Fatal(err)
	}
	recorder := &testEntityEventRecorder{}
	running, err := StartEntityEventConsumer(
		context.Background(), consumer, testDeviceFactValidator(t), recorder, discardLogger(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(running.Stop)

	eventID := mustEntityEventID(t)
	headers := natsgo.Header{natsgo.MsgIdHdr: []string{string(eventID)}}
	headers.Set(traceparentHeaderKey, testFactTraceparent)
	headers.Set(tracestateHeaderKey, testFactTracestate)
	publishEntityEventMessage(
		t,
		js,
		mustEntityEventSubject(t, entityID),
		headers,
		entityEventEnvelope(t, string(eventID), entityID, "single_press", time.Now().UTC()),
	)
	waitForConsumer(t, consumer, func(info *jetstream.ConsumerInfo) bool {
		return info.AckFloor.Consumer >= 1 && info.NumAckPending == 0
	})
	recorded := recorder.recorded()
	if len(recorded) != 1 {
		t.Fatalf("recorded events = %d, want 1", len(recorded))
	}
	want := devices.DeviceFactTraceContext{
		Traceparent: testFactTraceparent,
		Tracestate:  testFactTracestate,
	}
	if recorded[0].Trace != want {
		t.Fatalf("captured entity event trace = %#v, want %#v", recorded[0].Trace, want)
	}
}
