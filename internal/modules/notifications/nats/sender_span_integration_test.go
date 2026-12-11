//go:build integration

package nats_test

import (
	"context"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/internal/modules/notifications"
	notificationnats "github.com/mholtzscher/hearth/internal/modules/notifications/nats"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

// This test protects the Notification request boundary: a modeled Adapter
// outcome records nothing on the span, while a request Core cannot trust fails
// it with the boundary's own code. The span keeps the attempt and Adapter IDs.
//
//nolint:paralleltest,gocognit // Replaces the provider; the table drives independent boundary faults.
func TestNotificationRequestSpanFailsOnlyOnTransportFaults(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	for _, scenario := range []struct {
		name      string
		errorType string
		status    codes.Code
		outcome   notifications.Outcome
		reason    string
		subscribe bool
	}{
		{"rejected", "", codes.Unset, notifications.Rejected, "provider_forbidden", true},
		{"malformed", "invalid_response", codes.Error, notifications.Unknown, "invalid_response", true},
		{
			"no_responders", "no_responders", codes.Error,
			notifications.NotSent, "destination_unavailable", false,
		},
		{"lost", "request_timeout", codes.Error, notifications.Unknown, "outcome_timeout", true},
	} {
		connection, validator := transportFixture(t)
		attempt := testAttempt(t)
		if scenario.name == "lost" {
			attempt.Deadline = time.Now().Add(100 * time.Millisecond)
		}
		sender := notificationnats.NewSender(connection, validator)
		subject, err := natswire.NotificationSendSubject(attempt.Route.AdapterID, attempt.Route.RuntimeID)
		if err != nil {
			t.Fatal(err)
		}
		if scenario.subscribe {
			_, err = connection.Subscribe(subject, func(message *natsgo.Msg) {
				respondToSend(t, validator, message, attempt, scenario.name)
			})
			if err != nil {
				t.Fatal(err)
			}
			if err = connection.Flush(); err != nil {
				t.Fatal(err)
			}
		}
		evidence := sender.Send(context.Background(), attempt)
		if evidence.Outcome != scenario.outcome || evidence.ReasonCode != scenario.reason {
			t.Fatalf("%s evidence = %+v", scenario.name, evidence)
		}
		span, ok := findAttemptSpan(recorder.Ended(), attempt.ID)
		if !ok {
			t.Fatalf("%s: no request span", scenario.name)
		}
		if span.Status().Code != scenario.status || attemptSpanAttribute(span, "error.type") != scenario.errorType ||
			attemptSpanAttribute(span, "hearth.adapter.id") != attempt.Route.AdapterID {
			t.Fatalf("%s span attrs = %v status = %v", scenario.name, span.Attributes(), span.Status())
		}
	}
}

func findAttemptSpan(
	spans []sdktrace.ReadOnlySpan,
	id notifications.AttemptID,
) (sdktrace.ReadOnlySpan, bool) {
	for _, span := range spans {
		if span.Name() == "nats.notification.request" &&
			attemptSpanAttribute(span, "hearth.notification.attempt.id") == string(id) {
			return span, true
		}
	}
	return nil, false
}

func attemptSpanAttribute(span sdktrace.ReadOnlySpan, key string) string {
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			return attr.Value.String()
		}
	}
	return ""
}
