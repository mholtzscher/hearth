package nats

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/attribute"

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

// Reason codes Core assigns when the Adapter's reply cannot be trusted.
const (
	functionInvalidResponse    = "invalid_response"
	functionTransportError     = "transport_error"
	functionAdapterUnavailable = "adapter_unavailable"
	functionOutcomeTimeout     = "outcome_timeout"
)

// Request boundary codes for nats.function.request.
const (
	requestTimeoutCode = "request_timeout"
)

// requestSpanCode maps a NATS request failure to the boundary's own fixed
// code. An owner-context cancellation ends the operation rather than failing
// it, so the span records nothing.
func requestSpanCode(err error) string {
	switch {
	case err == nil, errors.Is(err, context.Canceled):
		return ""
	case errors.Is(err, natsgo.ErrDisconnected):
		return "nats_disconnected"
	case errors.Is(err, natsgo.ErrNoResponders):
		return "no_responders"
	case errors.Is(err, natsgo.ErrTimeout), errors.Is(err, context.DeadlineExceeded):
		return requestTimeoutCode
	default:
		return "request_failed"
	}
}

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
	evidence, spanFailure := invoker.exchange(bounded, invocation, output, correlation, message)
	natswire.EndSpan(span, spanFailure)
	return evidence
}

// exchange sends one request and maps its reply to Evidence. The second result
// is the request boundary's own code for the span when Core cannot trust the
// reply; a modeled Function outcome records nothing on the span.
func (invoker *FunctionInvoker) exchange(
	bounded context.Context,
	invocation adapters.Invocation,
	output *functionschema.Schema,
	correlation string,
	message *natsgo.Msg,
) (adapters.Evidence, string) {
	response, err := invoker.connection.RequestMsgWithContext(bounded, message)
	if errors.Is(err, natsgo.ErrNoResponders) {
		return adapters.NotExecuted{ReasonCode: functionAdapterUnavailable}, requestSpanCode(err)
	}
	if err != nil {
		reason := functionTransportError
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, natsgo.ErrTimeout) {
			reason = functionOutcomeTimeout
		}
		return adapters.Unknown{ReasonCode: reason}, requestSpanCode(err)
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
) (adapters.Evidence, string) {
	id := string(invocation.ID)
	wire, err := natswire.Decode[functionInvokeResponse](
		invoker.validator,
		contractsv1.AdapterFunctionInvokeResponseSchemaID,
		payload,
	)
	if err != nil || wire.CorrelationID != correlation || wire.CausationID == nil || *wire.CausationID != id ||
		wire.Data.InvocationID != id {
		return adapters.Unknown{ReasonCode: functionInvalidResponse}, functionInvalidResponse
	}
	evidence := mapFunctionResponse(wire.Data)
	if unknown, invalid := evidence.(adapters.Unknown); invalid && unknown.ReasonCode == functionInvalidResponse {
		return evidence, functionInvalidResponse
	}
	if _, notExecuted := evidence.(adapters.NotExecuted); !notExecuted && !at.Before(invocation.Deadline) {
		return adapters.Unknown{ReasonCode: functionOutcomeTimeout}, requestTimeoutCode
	}
	evidence, err = adapters.PrepareFunctionEvidence(evidence, output, invocation.Deadline, at)
	if err != nil {
		return adapters.Unknown{ReasonCode: functionInvalidResponse}, functionInvalidResponse
	}
	return evidence, ""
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
