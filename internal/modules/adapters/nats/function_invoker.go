package nats

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/sdk/contracts/functionschema"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

type functionInvokeRequest struct {
	InvocationID    string          `json:"invocation_id"`
	CatalogRevision string          `json:"catalog_revision"`
	FunctionKey     string          `json:"function_key"`
	Arguments       json.RawMessage `json:"arguments"`
	Deadline        string          `json:"deadline"`
}
type functionInvokeResponse struct {
	InvocationID string          `json:"invocation_id"`
	Status       string          `json:"status"`
	Result       json.RawMessage `json:"result,omitempty"`
	ReasonCode   string          `json:"reason_code,omitempty"`
}

type FunctionInvoker struct {
	connection *natsgo.Conn
	validator  *contractsv1.Validator
}

const functionInvalidResponse = "invalid_response"

// Reason codes Core assigns when the Adapter's reply cannot be trusted.
const (
	functionTransportError     = "transport_error"
	functionAdapterUnavailable = "adapter_unavailable"
	functionOutcomeTimeout     = "outcome_timeout"
)

func NewFunctionInvoker(connection *natsgo.Conn, validator *contractsv1.Validator) *FunctionInvoker {
	return &FunctionInvoker{connection: connection, validator: validator}
}

var _ adapters.FunctionInvoker = (*FunctionInvoker)(nil)

// Invoke attempts one runtime-pinned request without application retry.
// Uncertain delivery is retained as uncertain execution.
func (invoker *FunctionInvoker) Invoke(ctx context.Context, invocation adapters.Invocation) adapters.Evidence {
	if !time.Now().Before(invocation.Deadline) {
		return adapters.NotExecuted{ReasonCode: "deadline_expired"}
	}
	subject, err := natswire.FunctionInvokeSubject(invocation.Route.AdapterID, string(invocation.Route.RuntimeID))
	if err != nil || invoker.connection == nil || invoker.validator == nil {
		return adapters.Unknown{ReasonCode: functionTransportError}
	}
	if _, err = adapters.ParseInvocationID(string(invocation.ID)); err != nil {
		return adapters.Unknown{ReasonCode: functionInvalidResponse}
	}
	_, input, output, err := adapters.PrepareDescriptor(invocation.Function)
	if err != nil {
		return adapters.Unknown{ReasonCode: functionInvalidResponse}
	}
	arguments, err := input.Normalize(invocation.Arguments)
	if err != nil || !adapters.ValidFunctionTime(invocation.StartedAt) ||
		!invocation.Deadline.Equal(
			invocation.StartedAt.Add(time.Duration(invocation.Function.TimeoutMS)*time.Millisecond),
		) {
		return adapters.Unknown{ReasonCode: functionInvalidResponse}
	}
	id := string(invocation.ID)
	correlation := "cor_" + strings.TrimPrefix(id, "afi_")
	request := natswire.Envelope[functionInvokeRequest]{
		ID:            id,
		Schema:        contractsv1.AdapterFunctionInvokeRequestSchemaID,
		EmittedAt:     time.Now().UTC().Format(time.RFC3339Nano),
		CorrelationID: correlation,
		Data: functionInvokeRequest{
			InvocationID:    id,
			CatalogRevision: string(invocation.CatalogRevision),
			FunctionKey: string(
				invocation.Function.Key,
			),
			Arguments: arguments,
			Deadline:  invocation.Deadline.UTC().Format(time.RFC3339Nano),
		},
	}
	payload, err := natswire.Encode(invoker.validator, contractsv1.AdapterFunctionInvokeRequestSchemaID, request)
	if err != nil {
		return adapters.Unknown{ReasonCode: functionInvalidResponse}
	}
	bounded, cancel := context.WithDeadline(ctx, invocation.Deadline)
	defer cancel()
	if bounded.Err() != nil || !time.Now().Before(invocation.Deadline) {
		return adapters.NotExecuted{ReasonCode: "deadline_expired"}
	}
	if !invoker.connection.IsConnected() {
		return adapters.NotExecuted{ReasonCode: functionAdapterUnavailable}
	}
	message := &natsgo.Msg{Subject: subject, Header: make(natsgo.Header), Data: payload}
	bounded, span := natswire.StartClientSpan(
		bounded,
		string(natswire.FunctionRequestSpan),
		message.Header,
		attribute.String(
			"hearth.function.invocation.id",
			id,
		),
		attribute.String("hearth.adapter.id", invocation.Route.AdapterID),
	)
	defer span.End()
	evidence := invoker.exchange(bounded, invocation, output, correlation, message)
	recordFunctionOutcome(span, evidence)
	return evidence
}

