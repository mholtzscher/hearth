package nats //nolint:testpackage // Tests exercise package-private NATS wire behavior and fixtures.

import (
	"context"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

type registrarFunc func(
	context.Context,
	string,
	adapters.RuntimeID,
	devices.Registration,
) (devices.Binding, error)

func (registrar registrarFunc) Register(
	ctx context.Context,
	adapterID string,
	runtimeID adapters.RuntimeID,
	registration devices.Registration,
) (devices.Binding, error) {
	return registrar(ctx, adapterID, runtimeID, registration)
}

func validRegistrationEnvelope() natswire.Envelope[registration] {
	return natswire.Envelope[registration]{
		ID:            "reg_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		Schema:        contractsv1.RegistrationRequestSchemaID,
		EmittedAt:     "2026-08-20T12:34:56Z",
		CorrelationID: testCorrelationID,
		Data: registration{
			BindingKey: "office-light",
			Device:     deviceDescriptor{Name: "Office light", Kind: "light"},
			Entities: []entityDescriptor{{
				Key: "power", ExternalID: "light.office", Name: "Power", Type: "hearth.power/v1",
				Support: []byte(`{"state":{},"operations":{"set":{}}}`),
			}},
		},
	}
}

func TestRegisterCopiesMutableWireFields(t *testing.T) {
	t.Parallel()
	wire := validRegistrationEnvelope().Data
	wire.Device.ExternalID = new("device.office")
	wire.Entities[0].InitiallyEnabled = new(false)
	var mapped devices.Registration
	registrar := registrarFunc(func(
		_ context.Context, _ string, _ adapters.RuntimeID, input devices.Registration,
	) (devices.Binding, error) {
		mapped = input
		return devices.Binding{BindingKey: input.BindingKey}, nil
	})
	if _, err := register(t.Context(), registrar, "simulator", testRuntimeID, wire); err != nil {
		t.Fatal(err)
	}
	*wire.Device.ExternalID = "mutated"
	*wire.Entities[0].InitiallyEnabled = true
	wire.Entities[0].Support[0] = 'x'
	if mapped.Device.ExternalID == nil || *mapped.Device.ExternalID != "device.office" ||
		len(mapped.Entities) != 1 || mapped.Entities[0].InitiallyEnabled == nil ||
		*mapped.Entities[0].InitiallyEnabled ||
		string(mapped.Entities[0].Support) != `{"state":{},"operations":{"set":{}}}` {
		t.Fatalf("registrar inputs were not copied: %#v", mapped)
	}
}
