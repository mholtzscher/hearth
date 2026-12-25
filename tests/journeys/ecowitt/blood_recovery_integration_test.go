//go:build integration

package ecowitt_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

//nolint:paralleltest // Shared Mosquitto sidecar uses one station topic and fixed MQTT client IDs.
func TestBloodEcowittPendingRecovery(t *testing.T) {
	for _, phase := range []string{"heartbeat", "availability"} {
		t.Run(phase, func(t *testing.T) {
			checkPendingRecovery(t, phase)
		})
	}
}

const recoveryGate = "test.ecowitt.pending"

func checkPendingRecovery(t *testing.T, phase string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	j := newStationJourney(ctx, t)
	publishMQTT(t, j.publisher, true, payloadAt(t, "14%3A29%3A00"))
	defer publishMQTT(t, j.publisher, true, []byte{})
	process := j.startNative(t)
	j.assertIgnoredBeforeLive(ctx, t, process, "retained_report")
	entities := waitForEntities(ctx, t, j.core, nil)
	heartbeat, availability := j.recoverySubjects(ctx, t)
	source := heartbeat
	if phase == "availability" {
		source = availability
	}
	nc, err := nats.Connect(j.config.NATSURL)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	requests, err := nc.SubscribeSync(recoveryGate)
	if err != nil {
		t.Fatal(err)
	}
	if flushErr := nc.FlushWithContext(ctx); flushErr != nil {
		t.Fatal(flushErr)
	}
	if mapErr := j.account.AddMapping(source, recoveryGate); mapErr != nil {
		t.Fatal(mapErr)
	}
	defer j.account.RemoveMapping(source)
	publishMQTT(t, j.publisher, false, payloadAt(t, "14%3A30%3A00"))
	first := nextPendingMessage(ctx, t, requests)
	retry := nextPendingMessage(ctx, t, requests)
	id, initialStatus := recoveryRequest(t, first)
	if id == "" || !bytes.Equal(first.Data, retry.Data) || (source == heartbeat && initialStatus != "healthy") {
		t.Fatal("expected identical recovery requests with a stable ID")
	}

	events := observeRecovery(ctx, t, nc, heartbeat, availability)
	j.proxy.pause()
	loss, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	lossHeartbeat := heartbeat
	if source == heartbeat {
		lossHeartbeat = recoveryGate
	}
	waitForRecoveryLoss(loss, t, events, first, id, lossHeartbeat)
	if source == heartbeat {
		j.account.RemoveMapping(source)
	}
	const reason = "hearth.external_system_unavailable"
	waitForHealth(loss, t, j.core, adapters.AdapterHealthUnhealthy, reason)
	for _, item := range entities {
		waitForObservationCount(ctx, t, j.db, item.Entity.ID, 1)
	}
	if source == availability {
		j.account.RemoveMapping(source)
	}
	j.proxy.resume()
	if !process.WaitForOutput(ctx, func(output string) bool {
		return diagnosticCount(output, "event=adapter.report_ignored", "error_code=retained_report") >= 2
	}) {
		t.Fatal("missing retained report after MQTT reconnect")
	}
	assertNoEarlyRecovery(ctx, t, events, heartbeat, lossHeartbeat)
	assertEntitiesEffectivelyUnavailable(ctx, t, j.core)
	j.completeReport(ctx, t, nil, payloadAt(t, "14%3A30%3A08"), 2)
}

func (j *stationJourney) recoverySubjects(ctx context.Context, t *testing.T) (string, string) {
	t.Helper()
	instance, err := j.core.GetAdapter(ctx, processAdapterID)
	if err != nil || instance.Health.Runtime == nil {
		t.Fatalf("missing station runtime: %v", err)
	}
	runtimeID := string(instance.Health.Runtime.ID)
	heartbeat, err := natswire.AdapterHeartbeatSubject(processAdapterID, runtimeID)
	if err != nil {
		t.Fatal(err)
	}
	availability, err := natswire.EntityAvailabilitySubject(processAdapterID, runtimeID)
	if err != nil {
		t.Fatal(err)
	}
	return heartbeat, availability
}

func observeRecovery(
	ctx context.Context, t *testing.T, nc *nats.Conn, heartbeat, availability string,
) <-chan *nats.Msg {
	t.Helper()
	// A single connection and channel preserve the order of retries and loss.
	events := make(chan *nats.Msg, 64)
	for _, subject := range []string{recoveryGate, heartbeat, availability} {
		if _, subErr := nc.ChanSubscribe(subject, events); subErr != nil {
			t.Fatal(subErr)
		}
	}
	if flushErr := nc.FlushWithContext(ctx); flushErr != nil {
		t.Fatal(flushErr)
	}
	return events
}

func assertNoEarlyRecovery(
	ctx context.Context, t *testing.T, events <-chan *nats.Msg, heartbeat, lossHeartbeat string,
) {
	t.Helper()
	// Include a heartbeat after reconnect, before publishing fresh evidence.
	for range len(events) + 1 {
		select {
		case <-ctx.Done():
			t.Fatal("missing heartbeat after MQTT reconnect")
		case msg := <-events:
			_, status := recoveryRequest(t, msg)
			if (msg.Subject != heartbeat && msg.Subject != lossHeartbeat) || status != "unhealthy" {
				t.Fatal("recovery request before a fresh live report")
			}
		}
	}
}

func waitForRecoveryLoss(
	ctx context.Context, t *testing.T, events <-chan *nats.Msg, first *nats.Msg, id, lossHeartbeat string,
) {
	t.Helper()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("MQTT loss did not supersede the pending request with an unhealthy heartbeat")
		case msg := <-events:
			if msg.Subject == recoveryGate && bytes.Equal(msg.Data, first.Data) {
				continue
			}
			nextID, nextStatus := recoveryRequest(t, msg)
			if msg.Subject != lossHeartbeat {
				t.Fatal("unexpected availability request before loss")
			}
			if nextStatus == "healthy" && lossHeartbeat != recoveryGate {
				continue
			}
			if nextStatus != "unhealthy" || nextID == "" || nextID == id {
				t.Fatal("unexpected request while waiting for MQTT loss")
			}
		}
		return
	}
}

func recoveryRequest(t *testing.T, msg *nats.Msg) (string, string) {
	t.Helper()
	var request natswire.Envelope[struct {
		External struct {
			Status string `json:"status"`
		} `json:"external_system"`
	}]
	if err := json.Unmarshal(msg.Data, &request); err != nil {
		t.Fatal(err)
	}
	return request.ID, request.Data.External.Status
}
