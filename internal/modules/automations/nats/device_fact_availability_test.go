package nats //nolint:testpackage // Tests exercise package-private strict mapping.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

type availabilityFactInput struct {
	factID          string
	entityID        string
	payloadEntityID string
	status          string
	previousStatus  string
	source          string
	reasonCode      string
	receiveOrder    int64
	subjectVariant  string
	causationID     *string
	messageID       string
	emittedAt       time.Time
	correlationID   string
}

func defaultAvailabilityFactInput() availabilityFactInput {
	order := devices.AvailabilityFactCausationID(42)
	return availabilityFactInput{
		factID:          testFactOneID,
		entityID:        testEntityAID,
		payloadEntityID: testEntityAID,
		status:          string(devices.EntityAvailabilityUnavailable),
		previousStatus:  string(devices.EntityAvailabilityAvailable),
		source:          "adapter_health",
		reasonCode:      "adapter.unreachable",
		receiveOrder:    42,
		subjectVariant:  string(devices.EntityAvailabilityUnavailable),
		causationID:     &order,
		messageID:       testFactOneID,
		emittedAt:       mustTestTime(),
		correlationID:   testCorrelationID,
	}
}

func availabilityFactMessage(
	t *testing.T,
	validator *contractsv1.Validator,
	input availabilityFactInput,
) testDeviceFactMessage {
	t.Helper()
	subject := rawDeviceFactSubject(input.entityID, "availability", input.subjectVariant)
	data := map[string]any{
		"entity_id":     input.payloadEntityID,
		"status":        input.status,
		"source":        input.source,
		"receive_order": input.receiveOrder,
		"observed_at":   testEmittedAtString,
	}
	if input.previousStatus != "" {
		data["previous_status"] = input.previousStatus
	}
	if input.reasonCode != "" {
		data["reason_code"] = input.reasonCode
	}
	envelope := natswire.Envelope[map[string]any]{
		ID: input.factID, Schema: contractsv1.AvailabilityFactSchemaID,
		EmittedAt:     input.emittedAt.UTC().Format(time.RFC3339Nano),
		CorrelationID: input.correlationID, CausationID: input.causationID, Data: data,
	}
	payload, encodeErr := natswire.Encode(validator, contractsv1.AvailabilityFactSchemaID, envelope)
	if encodeErr != nil {
		// Deliberately malformed payloads bypass schema encoding so the consumer's
		// strict decode path is exercised.
		payload, encodeErr = json.Marshal(envelope)
		if encodeErr != nil {
			t.Fatalf("encode raw availability fact: %v", encodeErr)
		}
	}
	return testDeviceFactMessage{subject: subject, messageID: input.messageID, payload: payload}
}

func TestMapAvailabilityDeviceFactMapsExactEvidence(t *testing.T) {
	t.Parallel()
	validator := testValidator(t)
	message := availabilityFactMessage(t, validator, defaultAvailabilityFactInput())
	fact, err := mapDeviceFactMessage(validator, message.asWire())
	if err != nil {
		t.Fatal(err)
	}
	availability, ok := fact.(automations.AvailabilityFact)
	if !ok {
		t.Fatalf("mapped family payload = %#v", fact)
	}
	if availability.FactID != devices.DeviceFactID(testFactOneID) ||
		availability.EntityID != devices.EntityID(testEntityAID) ||
		availability.Status != devices.EntityAvailabilityUnavailable ||
		availability.PreviousStatus != devices.EntityAvailabilityAvailable ||
		availability.ReasonCode != "adapter.unreachable" ||
		availability.ReceiveOrder != 42 ||
		!availability.EmittedAt.Equal(mustTestTime()) {
		t.Fatalf("mapped availability fact = %#v", availability)
	}
}

func TestMapAvailabilityDeviceFactRejectsContradictions(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		modify func(*availabilityFactInput)
		code   string
	}{
		{"subject status mismatch", func(input *availabilityFactInput) {
			input.subjectVariant = string(devices.EntityAvailabilityAvailable)
		}, wireCodeSubjectMismatch},
		{"subject entity mismatch", func(input *availabilityFactInput) {
			input.payloadEntityID = testEntityBID
		}, wireCodeSubjectMismatch},
		{"bad receive order", func(input *availabilityFactInput) {
			input.receiveOrder = 0
		}, wireCodeDecodeFailed},
		{"causation mismatch", func(input *availabilityFactInput) {
			other := devices.AvailabilityFactCausationID(7)
			input.causationID = &other
		}, wireCodeCausationMissing},
		{"message id mismatch", func(input *availabilityFactInput) {
			input.messageID = testFactTwoID
		}, wireCodeMsgIDMismatch},
		{"unknown status", func(input *availabilityFactInput) {
			input.status = "missing"
			input.subjectVariant = string(devices.EntityAvailabilityUnavailable)
		}, wireCodeDecodeFailed},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			validator := testValidator(t)
			input := defaultAvailabilityFactInput()
			test.modify(&input)
			message := availabilityFactMessage(t, validator, input)
			if _, err := mapDeviceFactMessage(validator, message.asWire()); err == nil {
				t.Fatal("malformed availability fact accepted")
			} else if got := rejectionCode(err); got != test.code {
				t.Fatalf("rejection code = %q, want %q: %v", got, test.code, err)
			}
		})
	}
}
