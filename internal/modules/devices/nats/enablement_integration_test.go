//go:build integration

package nats //nolint:testpackage // Tests exercise package-private NATS wire behavior and fixtures.

import (
	"context"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

func TestEntityEnablementServerReturnsCorrelatedAcceptedAndRejectedResponses(t *testing.T) {
	t.Parallel()
	_, connection := startPlainNATS(t)
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	const staleRuntime = "run_01890f47-7a6b-7c4d-8e9f-0123456789ac"
	server, err := StartEntityEnablementServer(connection, validator, entityEnablementSetterFunc(func(
		_ context.Context,
		adapterID string,
		runtimeID adapters.RuntimeID,
		entityID devices.EntityID,
		enabled bool,
	) (bool, error) {
		if adapterID != "simulator" || entityID != devices.EntityID(testEntityID) {
			t.Errorf("setter identity = %q/%q/%q", adapterID, runtimeID, entityID)
		}
		if runtimeID == staleRuntime {
			return false, adapters.ErrRuntimeFenced
		}
		if runtimeID != testRuntimeID {
			t.Errorf("unexpected runtime = %q", runtimeID)
		}
		if enabled {
			return false, devices.ErrEntityWrongAdapter
		}
		return false, nil
	}), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Drain() })

	accepted := requestEntityEnablement(t, connection, validator, testRuntimeID, validEntityEnablementEnvelope(false))
	if accepted.Data.Status != "accepted" || accepted.Data.EntityID != testEntityID ||
		accepted.Data.Enabled == nil || *accepted.Data.Enabled {
		t.Fatalf("accepted response = %#v", accepted)
	}
	request := validEntityEnablementEnvelope(true)
	request.ID = "ena_01890f47-7a6b-7c4d-8e9f-0123456789ac"
	request.CorrelationID = "cor_01890f47-7a6b-7c4d-8e9f-0123456789ad"
	rejected := requestEntityEnablement(t, connection, validator, testRuntimeID, request)
	if rejected.Data.Status != "rejected" || rejected.Data.Error == nil ||
		rejected.Data.Error.Code != "wrong_adapter" || rejected.Data.Enabled != nil || rejected.Data.EntityID != "" {
		t.Fatalf("rejected response = %#v", rejected)
	}
	request.ID = "ena_01890f47-7a6b-7c4d-8e9f-0123456789ae"
	request.CorrelationID = "cor_01890f47-7a6b-7c4d-8e9f-0123456789af"
	fenced := requestEntityEnablement(t, connection, validator, staleRuntime, request)
	if fenced.Data.Status != "rejected" || fenced.Data.Error == nil || fenced.Data.Error.Code != "runtime_fenced" {
		t.Fatalf("fenced response = %#v", fenced)
	}
}

func TestEntityEnablementServerDiscardsRoutePayloadMismatchWithoutInvokingSetter(t *testing.T) {
	t.Parallel()
	_, connection := startPlainNATS(t)
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	logs, logger := newTestLogSink()
	var calls atomic.Int32
	server, err := StartEntityEnablementServer(connection, validator, entityEnablementSetterFunc(func(
		context.Context,
		string,
		adapters.RuntimeID,
		devices.EntityID,
		bool,
	) (bool, error) {
		calls.Add(1)
		return false, nil
	}), logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Drain() })

	request := validEntityEnablementEnvelope(false)
	payload, err := natswire.Encode(validator, contractsv1.EntityEnablementRequestSchemaID, request)
	if err != nil {
		t.Fatal(err)
	}
	otherEntity := "ent_01890f47-7a6c-7c4d-8e9f-0123456789ab"
	subject, err := natswire.EntityEnablementSubject("simulator", testRuntimeID, otherEntity)
	if err != nil {
		t.Fatal(err)
	}
	assertRequestWithoutReply(t, connection, subject, payload, nil)
	if got := calls.Load(); got != 0 {
		t.Fatalf("setter calls = %d, want 0", got)
	}
	discarded := logEvents(logs.records(t), "enablement.request_discarded")
	if len(discarded) != 1 || discarded[0]["error_code"] != "routing_mismatch" ||
		discarded[0]["enablement_id"] != request.ID {
		t.Fatalf("expected routing mismatch for %s:\n%s", request.ID, logs.output())
	}
}

func requestEntityEnablement(
	t *testing.T,
	connection *natsgo.Conn,
	validator *contractsv1.Validator,
	runtimeID string,
	request natswire.Envelope[entityEnablementRequest],
) natswire.Envelope[entityEnablementResponse] {
	t.Helper()
	payload, err := natswire.Encode(validator, contractsv1.EntityEnablementRequestSchemaID, request)
	if err != nil {
		t.Fatal(err)
	}
	subject, err := natswire.EntityEnablementSubject("simulator", runtimeID, testEntityID)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	reply, err := connection.RequestMsgWithContext(ctx, &natsgo.Msg{
		Subject: subject, Header: make(natsgo.Header), Data: payload,
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := natswire.Decode[entityEnablementResponse](
		validator, contractsv1.EntityEnablementResponseSchemaID, reply.Data,
	)
	if err != nil {
		t.Fatal(err)
	}
	if response.CausationID == nil || *response.CausationID != request.ID ||
		response.CorrelationID != request.CorrelationID {
		t.Fatalf("response linkage for %s/%s = %#v", request.ID, request.CorrelationID, response)
	}
	return response
}
