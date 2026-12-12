package nats //nolint:testpackage // Exercise the package-private observation handler.

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

func TestObservationMessageIdentity(t *testing.T) {
	t.Parallel()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	commandID := testLinkedCommandID
	otherCommandID := "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ac"
	for _, tc := range []struct {
		name      string
		entityID  string
		messageID string
		refresh   *string
		wantCode  string
	}{
		{"matching command", testEntityID, testObservationID, &commandID, ""},
		{"different entity", testOtherEntityID, testObservationID, &commandID, "observation_entity_mismatch"},
		{"different message ID", testEntityID, testSecondObservationID, &commandID, "observation_msg_id_mismatch"},
		{"different refresh command", testEntityID, testObservationID, &otherCommandID, "observation_causation_mismatch"},
		{"causation without refresh", testEntityID, testObservationID, nil, "observation_decode_failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			now := time.Now().UTC().Format(time.RFC3339Nano)
			envelope := natswire.Envelope[observation]{
				ID: testObservationID, Schema: contractsv1.ObservationSchemaID,
				EmittedAt: now, CorrelationID: testCorrelationID, CausationID: &commandID,
				Data: observation{
					EntityID: tc.entityID, Value: []byte(`true`),
					AdapterReceivedAt: now, RefreshForCommand: tc.refresh,
				},
			}
			// Marshal directly so the consumer sees the missing refresh field rejected by the schema.
			payload, encodeErr := json.Marshal(envelope)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			message := newAckOrderingTestMessage(t, payload, tc.messageID, nil)
			logs, logger := newTestLogSink()
			var projected []devices.Observation
			projector := projectorFunc(func(
				_ context.Context, _ string, _ adapters.RuntimeID, input devices.Observation, _ time.Time,
			) (devices.ProjectionResult, error) {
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