// exchange sends one request and maps its reply to Evidence.
func (invoker *FunctionInvoker) exchange(
	bounded context.Context,
	invocation adapters.Invocation,
	output *functionschema.Schema,
	correlation string,
	message *natsgo.Msg,
) adapters.Evidence {
	response, err := invoker.connection.RequestMsgWithContext(bounded, message)
	if errors.Is(err, natsgo.ErrNoResponders) {
		return adapters.NotExecuted{ReasonCode: functionAdapterUnavailable}
	}
	if err != nil {
		reason := functionTransportError
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, natsgo.ErrTimeout) {
			reason = functionOutcomeTimeout
		}
		return adapters.Unknown{ReasonCode: reason}
	}
	at := time.Now().UTC()
	return invoker.responseEvidence(invocation, output, correlation, response.Data, at)
}

func (invoker *FunctionInvoker) responseEvidence(
	invocation adapters.Invocation,
	output *functionschema.Schema,
	correlation string,
	payload []byte,
	at time.Time,
) adapters.Evidence {
	id := string(invocation.ID)
	wire, err := natswire.Decode[functionInvokeResponse](
		invoker.validator,
		contractsv1.AdapterFunctionInvokeResponseSchemaID,
		payload,
	)
	if err != nil || wire.CorrelationID != correlation || wire.CausationID == nil || *wire.CausationID != id ||
		wire.Data.InvocationID != id {
		return adapters.Unknown{ReasonCode: functionInvalidResponse}
	}
	evidence := mapFunctionResponse(wire.Data)
	if _, notExecuted := evidence.(adapters.NotExecuted); !notExecuted && !at.Before(invocation.Deadline) {
		return adapters.Unknown{ReasonCode: functionOutcomeTimeout}
	}
	evidence, err = adapters.PrepareFunctionEvidence(evidence, output, invocation.Deadline, at)
	if err != nil {
		return adapters.Unknown{ReasonCode: functionInvalidResponse}
	}
	return evidence
}

func mapFunctionResponse(response functionInvokeResponse) adapters.Evidence {
	switch response.Status {
	case "succeeded":
		return adapters.Succeeded{Result: response.Result}
	case "failed":
		return adapters.Failed{ReasonCode: response.ReasonCode}
	case "not_executed":
		return adapters.NotExecuted{ReasonCode: response.ReasonCode}
	case "unknown":
		return adapters.Unknown{ReasonCode: response.ReasonCode}
	default:
		return adapters.Unknown{ReasonCode: functionInvalidResponse}
	}
}

// recordFunctionOutcome adds the Evidence outcome to the request span. A
// failure's reason code sets error.type; transport faults, where Core cannot
// trust any reply, also fail the span.
func recordFunctionOutcome(span trace.Span, evidence adapters.Evidence) {
	var outcome, reasonCode string
	switch evidence := evidence.(type) {
	case adapters.Succeeded:
		span.SetAttributes(attribute.String("hearth.outcome", "succeeded"))
		return
	case adapters.Failed:
		outcome, reasonCode = "failed", evidence.ReasonCode
	case adapters.NotExecuted:
		outcome, reasonCode = "not_executed", evidence.ReasonCode
	case adapters.Unknown:
		outcome, reasonCode = "unknown", evidence.ReasonCode
	default:
		return
	}
	span.SetAttributes(attribute.String("hearth.outcome", outcome), attribute.String("error.type", reasonCode))
	switch reasonCode {
	case functionTransportError, functionOutcomeTimeout, functionInvalidResponse, functionAdapterUnavailable:
		span.SetStatus(codes.Error, reasonCode)
	}
}
