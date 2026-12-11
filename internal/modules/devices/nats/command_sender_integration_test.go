//go:build integration

package nats //nolint:testpackage // Tests exercise package-private NATS wire behavior and fixtures.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	"github.com/mholtzscher/hearth/sdk/adapter"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

func TestCommandSenderDispatchesValidatedCorrelatedRequests(t *testing.T) {
	t.Parallel()
	server, connection, _ := startJetStream(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := startAdapterSessionServer(t, connection, validator)
	session, err := adapter.Connect(ctx, adapter.Config{
		AdapterID: "simulator", SoftwareName: "hearth-simulator",
		SoftwareVersion: "0.1.0", NATSURL: server.ClientURL(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	served := make(chan adapter.Command, 2)
	serveErrors := make(chan error, 1)
	baselineSubscriptions := server.NumSubscriptions()
	go func() {
		serveErrors <- session.ServeCommands(ctx, func(_ context.Context, command adapter.Command, responder adapter.Responder) error {
			served <- command
			if string(command.Parameters) == `{"value":true}` {
				_, acceptErr := responder.Accept()
				return acceptErr
			}
			return responder.Reject("simulated rejection")
		})
	}()
	waitForSubscriptions(t, server, baselineSubscriptions+1)

	sender := NewCommandSender(connection, validator)
	request := devices.CommandRequest{
		ID: devices.CommandID(commandClientCommandID), CorrelationID: devices.CorrelationID(commandClientCorrelationID),
		EntityID: devices.EntityID(testEntityID), OperationName: devices.OperationNameSet,
		Parameters: devices.CommandParameters(`{"value":true}`), Deadline: time.Now().Add(time.Second),
	}
	acceptance, err := sender.Send(ctx, "simulator", lifecycle.claimedRuntimeID(), request)
	if err != nil || !acceptance.Accepted {
		t.Fatalf("accepted response = %#v, %v", acceptance, err)
	}
	command := <-served
	if command.ID != string(request.ID) || command.CorrelationID != string(request.CorrelationID) ||
		command.EntityID != string(request.EntityID) || command.OperationName != string(request.OperationName) {
		t.Fatalf("received command = %#v", command)
	}

	request.Parameters = devices.CommandParameters(`{"value":false}`)
	acceptance, err = sender.Send(ctx, "simulator", lifecycle.claimedRuntimeID(), request)
	if err != nil || acceptance.Accepted {
		t.Fatalf("rejected response = %#v, %v", acceptance, err)
	}
	cancel()
	select {
	case serveErr := <-serveErrors:
		if !errors.Is(serveErr, context.Canceled) {
			t.Fatalf("serve error = %v", serveErr)
		}
	case <-time.After(time.Second):
		t.Fatal("ServeCommands did not stop")
	}
}

func TestCommandSenderClassifiesEntityUnavailableRejection(t *testing.T) {
	t.Parallel()
	server, connection, _ := startJetStream(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	lifecycle := startAdapterSessionServer(t, connection, validator)
	session, err := adapter.Connect(ctx, adapter.Config{
		AdapterID: "simulator", SoftwareName: "hearth-simulator",
		SoftwareVersion: "0.1.0", NATSURL: server.ClientURL(),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	serveErrors := make(chan error, 1)
	baselineSubscriptions := server.NumSubscriptions()
	go func() {
		serveErrors <- session.ServeCommands(ctx, func(
			_ context.Context,
			_ adapter.Command,
			responder adapter.Responder,
		) error {
			return responder.RejectUnavailable("resource unavailable")
		})
	}()
	waitForSubscriptions(t, server, baselineSubscriptions+1)

	sender := NewCommandSender(connection, validator)
	_, err = sender.Send(ctx, "simulator", lifecycle.claimedRuntimeID(), devices.CommandRequest{
		ID: devices.CommandID(commandClientCommandID), CorrelationID: devices.CorrelationID(commandClientCorrelationID),
		EntityID: devices.EntityID(testEntityID), OperationName: devices.OperationNameSet,
		Parameters: devices.CommandParameters(`{"value":false}`), Deadline: time.Now().Add(time.Second),
	})
	if !errors.Is(err, devices.ErrEntityUnavailable) {
		t.Fatalf("error = %v", err)
	}
	cancel()
	if serveErr := <-serveErrors; !errors.Is(serveErr, context.Canceled) {
		t.Fatalf("ServeCommands error = %v", serveErr)
	}
}

func TestCommandSenderClassifiesMissingAdapterAsUnavailable(t *testing.T) {
	t.Parallel()
	_, connection, _ := startJetStream(t)
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	sender := NewCommandSender(connection, validator)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, err = sender.Send(ctx, "missing-adapter", adapters.RuntimeID(testRuntimeID), devices.CommandRequest{
		ID: devices.CommandID(commandClientCommandID), CorrelationID: devices.CorrelationID(commandClientCorrelationID),
		EntityID: devices.EntityID(testEntityID), OperationName: devices.OperationNameSet,
		Parameters: devices.CommandParameters(`{"value":true}`), Deadline: time.Now().Add(time.Second),
	})
	if !errors.Is(err, adapters.ErrAdapterUnhealthy) {
		t.Fatalf("error = %v", err)
	}
}

// commandSpanScenario is one Command request boundary case: a modeled outcome
// keeps the span unset, while a modeled fault records its own code.
type commandSpanScenario struct {
	name      string
	errorType string
	status    codes.Code
	subscribe bool
	shortCtx  bool
}

// This test protects the Command request boundary: an accepted Command and a
// modeled entity_unavailable rejection record nothing on the span, while a
// transport fault or an untrustworthy reply fails it with the boundary's own
// code. The span keeps the Command and Adapter IDs.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandRequestSpanRecordsBoundaryCodes(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	for _, scenario := range []commandSpanScenario{
		{name: "accepted", status: codes.Unset, subscribe: true},
		{name: "entity_unavailable", status: codes.Unset, subscribe: true},
		{name: "malformed", errorType: commandInvalidResponse, status: codes.Error, subscribe: true},
		{name: "wrong_causation", errorType: commandInvalidResponse, status: codes.Error, subscribe: true},
		{name: "wrong_correlation", errorType: commandInvalidResponse, status: codes.Error, subscribe: true},
		{name: "wrong_identity", errorType: commandInvalidResponse, status: codes.Error, subscribe: true},
		{name: "no_responders", errorType: "no_responders", status: codes.Error},
		{name: "timeout", errorType: requestTimeoutCode, status: codes.Error, subscribe: true, shortCtx: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			runCommandSpanScenario(t, recorder, scenario)
		})
	}
}

func runCommandSpanScenario(t *testing.T, recorder *tracetest.SpanRecorder, scenario commandSpanScenario) {
	t.Helper()
	server := natstest.StartServer(t)
	connection, err := natsgo.Connect(server.ClientURL())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(connection.Close)
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	commandID, err := devices.NewCommandID()
	if err != nil {
		t.Fatal(err)
	}
	correlationID, err := devices.NewCorrelationID()
	if err != nil {
		t.Fatal(err)
	}
	request := devices.CommandRequest{
		ID: commandID, CorrelationID: correlationID,
		EntityID: devices.EntityID(testEntityID), OperationName: devices.OperationNameSet,
		Parameters: devices.CommandParameters(`{"value":true}`), Deadline: time.Now().Add(time.Second),
	}
	subject, err := natswire.CommandSubject(
		commandAdapterID, testRuntimeID, string(request.EntityID), string(request.OperationName),
	)
	if err != nil {
		t.Fatal(err)
	}
	if scenario.subscribe {
		subscribeCommandReply(t, connection, subject, validator, scenario.name)
	}
	sender := NewCommandSender(connection, validator)
	acceptance, sendErr := sender.Send(
		commandSendContext(t, scenario.shortCtx), commandAdapterID, adapters.RuntimeID(testRuntimeID), request,
	)
	assertCommandOutcome(t, scenario.name, acceptance, sendErr)
	assertCommandRequestSpan(t, recorder, commandID, scenario)
}

func subscribeCommandReply(
	t *testing.T, connection *natsgo.Conn, subject string, validator *contractsv1.Validator, scenario string,
) {
	t.Helper()
	_, err := connection.Subscribe(subject, func(message *natsgo.Msg) {
		respondToCommand(t, validator, message, scenario)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = connection.Flush(); err != nil {
		t.Fatal(err)
	}
}

func commandSendContext(t *testing.T, short bool) context.Context {
	t.Helper()
	if short {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		t.Cleanup(cancel)
		return ctx
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	return ctx
}

func assertCommandOutcome(t *testing.T, scenario string, acceptance devices.CommandAcceptance, err error) {
	t.Helper()
	switch scenario {
	case "accepted":
		if err != nil || !acceptance.Accepted {
			t.Fatalf("acceptance = %#v, %v", acceptance, err)
		}
	case "entity_unavailable":
		if !errors.Is(err, devices.ErrEntityUnavailable) {
			t.Fatalf("error = %v, want ErrEntityUnavailable", err)
		}
	case "no_responders":
		if !errors.Is(err, adapters.ErrAdapterUnhealthy) {
			t.Fatalf("error = %v, want ErrAdapterUnhealthy", err)
		}
	default:
		if err == nil {
			t.Fatal("request succeeded, want a boundary failure")
		}
	}
}

func assertCommandRequestSpan(
	t *testing.T, recorder *tracetest.SpanRecorder, commandID devices.CommandID, scenario commandSpanScenario,
) {
	t.Helper()
	span, ok := findCommandRequestSpan(recorder.Ended(), commandID)
	if !ok {
		t.Fatalf("%s: no request span", scenario.name)
	}
	if span.Status().Code != scenario.status ||
		commandSpanAttribute(span, "error.type") != scenario.errorType ||
		commandSpanAttribute(span, "hearth.adapter.id") != commandAdapterID {
		t.Fatalf("%s span attrs = %v status = %v", scenario.name, span.Attributes(), span.Status())
	}
}

const commandAdapterID = "span-adapter"

// respondToCommand mirrors one Adapter Command reply. A malformed reply is not
// decodable, a timed-out request is never answered, and the remaining faults
// corrupt exactly one identity field the requester checks.
func respondToCommand(t *testing.T, validator *contractsv1.Validator, message *natsgo.Msg, scenario string) {
	t.Helper()
	if scenario == "timeout" {
		return
	}
	if scenario == "malformed" {
		_ = message.Respond([]byte(`{}`))
		return
	}
	request, err := natswire.Decode[command](validator, contractsv1.CommandRequestSchemaID, message.Data)
	if err != nil {
		t.Error(err)
		return
	}
	response := natswire.Envelope[commandResponse]{
		ID:            "rep_" + strings.TrimPrefix(request.ID, "cmd_"),
		Schema:        contractsv1.CommandResponseSchemaID,
		EmittedAt:     time.Now().UTC().Format(time.RFC3339Nano),
		CorrelationID: request.CorrelationID,
		CausationID:   &request.ID,
		Data:          commandResponse{CommandID: request.ID, Status: statusAccepted},
	}
	switch scenario {
	case "entity_unavailable":
		response.Data = commandResponse{
			CommandID: request.ID, Status: statusRejected,
			Error: &commandError{Code: "entity_unavailable", Message: "unavailable"},
		}
	case "wrong_causation":
		wrong, commandErr := devices.NewCommandID()
		if commandErr != nil {
			t.Error(commandErr)
			return
		}
		value := string(wrong)
		response.CausationID = &value
	case "wrong_correlation":
		wrong, commandErr := devices.NewCorrelationID()
		if commandErr != nil {
			t.Error(commandErr)
			return
		}
		response.CorrelationID = string(wrong)
	case "wrong_identity":
		wrong, commandErr := devices.NewCommandID()
		if commandErr != nil {
			t.Error(commandErr)
			return
		}
		response.Data.CommandID = string(wrong)
	}
	payload, err := natswire.Encode(validator, contractsv1.CommandResponseSchemaID, response)
	if err != nil {
		t.Error(err)
		return
	}
	_ = message.Respond(payload)
}

func findCommandRequestSpan(
	spans []sdktrace.ReadOnlySpan,
	id devices.CommandID,
) (sdktrace.ReadOnlySpan, bool) {
	for _, span := range spans {
		if span.Name() == "nats.command.request" &&
			commandSpanAttribute(span, "hearth.command.id") == string(id) {
			return span, true
		}
	}
	return nil, false
}

func commandSpanAttribute(span sdktrace.ReadOnlySpan, key string) string {
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			return attr.Value.String()
		}
	}
	return ""
}

const (
	commandClientCommandID     = "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	commandClientCorrelationID = "cor_01890f47-7a6b-7c4d-8e9f-0123456789ab"
)

func waitForSubscriptions(t *testing.T, server interface{ NumSubscriptions() uint32 }, minimum uint32) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if server.NumSubscriptions() >= minimum {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("command subscription did not become active")
}
