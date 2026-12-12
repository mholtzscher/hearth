package nats //nolint:testpackage // Exercise the package-private observation handler.

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
)

func TestObservationMessageIdentity(t *testing.T) {
	t.Parallel()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	example, err := os.ReadFile("../../../../sdk/contracts/v1/testdata/observation-linked.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name     string
		mutate   func(natsgo.Header, map[string]any)
		wantCode string
	}{
		{"matching command", nil, ""},
		{"different entity", func(_ natsgo.Header, data map[string]any) {
			data["entity_id"] = testOtherEntityID
		}, "observation_entity_mismatch"},
		{"different message ID", func(headers natsgo.Header, _ map[string]any) {
			headers.Set(natsgo.MsgIdHdr, testSecondObservationID)
		}, "observation_msg_id_mismatch"},
		{"different refresh command", func(_ natsgo.Header, data map[string]any) {
			data["refresh_for_command_id"] = "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ac"
		}, "observation_causation_mismatch"},
		{"causation without refresh", func(_ natsgo.Header, data map[string]any) {
			delete(data, "refresh_for_command_id")
		}, "observation_decode_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			storedAt := time.Date(2026, 1, 2, 3, 4, 8, 0, time.UTC)
			message := linkedObservationMessage(t, example, storedAt, tc.mutate)
			logs, logger := newTestLogSink()
			var projected []devices.Observation
			projector := projectorFunc(func(
				_ context.Context, adapterID string, runtimeID adapters.RuntimeID, input devices.Observation, observedAt time.Time,
			) (devices.ProjectionResult, error) {
				if adapterID != "simulator" || runtimeID != testRuntimeID || !observedAt.Equal(storedAt) {
					t.Errorf("projection route/time = %q %q %v", adapterID, runtimeID, observedAt)
				}
				projected = append(projected, input)
				return devices.ProjectionResult{Disposition: devices.DispositionApplied}, nil
			})

			handleObservationMessage(t.Context(), message, validator, projector, logger)

			if got := message.ackCount(); got != 1 {
				t.Errorf("Ack calls = %d, want 1", got)
			}
			if message.plainNakCount() != 0 || message.nakWithDelayCount() != 0 || message.termCount() != 0 {
				t.Error("unexpected Nak, delayed Nak or Term")
			}
			requireObservationIdentityOutcome(t, logs, projected, tc.wantCode)
		})
	}
}

func linkedObservationMessage(
	t *testing.T,
	example []byte,
	storedAt time.Time,
	mutate func(natsgo.Header, map[string]any),
) *ackOrderingTestMessage {
	t.Helper()
	var wire struct {
		Subject  string          `json:"subject"`
		Headers  natsgo.Header   `json:"headers"`
		Envelope json.RawMessage `json:"envelope"`
	}
	if err := json.Unmarshal(example, &wire); err != nil {
		t.Fatal(err)
	}
	if mutate != nil {
		var envelope map[string]any
		if err := json.Unmarshal(wire.Envelope, &envelope); err != nil {
			t.Fatal(err)
		}
		data, ok := envelope["data"].(map[string]any)
		if !ok {
			t.Fatal("missing observation data")
		}
		mutate(wire.Headers, data)
		payload, err := json.Marshal(envelope)
		if err != nil {
			t.Fatal(err)
		}
		wire.Envelope = payload
	}
	return &ackOrderingTestMessage{
		metadata: &jetstream.MsgMetadata{Timestamp: storedAt},
		subject:  wire.Subject,
		headers:  wire.Headers,
		data:     wire.Envelope,
		acked:    make(chan struct{}),
	}
}

func requireObservationIdentityOutcome(
	t *testing.T,
	logs *lockedTestLogWriter,
	projected []devices.Observation,
	wantCode string,
) {
	t.Helper()
	invalid := logEvents(logs.records(t), "observation.invalid")
	if wantCode == "" {
		if len(invalid) != 0 || len(projected) != 1 || projected[0].ID != testObservationID ||
			projected[0].EntityID != testEntityID || projected[0].RefreshForCommand == nil ||
			*projected[0].RefreshForCommand != testLinkedCommandID {
			t.Fatalf("expected one matching projection, got %#v:\n%s", projected, logs.output())
		}
		got := projected[0]
		if got.CorrelationID != testCorrelationID || string(got.Value) != "true" ||
			!got.AdapterReceivedAt.Equal(time.Date(2026, 1, 2, 3, 4, 6, 0, time.UTC)) ||
			got.SourceUpdatedAt == nil || !got.SourceUpdatedAt.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
			t.Fatalf("unexpected linked observation: %+v", got)
		}
		return
	}
	if len(projected) != 0 {
		t.Errorf("invalid observation reached projector: %#v", projected)
	}
	if len(invalid) != 1 || invalid[0]["level"] != "WARN" || invalid[0]["error_code"] != wantCode {
		t.Fatalf("want one observation.invalid warning with %s:\n%s", wantCode, logs.output())
	}
	if wantCode != "observation_decode_failed" && invalid[0]["observation_id"] != testObservationID {
		t.Fatalf("wrong observation identity: %#v", invalid[0])
	}
}
