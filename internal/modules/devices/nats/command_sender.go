package nats

import (
	"context"
	"errors"
	"fmt"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/attribute"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

// Command request boundary codes, used only for the request span when Core
// cannot trust the reply.
const (
	requestTimeoutCode     = "request_timeout"
	commandInvalidResponse = "invalid_response"
)

type CommandSender struct {
	connection *natsgo.Conn
	validator  *contractsv1.Validator
}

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

func NewCommandSender(connection *natsgo.Conn, validator *contractsv1.Validator) *CommandSender {
	return &CommandSender{connection: connection, validator: validator}
}

func (sender *CommandSender) Send(
	ctx context.Context,
	adapterID string,
	runtimeID adapters.RuntimeID,
	request devices.CommandRequest,
) (devices.CommandAcceptance, error) {
	if sender == nil || sender.connection == nil || sender.validator == nil {
		return devices.CommandAcceptance{}, errors.New("command client is not initialized")
	}
	subject, err := natswire.CommandSubject(
		adapterID, string(runtimeID), string(request.EntityID), string(request.OperationName),
	)
	if err != nil {
		return devices.CommandAcceptance{}, err
	}
	envelope := natswire.Envelope[command]{
		ID: string(request.ID), Schema: contractsv1.CommandRequestSchemaID,
		EmittedAt: time.Now().UTC().Format(time.RFC3339Nano), CorrelationID: string(request.CorrelationID),
		Data: command{
			EntityID: string(request.EntityID), OperationName: string(request.OperationName),
			Parameters: append([]byte(nil), request.Parameters...),
			Deadline:   request.Deadline.UTC().Format(time.RFC3339Nano),
		},
	}
	payload, err := natswire.Encode(sender.validator, contractsv1.CommandRequestSchemaID, envelope)
	if err != nil {
		return devices.CommandAcceptance{}, fmt.Errorf("encode command request: %w", err)
	}
	message := &natsgo.Msg{Subject: subject, Header: make(natsgo.Header), Data: payload}
	ctx, span := natswire.StartClientSpan(ctx, string(natswire.CommandRequestSpan), message.Header,
		attribute.String("hearth.command.id", string(request.ID)), attribute.String("hearth.adapter.id", adapterID))
	spanFailure := ""
	defer func() { natswire.EndSpan(span, spanFailure) }()
	reply, err := sender.connection.RequestMsgWithContext(ctx, message)
	if err != nil {
		spanFailure = requestSpanCode(err)
		if commandUnavailable(err) {
			return devices.CommandAcceptance{}, fmt.Errorf(
				"%w: command adapter unhealthy: %w",
				adapters.ErrAdapterUnhealthy,
				err,
			)
		}
		return devices.CommandAcceptance{}, fmt.Errorf("request command: %w", err)
	}
	response, err := natswire.Decode[commandResponse](sender.validator, contractsv1.CommandResponseSchemaID, reply.Data)
	if err != nil {
		spanFailure = commandInvalidResponse
		return devices.CommandAcceptance{}, fmt.Errorf("decode command response: %w", err)
	}
	if response.CausationID == nil || *response.CausationID != string(request.ID) {
		spanFailure = commandInvalidResponse
		return devices.CommandAcceptance{}, errors.New("command response causation ID does not match request")
	}
	if response.CorrelationID != string(request.CorrelationID) {
		spanFailure = commandInvalidResponse
		return devices.CommandAcceptance{}, errors.New("command response correlation ID does not match request")
	}
	if response.Data.CommandID != string(request.ID) {
		spanFailure = commandInvalidResponse
		return devices.CommandAcceptance{}, errors.New("command response command ID does not match request")
	}
	// An entity_unavailable rejection is a modeled outcome, not a boundary
	// fault, so the span stays unset.
	if response.Data.Status == statusRejected && response.Data.Error.Code == "entity_unavailable" {
		return devices.CommandAcceptance{}, devices.ErrEntityUnavailable
	}
	return devices.CommandAcceptance{Accepted: response.Data.Status == statusAccepted}, nil
}

func commandUnavailable(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, natsgo.ErrNoResponders) ||
		errors.Is(err, natsgo.ErrTimeout) || errors.Is(err, natsgo.ErrDisconnected) ||
		errors.Is(err, natsgo.ErrConnectionClosed) || errors.Is(err, natsgo.ErrConnectionDraining)
}
