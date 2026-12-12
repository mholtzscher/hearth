package nats //nolint:testpackage // Tests exercise package-private NATS wire behavior and fixtures.

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

const (
	testRuntimeID           = "run_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	testEntityID            = "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	testObservationID       = "obs_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	testSecondObservationID = "obs_01890f47-7a6b-7c4d-8e9f-0123456789ac"
	testThirdObservationID  = "obs_01890f47-7a6b-7c4d-8e9f-0123456789ad"
	testFourthObservationID = "obs_01890f47-7a6b-7c4d-8e9f-0123456789ae"
	testCorrelationID       = "cor_01890f47-7a6b-7c4d-8e9f-0123456789ab"
)

type projectorFunc func(
	context.Context,
	string,
	adapters.RuntimeID,
	devices.Observation,
	time.Time,
) (devices.ProjectionResult, error)

func (projector projectorFunc) ProjectObservation(
	ctx context.Context,
	adapterID string,
	runtimeID adapters.RuntimeID,
	observation devices.Observation,
	observedAt time.Time,
) (devices.ProjectionResult, error) {
	return projector(ctx, adapterID, runtimeID, observation, observedAt)
}

type projectedObservation struct {
	adapterID   string
	runtimeID   adapters.RuntimeID
	observation devices.Observation
	observedAt  time.Time
}

func TestDomainObservationCopiesWireDataAndPointers(t *testing.T) {
	t.Parallel()
	commandID := "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	wire := natswire.Envelope[observation]{
		ID: testObservationID, CorrelationID: testCorrelationID,
		Data: observation{
			EntityID: testEntityID, Value: json.RawMessage(`true`), RefreshForCommand: &commandID,
		},
	}
	sourceUpdatedAt := time.Date(2026, 8, 20, 12, 34, 56, 0, time.UTC)
	trace := devices.DeviceFactTraceContext{Traceparent: testFactTraceparent, Tracestate: testFactTracestate}
	mapped, err := domainObservation(wire, sourceUpdatedAt.Add(time.Second), &sourceUpdatedAt, trace)
	if err != nil {
		t.Fatal(err)
	}
	wantSource := sourceUpdatedAt
	// A wire correlation is a canonical identity: mapping must reject a value
	// that is not one, because the accepted Observation fact carries it.
	malformed := wire
	malformed.CorrelationID = "not-a-correlation"
	if mapped2, malformedErr := domainObservation(
		malformed, sourceUpdatedAt.Add(time.Second), &sourceUpdatedAt, trace,
	); malformedErr == nil {
		t.Fatalf("malformed wire correlation was mapped as %q", mapped2.CorrelationID)
	}

	wire.Data.Value[0] = 'x'
	commandID = "changed"
	sourceUpdatedAt = time.Time{}
	if string(mapped.Value) != "true" || mapped.RefreshForCommand == nil ||
		*mapped.RefreshForCommand != devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab") ||
		mapped.CorrelationID != devices.CorrelationID(testCorrelationID) ||
		mapped.SourceUpdatedAt == nil || !mapped.SourceUpdatedAt.Equal(wantSource) ||
		mapped.Trace != trace {
		t.Fatalf("mapped observation = %#v", mapped)
	}
}

func mustObservationSubject(t *testing.T) string {
	t.Helper()
	subject, err := natswire.ObservationSubject("simulator", testRuntimeID, testEntityID)
	if err != nil {
		t.Fatal(err)
	}
	return subject
}

const testLinkedCommandID = "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab"

func TestObservationConsumerLogsProjectedDispositions(t *testing.T) {
	t.Parallel()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	rejection := devices.RejectionEntityDisabled
	commandID := testLinkedCommandID
	for _, tc := range []struct {
		name      string
		id        string
		result    devices.ProjectionResult
		commandID *string
	}{
		{"applied", testObservationID, devices.ProjectionResult{Disposition: devices.DispositionApplied}, nil},
		{"unchanged", testSecondObservationID, devices.ProjectionResult{Disposition: devices.DispositionUnchanged}, nil},
		{"duplicate", testThirdObservationID, devices.ProjectionResult{Disposition: devices.DispositionDuplicate}, nil},
		{"linked", testFourthObservationID, devices.ProjectionResult{Disposition: devices.DispositionApplied}, &commandID},
		{"rejected", "obs_01890f47-7a6b-7c4d-8e9f-0123456789af", devices.ProjectionResult{
			Disposition: devices.DispositionRejected, Rejection: &rejection,
		}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			logs, logger := newTestLogSink()
			const value = `"sentinel-projection-value"`
			const emittedAt = "2026-08-20T12:34:56Z"
			envelope := natswire.Envelope[observation]{
				ID: tc.id, Schema: contractsv1.ObservationSchemaID, EmittedAt: emittedAt,
				CorrelationID: testCorrelationID, CausationID: tc.commandID,
				Data: observation{
					EntityID: testEntityID, Value: json.RawMessage(value),
					AdapterReceivedAt: emittedAt, RefreshForCommand: tc.commandID,
				},
			}
			payload, encodeErr := natswire.Encode(validator, contractsv1.ObservationSchemaID, envelope)
			if encodeErr != nil {
				t.Fatal(encodeErr)
			}
			message := newAckOrderingTestMessage(t, payload, tc.id, nil)
			calls := 0
			projector := projectorFunc(func(
				_ context.Context, _ string, _ adapters.RuntimeID, input devices.Observation, _ time.Time,
			) (devices.ProjectionResult, error) {
				calls++
				if string(input.ID) != tc.id || string(input.Value) != value || message.ackCount() != 0 {
					t.Fatalf("unexpected or already acknowledged projection: %#v", input)
				}
				return tc.result, nil
			})

			handleObservationMessage(t.Context(), message, validator, projector, logger)

			if calls != 1 || message.ackCount() != 1 || message.plainNakCount() != 0 ||
				message.nakWithDelayCount() != 0 || message.termCount() != 0 {
				t.Fatalf("unexpected settlement: projections=%d Acks=%d", calls, message.ackCount())
			}
			requireProjectedDisposition(t, logs, tc.id, tc.result, tc.commandID)
		})
	}
}

func requireProjectedDisposition(
	t *testing.T,
	logs *lockedTestLogWriter,
	id string,
	result devices.ProjectionResult,
	commandID *string,
) {
	t.Helper()
	records := logs.records(t)
	projected := logEvents(records, "observation.projected")
	if len(projected) != 1 || len(logEvents(records, "observation.processing_failed")) != 0 {
		t.Fatalf("expected one successful projection:\n%s", logs.output())
	}
	record := projected[0]
	if record["level"] != "DEBUG" || record["adapter_id"] != "simulator" || record["entity_id"] != testEntityID ||
		record["observation_id"] != id || record["disposition"] != string(result.Disposition) ||
		record["correlation_id"] != testCorrelationID {
		t.Fatalf("projected record = %#v", record)
	}
	var wantCommand, wantRejection any
	if commandID != nil {
		wantCommand = *commandID
	}
	if result.Rejection != nil {
		wantRejection = string(*result.Rejection)
	}
	if record["command_id"] != wantCommand || record["rejection_code"] != wantRejection {
		t.Fatalf("unexpected command linkage or rejection: %#v", record)
	}
	if strings.Contains(logs.output(), "sentinel-projection-value") {
		t.Fatalf("observation logs contain State values:\n%s", logs.output())
	}
}
