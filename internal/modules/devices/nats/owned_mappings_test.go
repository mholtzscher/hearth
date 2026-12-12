package nats //nolint:testpackage // Tests exercise package-private NATS wire behavior and cursor validation.

import (
	"context"
	"encoding/base64"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

type ownedMappingListerFunc func(
	context.Context,
	string,
	adapters.RuntimeID,
	devices.OwnedMappingPageParams,
) (devices.Page[devices.OwnedMapping], error)

func (lister ownedMappingListerFunc) ListOwnedMappings(
	ctx context.Context,
	adapterID string,
	runtimeID adapters.RuntimeID,
	page devices.OwnedMappingPageParams,
) (devices.Page[devices.OwnedMapping], error) {
	return lister(ctx, adapterID, runtimeID, page)
}

func TestOwnedMappingsCursorRoundTripAndStrictValidation(t *testing.T) {
	t.Parallel()
	position := devices.OwnedMappingPosition{BindingKey: "office-light", EntityKey: "power"}
	valid, err := encodeOwnedMappingCursor("simulator", position)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeOwnedMappingCursor(valid, "simulator")
	if err != nil || !reflect.DeepEqual(*decoded, position) {
		t.Fatalf("decoded cursor = %#v, error = %v", decoded, err)
	}

	malformedJSON := encodeOwnedMappingCursorDocument(`{"v":`)
	trailingJSON := encodeOwnedMappingCursorDocument(
		`{"v":1,"resource":"adapter_owned_mappings","adapter_id":"simulator","binding_key":"office-light","entity_key":"power"}{}`,
	)
	wrongVersion := encodeOwnedMappingCursorDocument(
		`{"v":2,"resource":"adapter_owned_mappings","adapter_id":"simulator","binding_key":"office-light","entity_key":"power"}`,
	)
	wrongResource := encodeOwnedMappingCursorDocument(
		`{"v":1,"resource":"devices","adapter_id":"simulator","binding_key":"office-light","entity_key":"power"}`,
	)
	wrongAdapter := encodeOwnedMappingCursorDocument(
		`{"v":1,"resource":"adapter_owned_mappings","adapter_id":"other","binding_key":"office-light","entity_key":"power"}`,
	)
	invalidBindingKey := encodeOwnedMappingCursorDocument(
		`{"v":1,"resource":"adapter_owned_mappings","adapter_id":"simulator","binding_key":"Office Light","entity_key":"power"}`,
	)
	invalidEntityKey := encodeOwnedMappingCursorDocument(
		`{"v":1,"resource":"adapter_owned_mappings","adapter_id":"simulator","binding_key":"office-light","entity_key":""}`,
	)

	for name, value := range map[string]string{
		"empty":               "",
		"malformed base64url": "not base64!",
		"padded base64url":    valid + "=",
		"noncanonical":        noncanonicalBase64URL(t, valid),
		"malformed JSON":      malformedJSON,
		"trailing JSON":       trailingJSON,
		"wrong version":       wrongVersion,
		"wrong resource":      wrongResource,
		"wrong Adapter scope": wrongAdapter,
		"invalid Binding key": invalidBindingKey,
		"invalid Entity key":  invalidEntityKey,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if _, decodeErr := decodeOwnedMappingCursor(value, "simulator"); decodeErr == nil {
				t.Fatalf("decodeOwnedMappingCursor(%q) succeeded", value)
			}
		})
	}
}

func TestOwnedMappingsServerEnforcesCursorByteLimitBeforeListing(t *testing.T) {
	t.Parallel()
	subject, err := natswire.OwnedMappingsSubject("simulator", testRuntimeID)
	if err != nil {
		t.Fatal(err)
	}
	const document = `{"v":1,"resource":"adapter_owned_mappings","adapter_id":"simulator","binding_key":"office-light","entity_key":"power"}`
	// Raw base64url encodes 1536 bytes as 2048 characters; one extra byte adds two.
	padded := document + strings.Repeat(" ", 1536-len(document))
	atLimit := encodeOwnedMappingCursorDocument(padded)
	oversized := encodeOwnedMappingCursorDocument(padded + " ")
	if len(atLimit) != 2048 || len(oversized) != 2050 {
		t.Fatalf("cursor lengths = %d, %d", len(atLimit), len(oversized))
	}
	if _, decodeErr := decodeOwnedMappingCursor(oversized, "simulator"); decodeErr != nil {
		t.Fatalf("oversized fixture must otherwise be valid: %v", decodeErr)
	}
	calls := 0
	lister := ownedMappingListerFunc(func(
		_ context.Context,
		_ string,
		_ adapters.RuntimeID,
		page devices.OwnedMappingPageParams,
	) (devices.Page[devices.OwnedMapping], error) {
		calls++
		if page.After == nil || page.After.BindingKey != "office-light" || page.After.EntityKey != "power" {
			t.Fatalf("position = %#v", page.After)
		}
		return devices.Page[devices.OwnedMapping]{}, nil
	})
	list := func(cursor string) (ownedMappingsResponse, bool) {
		return handleOwnedMappings(t.Context(), subject, validOwnedMappingsEnvelope(ownedMappingsRequest{
			Cursor: cursor,
		}), lister, slog.New(slog.DiscardHandler))
	}
	response, handled := list(atLimit)
	if !handled || response.Status != "accepted" || response.Error != nil || calls != 1 {
		t.Fatalf("at limit = %#v, handled = %t, calls = %d", response, handled, calls)
	}
	response, handled = list(oversized)
	if !handled || response.Status != "rejected" || response.Error == nil ||
		response.Error.Code != "invalid_cursor" || calls != 1 {
		t.Fatalf("oversized = %#v, handled = %t, calls = %d", response, handled, calls)
	}
}

func TestOwnedMappingsNextCursorUsesBothKeysFromLastBinding(t *testing.T) {
	t.Parallel()
	response, err := acceptedOwnedMappings("simulator", devices.Page[devices.OwnedMapping]{
		Items: []devices.OwnedMapping{
			{BindingKey: "hall-light", EntityKey: "power"},
			{BindingKey: "office-light", EntityKey: "brightness"},
		},
		HasMore: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	position, err := decodeOwnedMappingCursor(response.NextCursor, "simulator")
	if err != nil || position.BindingKey != "office-light" || position.EntityKey != "brightness" {
		t.Fatalf("next position = %#v, error = %v", position, err)
	}
}

const ownedMappingsRequestID = "map_01890f47-7a6b-7c4d-8e9f-0123456789ab"

func validOwnedMappingsEnvelope(data ownedMappingsRequest) natswire.Envelope[ownedMappingsRequest] {
	return natswire.Envelope[ownedMappingsRequest]{
		ID: ownedMappingsRequestID, Schema: contractsv1.OwnedMappingsRequestSchemaID,
		EmittedAt: "2026-09-01T12:00:00Z", CorrelationID: testCorrelationID, Data: data,
	}
}

func encodeOwnedMappingCursorDocument(document string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(document))
}

func noncanonicalBase64URL(t *testing.T, canonical string) string {
	t.Helper()
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	remainder := len(canonical) % 4
	if remainder != 2 && remainder != 3 {
		t.Fatalf("fixture has no unused base64 bits: %q", canonical)
	}
	index := -1
	for candidate := range len(alphabet) {
		if alphabet[candidate] == canonical[len(canonical)-1] {
			index = candidate
			break
		}
	}
	if index < 0 || index&1 != 0 {
		t.Fatalf("unexpected canonical final base64 character %q", canonical[len(canonical)-1])
	}
	return canonical[:len(canonical)-1] + string(alphabet[index|1])
}
