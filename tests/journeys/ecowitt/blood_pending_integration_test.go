//go:build integration

package ecowitt_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	devicesnats "github.com/mholtzscher/hearth/internal/modules/devices/nats"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

//nolint:paralleltest // Shared Mosquitto sidecar uses one station topic and fixed MQTT client IDs.
func TestBloodEcowittPendingObservations(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 38*time.Second)
	defer cancel()
	j := newStationJourney(ctx, t)
	nc, err := nats.Connect(j.config.NATSURL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	restore := withholdObservationAcks(ctx, t, nc)

	// The retained rejection proves that the station subscription is live.
	publishMQTT(t, j.publisher, true, payloadAt(t, "14%3A29%3A00"))
	defer publishMQTT(t, j.publisher, true, []byte{})
	process := j.startNative(t)
	j.assertIgnoredBeforeLive(ctx, t, process, "retained_report")
	entities := waitForEntities(ctx, t, j.core, nil)
	subscribe := func(subject string) *nats.Subscription {
		t.Helper()
		sub, subErr := nc.SubscribeSync(subject)
		if subErr != nil {
			t.Fatal(subErr)
		}
		return sub
	}
	observations := subscribe(natswire.ObservationWildcard())
	if flushErr := nc.FlushWithContext(ctx); flushErr != nil {
		t.Fatal(flushErr)
	}

	publishMQTT(t, j.publisher, false, payloadAt(t, "14%3A30%3A00"))
	first := nextPendingMessage(ctx, t, observations)
	started := time.Now()
	publishMQTT(t, j.publisher, false, payloadAt(t, "14%3A30%3A08"))
	retry := func() {
		t.Helper()
		msg := nextPendingMessage(ctx, t, observations)
		id := first.Header.Get(nats.MsgIdHdr)
		if id == "" || msg.Header.Get(nats.MsgIdHdr) != id ||
			msg.Subject != first.Subject || !bytes.Equal(msg.Data, first.Data) {
			t.Fatal("pending observation changed identity, route or payload before PubAck")
		}
	}
	retry()
	j.proxy.pause()
	const reason = "hearth.external_system_unavailable"
	loss, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	waitForHealth(loss, t, j.core, adapters.AdapterHealthUnhealthy, reason)
	availability := subscribe(natswire.EntityAvailabilityWildcard())
	heartbeats := subscribe(natswire.AdapterHeartbeatWildcard())
	if flushErr := nc.FlushWithContext(ctx); flushErr != nil {
		t.Fatal(flushErr)
	}

	// Cross the former shared report deadline on a real retry. Core must
	// still be accepting heartbeats while the first publication is pending.
	for time.Since(started) <= 15*time.Second {
		retry()
	}
	instance, err := j.core.GetAdapter(ctx, processAdapterID)
	if err != nil {
		t.Fatal(err)
	}
	runtime := instance.Health.Runtime
	if runtime == nil || runtime.LastHeartbeatAt == nil || !runtime.LastHeartbeatAt.After(started.Add(8*time.Second)) {
		t.Fatal("Core did not receive continuing heartbeats during the PubAck stall")
	}
	restore()
	assertPendingOrder(ctx, t, observations, first)
	for _, item := range entities {
		waitForObservationCount(ctx, t, j.db, item.Entity.ID, 2)
	}

	assertDisconnectedEvidence(ctx, t, heartbeats, availability)
	waitForHealth(ctx, t, j.core, adapters.AdapterHealthUnhealthy, reason)
	assertEntitiesEffectivelyUnavailable(ctx, t, j.core)
	j.proxy.resume()
	j.completeReport(ctx, t, nil, payloadAt(t, "14%3A30%3A16"), 3)
}

func assertDisconnectedEvidence(ctx context.Context, t *testing.T, heartbeats, availability *nats.Subscription) {
	t.Helper()
	// Include the first heartbeat after the drain. Core's final unhealthy
	// snapshot alone could hide a transient recovery from the old generation.
	pending, _, err := heartbeats.Pending()
	if err != nil {
		t.Fatal(err)
	}
	for range pending + 1 {
		msg := nextPendingMessage(ctx, t, heartbeats)
		var heartbeat struct {
			Data struct {
				External struct {
					Status string `json:"status"`
				} `json:"external_system"`
			} `json:"data"`
		}
		if decodeErr := json.Unmarshal(msg.Data, &heartbeat); decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if got := heartbeat.Data.External.Status; got != "unhealthy" {
			t.Fatalf("heartbeat status before fresh evidence = %q, want unhealthy", got)
		}
	}
	if count, _, pendingErr := availability.Pending(); pendingErr != nil || count != 0 {
		t.Fatalf("availability requests before fresh evidence = %d, want none (error: %v)", count, pendingErr)
	}
}

// Ignore retransmissions, then compare the two reports in wire order.
func assertPendingOrder(ctx context.Context, t *testing.T, sub *nats.Subscription, first *nats.Msg) {
	t.Helper()
	seen := make(map[string]bool)
	var routes [processEntityCount]string
	for msg := first; ; msg = nextPendingMessage(ctx, t, sub) {
		id := msg.Header.Get(nats.MsgIdHdr)
		if id == "" {
			t.Fatal("observation missing message ID")
		}
		if !seen[id] {
			i := len(seen)
			if i < processEntityCount {
				routes[i] = msg.Subject
			} else if msg.Subject != routes[i-processEntityCount] {
				t.Fatalf("second report changed entity order at observation %d", i-processEntityCount)
			}
			seen[id] = true
		}
		if len(seen) == 2*processEntityCount {
			return
		}
	}
}

func nextPendingMessage(ctx context.Context, t *testing.T, sub *nats.Subscription) *nats.Msg {
	t.Helper()
	msg, err := sub.NextMsgWithContext(ctx)
	if err != nil {
		t.Fatalf("waiting for %s: %v", sub.Subject, err)
	}
	return msg
}

// JetStream still stores and deduplicates publications. Restoring the
// isolated stream's original configuration permits a real duplicate PubAck.
func withholdObservationAcks(ctx context.Context, t *testing.T, nc *nats.Conn) func() {
	t.Helper()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := js.Stream(ctx, devicesnats.ObservationStreamName)
	if err != nil {
		t.Fatal(err)
	}
	original := stream.CachedInfo().Config
	if original.NoAck {
		t.Fatal("observation stream already has acknowledgements disabled")
	}
	cfg := original
	cfg.NoAck = true
	if _, updateErr := js.UpdateStream(ctx, cfg); updateErr != nil {
		t.Fatal(updateErr)
	}
	return func() {
		t.Helper()
		if _, updateErr := js.UpdateStream(ctx, original); updateErr != nil {
			t.Fatal(updateErr)
		}
	}
}
