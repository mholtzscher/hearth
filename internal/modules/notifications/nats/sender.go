// Package nats maps notification registration and one-shot sends to Hearth envelopes.
package nats

import (
	"context"
	"errors"
	"strings"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel/attribute"

	"github.com/mholtzscher/hearth/internal/modules/notifications"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

type sendRequest struct {
	AttemptID string `json:"attempt_id"`
	LocalKey  string `json:"local_key"`
	Title     string `json:"title,omitempty"`
	Message   string `json:"message"`
	Deadline  string `json:"deadline"`
}
type sendResponse struct {
	AttemptID  string `json:"attempt_id"`
	Outcome    string `json:"outcome"`
	ReasonCode string `json:"reason_code,omitempty"`
	Receipt    string `json:"receipt,omitempty"`
}
type Sender struct {
	connection *natsgo.Conn
	validator  *contractsv1.Validator
}

// Reason codes Core assigns when the Adapter's reply cannot be trusted.
const (
	invalidResponse = "invalid_response"
	transportError  = "transport_error"
	outcomeTimeout  = "outcome_timeout"
)

// requestTimeoutCode is the boundary code for a request that reached its
// deadline.
const requestTimeoutCode = "request_timeout"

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

func NewSender(connection *natsgo.Conn, validator *contractsv1.Validator) *Sender {
	return &Sender{connection: connection, validator: validator}
}

var _ notifications.Sender = (*Sender)(nil)

func (s *Sender) Send(ctx context.Context, a notifications.Attempt) notifications.Evidence {
	if !time.Now().Before(a.Deadline) {
		return notifications.Evidence{Outcome: notifications.NotSent, ReasonCode: "deadline_expired"}
	}
	subject, err := natswire.NotificationSendSubject(a.Route.AdapterID, a.Route.RuntimeID)
	if err != nil {
		return notifications.Evidence{Outcome: notifications.Unknown, ReasonCode: transportError}
	}
	id := string(a.ID)
	correlationID := "cor_" + strings.TrimPrefix(id, "ntf_")
	envelope := natswire.Envelope[sendRequest]{
		ID:            id,
		Schema:        contractsv1.NotificationSendRequestSchemaID,
		EmittedAt:     time.Now().UTC().Format(time.RFC3339Nano),
		CorrelationID: correlationID,
		Data: sendRequest{
			AttemptID: id,
			LocalKey:  a.Route.LocalKey,
			Title:     a.Message.Title,
			Message:   a.Message.Text,
			Deadline:  a.Deadline.UTC().Format(time.RFC3339Nano),
		},
	}
	payload, err := natswire.Encode(s.validator, contractsv1.NotificationSendRequestSchemaID, envelope)
	if err != nil {
		return notifications.Evidence{Outcome: notifications.Unknown, ReasonCode: invalidResponse}
	}
	bounded, cancel := context.WithDeadline(ctx, a.Deadline)
	defer cancel()
	if bounded.Err() != nil {
		return notifications.Evidence{Outcome: notifications.NotSent, ReasonCode: "deadline_expired"}
	}
	request := &natsgo.Msg{Subject: subject, Header: make(natsgo.Header), Data: payload}
	bounded, span := natswire.StartClientSpan(
		bounded,
		string(natswire.NotificationRequestSpan),
		request.Header,
		attribute.String(
			"hearth.notification.attempt.id",
			id,
		),
		attribute.String("hearth.adapter.id", a.Route.AdapterID),
	)
	evidence, spanFailure := s.exchange(bounded, request, a, id, correlationID)
	natswire.EndSpan(span, spanFailure)
	return evidence
}

// exchange sends one request and maps its reply to Evidence. The second result
// is the request boundary's own code for the span when Core cannot trust the
// reply; a modeled Notification outcome records nothing on the span.
func (s *Sender) exchange(
	bounded context.Context, request *natsgo.Msg, a notifications.Attempt, id, correlationID string,
) (notifications.Evidence, string) {
	response, err := s.connection.RequestMsgWithContext(bounded, request)
	if errors.Is(err, natsgo.ErrNoResponders) {
		return notifications.Evidence{Outcome: notifications.NotSent, ReasonCode: "destination_unavailable"},
			requestSpanCode(err)
	}
	if err != nil {
		reason := transportError
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, natsgo.ErrTimeout) {
			reason = outcomeTimeout
		}
		return notifications.Evidence{Outcome: notifications.Unknown, ReasonCode: reason}, requestSpanCode(err)
	}
	if !time.Now().Before(a.Deadline) {
		return notifications.Evidence{Outcome: notifications.Unknown, ReasonCode: outcomeTimeout}, requestTimeoutCode
	}
	wire, err := natswire.Decode[sendResponse](s.validator, contractsv1.NotificationSendResponseSchemaID, response.Data)
	if err != nil || wire.CorrelationID != correlationID || wire.CausationID == nil || *wire.CausationID != id ||
		wire.Data.AttemptID != id {
		return notifications.Evidence{Outcome: notifications.Unknown, ReasonCode: invalidResponse}, invalidResponse
	}
	e := notifications.Evidence{
		Outcome:    notifications.Outcome(wire.Data.Outcome),
		ReasonCode: wire.Data.ReasonCode,
		Receipt:    wire.Data.Receipt,
	}
	if notifications.ValidateEvidence(e) != nil {
		return notifications.Evidence{Outcome: notifications.Unknown, ReasonCode: invalidResponse}, invalidResponse
	}
	return e, ""
}
