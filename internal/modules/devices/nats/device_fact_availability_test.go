package nats //nolint:testpackage // Wire mapping is private to the producer.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

// TestAvailabilityDeviceFactWireMatchesTheContract protects A4: the published
// payload validates against availability-fact.schema.json and its subject names
// the Entity, family and effective status the parser round-trips.
func TestAvailabilityDeviceFactWireMatchesTheContract(t *testing.T) {
	t.Parallel()
	validator := testDeviceFactValidator(t)
	observedAt := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	entityID := mustEntityID(t)
	fact := testAvailabilityFact(t, entityID, devices.EntityAvailabilityUnavailable, observedAt)
	message, err := mapAvailabilityDeviceFact(validator, fact)
	if err != nil {
		t.Fatal(err)
	}
	wantSubject := "hearth.v1.core.fact.entity." + string(entityID) + ".availability.unavailable"
	if message.subject != wantSubject {
		t.Fatalf("subject = %q, want %q", message.subject, wantSubject)
	}
	route, err := natswire.ParseDeviceFactSubject(message.subject)
	if err != nil {
		t.Fatal(err)
	}
	if route.EntityID != string(entityID) || route.Family != natswire.DeviceFactFamilyAvailability ||
		route.Variant != natswire.AvailabilityFactUnavailable {
		t.Fatalf("route = %#v", route)
	}
	envelope := decodeTestFactEnvelope(t, validator, contractsv1.AvailabilityFactSchemaID, message.payload)
	if envelope.CausationID == nil ||
		*envelope.CausationID != devices.AvailabilityFactCausationID(fact.ReceiveOrder) {
		t.Fatalf(
			"causation_id = %v, want %q",
			envelope.CausationID,
			devices.AvailabilityFactCausationID(fact.ReceiveOrder),
		)
	}
	var data availabilityFactData
	if err = json.Unmarshal(envelope.Data, &data); err != nil {
		t.Fatal(err)
	}
	wantData := availabilityFactData{
		EntityID:       string(entityID),
		Status:         "unavailable",
		PreviousStatus: "available",
		Source:         "adapter_health",
		ReasonCode:     "adapter.simulator.offline",
		ReceiveOrder:   42,
		ObservedAt:     formatFactTime(observedAt),
	}
	if data != wantData {
		t.Fatalf("data = %#v, want %#v", data, wantData)
	}
}

// TestAvailabilityDeviceFactOmitsAbsentOptionalFields keeps first-status and
// reason-less facts free of empty members the strict schema would reject as
// misleading evidence.
func TestAvailabilityDeviceFactOmitsAbsentOptionalFields(t *testing.T) {
	t.Parallel()
	validator := testDeviceFactValidator(t)
	fact := testAvailabilityFact(
		t, mustEntityID(t), devices.EntityAvailabilityAvailable, time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC),
	)
	fact.PreviousStatus = ""
	fact.ReasonCode = ""
	fact.Source = "core"
	message, err := mapAvailabilityDeviceFact(validator, fact)
	if err != nil {
		t.Fatal(err)
	}
	envelope := decodeTestFactEnvelope(t, validator, contractsv1.AvailabilityFactSchemaID, message.payload)
	var members map[string]json.RawMessage
	if err = json.Unmarshal(envelope.Data, &members); err != nil {
		t.Fatal(err)
	}
	for _, absent := range []string{"previous_status", "reason_code"} {
		if _, present := members[absent]; present {
			t.Fatalf("%s is present on a fact that carries none: %s", absent, envelope.Data)
		}
	}
}
