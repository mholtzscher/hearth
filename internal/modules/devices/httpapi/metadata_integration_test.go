//go:build integration

package httpapi //nolint:testpackage // HTTP integration tests reuse real SQLite transport fixtures.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestMetadataHTTPStorageFailuresRollbackAndHideDetails(t *testing.T) {
	t.Parallel()
	fixture := newEntityEventAPIFixture(t)
	before, err := fixture.service.GetEntity(context.Background(), fixture.power)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"devices", "entities"} {
		if _, triggerErr := fixture.database.Exec(
			"CREATE TRIGGER fail_" + table + " BEFORE UPDATE OF name_override ON " + table + " BEGIN SELECT RAISE(ABORT, 'private SQLite diagnostic'); END",
		); triggerErr != nil {
			t.Fatal(triggerErr)
		}
	}
	for _, path := range []string{"/v1/devices/" + string(before.Entity.DeviceID), "/v1/entities/" + string(fixture.power)} {
		body := `{"name_override":"Must roll back"}`
		if path == "/v1/entities/"+string(fixture.power) {
			body = `{"enabled":false,"name_override":"Must roll back"}`
		}
		response := metadataRequest(fixture.router, http.MethodPatch, path, body)
		if response.Code != http.StatusInternalServerError ||
			bytes.Contains(response.Body.Bytes(), []byte("private SQLite diagnostic")) {
			t.Fatalf("storage failure = %d: %s", response.Code, response.Body.String())
		}
	}
	after, err := fixture.service.GetEntity(context.Background(), fixture.power)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("failed HTTP mixed patch mutated Entity = %#v, %v", after, err)
	}
	aggregate, err := fixture.service.GetDevice(
		context.Background(),
		devices.GetDeviceParams{ID: before.Entity.DeviceID, EntityLimit: 100},
	)
	if err != nil || aggregate.Device.NameOverride != nil || aggregate.Device.Name != "Office buttons" {
		t.Fatalf("failed HTTP patch mutated Device = %#v, %v", aggregate, err)
	}
}

func TestMetadataHTTPRejectsInvalidNamesWithoutMutation(t *testing.T) {
	t.Parallel()
	fixture := newEntityEventAPIFixture(t)
	view, err := fixture.service.GetEntity(context.Background(), fixture.power)
	if err != nil {
		t.Fatal(err)
	}
	entityPath := "/v1/entities/" + string(fixture.power)
	devicePath := "/v1/devices/" + string(view.Entity.DeviceID)
	for _, path := range []string{entityPath, devicePath} {
		for _, body := range []string{`{"name_override":"   "}`, `{"name_override":"Kitchen\n"}`} {
			response := metadataRequest(fixture.router, http.MethodPatch, path, body)
			if response.Code != http.StatusBadRequest {
				t.Fatalf("%s %s = %d: %s", path, body, response.Code, response.Body.String())
			}
		}
	}
	response := metadataRequest(fixture.router, http.MethodPatch, entityPath, `{"enabled":false,"name_override":" "}`)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid mixed patch = %d: %s", response.Code, response.Body.String())
	}
	after, err := fixture.service.GetEntity(context.Background(), fixture.power)
	if err != nil || !reflect.DeepEqual(view, after) {
		t.Fatalf("malformed requests mutated Entity: %#v, %v", after, err)
	}
	aggregate, err := fixture.service.GetDevice(
		context.Background(),
		devices.GetDeviceParams{ID: view.Entity.DeviceID, EntityLimit: 1},
	)
	if err != nil || aggregate.Device.NameOverride != nil || aggregate.Device.Name != "Office buttons" {
		t.Fatalf("malformed requests mutated Device: %#v, %v", aggregate, err)
	}
}

func TestMetadataHTTPRejectsUnknownIDs(t *testing.T) {
	t.Parallel()
	fixture := newEntityEventAPIFixture(t)
	for _, path := range []string{"/v1/entities/" + string(apiEntityID), "/v1/devices/" + string(apiDeviceID)} {
		for _, body := range []string{`{"name_override":null}`, `{}`} {
			if response := metadataRequest(fixture.router, http.MethodPatch, path, body); response.Code != 404 {
				t.Fatalf("unknown ID with patch %s = %d: %s", body, response.Code, response.Body.String())
			}
		}
	}
}

func TestMetadataHTTPEmptyPatchReadsWithoutMutation(t *testing.T) {
	t.Parallel()
	fixture := newEntityEventAPIFixture(t)
	override := "Pinned name"
	enabled := false
	before, err := fixture.service.PatchEntity(context.Background(), fixture.power, devices.EntityPatch{
		Enabled: &enabled, NameEdit: &devices.NameEdit{Override: &override},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = fixture.service.PatchDevice(context.Background(), before.Entity.DeviceID, devices.DevicePatch{
		NameEdit: &devices.NameEdit{Override: &override},
	}); err != nil {
		t.Fatal(err)
	}
	// Any attempted write, including an update that leaves values unchanged,
	// fails. Empty patches must use reads rather than mutation workflows.
	for _, table := range []string{"devices", "entities"} {
		if _, err = fixture.database.Exec(
			"CREATE TRIGGER reject_noop_" + table + " BEFORE UPDATE ON " + table + " BEGIN SELECT RAISE(ABORT, 'unexpected mutation'); END",
		); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"/v1/entities/" + string(fixture.power), "/v1/devices/" + string(before.Entity.DeviceID)} {
		response := metadataRequest(fixture.router, http.MethodPatch, path, `{}`)
		if response.Code != 200 {
			t.Fatalf("empty patch %s = %d: %s", path, response.Code, response.Body.String())
		}
		var body map[string]any
		if err = json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body["name"] != "Pinned name" || body["name_override"] != "Pinned name" || body["id"] == nil ||
			body["entities"] != nil {
			t.Fatalf("empty PATCH did not return the metadata representation: %#v", body)
		}
		if path == "/v1/entities/"+string(fixture.power) && body["enabled"] != false {
			t.Fatalf("empty PATCH lost current enablement: %#v", body)
		}
	}
	after, err := fixture.service.GetEntity(context.Background(), fixture.power)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("empty patch changed Entity: %#v, %v", after, err)
	}
}

func TestMetadataHTTPReadsUseCurrentNaming(t *testing.T) {
	t.Parallel()
	fixture := newEntityEventAPIFixture(t)
	view, err := fixture.service.GetEntity(context.Background(), fixture.power)
	if err != nil {
		t.Fatal(err)
	}
	entityPath := "/v1/entities/" + string(fixture.power)
	devicePath := "/v1/devices/" + string(view.Entity.DeviceID)
	response := metadataRequest(
		fixture.router,
		http.MethodPatch,
		entityPath,
		`{"enabled":false,"name_override":"  Kitchen  ceiling  "}`,
	)
	if response.Code != 200 {
		t.Fatalf("mixed patch = %d: %s", response.Code, response.Body.String())
	}
	var entity EntityBody
	if err = json.Unmarshal(response.Body.Bytes(), &entity); err != nil {
		t.Fatal(err)
	}
	if entity.Enabled || entity.Name != "Kitchen  ceiling" || entity.AdapterName != "Power" ||
		entity.NameOverride == nil ||
		*entity.NameOverride != entity.Name {
		t.Fatalf("mixed PATCH body = %#v", entity)
	}
	duplicate := metadataRequest(
		fixture.router,
		http.MethodPatch,
		"/v1/entities/"+string(fixture.buttons),
		`{"name_override":"Kitchen  ceiling"}`,
	)
	if duplicate.Code != http.StatusOK {
		t.Fatalf("duplicate Entity name = %d: %s", duplicate.Code, duplicate.Body.String())
	}
	response = metadataRequest(
		fixture.router,
		http.MethodPatch,
		devicePath,
		`{"name_override":"Kitchen  ceiling"}`,
	)
	if response.Code != 200 {
		t.Fatalf("Device patch = %d: %s", response.Code, response.Body.String())
	}
	var device DeviceBody
	if err = json.Unmarshal(response.Body.Bytes(), &device); err != nil {
		t.Fatal(err)
	}
	if device.Name != entity.Name || device.AdapterName != "Office buttons" || device.NameOverride == nil {
		t.Fatalf("Device PATCH body = %#v", device)
	}
	// Read all HTTP list/detail paths after the same mutation.
	assertMetadataReads(t, fixture, view.Entity.DeviceID, false)
	for _, path := range []string{entityPath, devicePath} {
		response = metadataRequest(fixture.router, http.MethodPatch, path, `{"name_override":null}`)
		if response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte(`"name_override":null`)) {
			t.Fatalf("reset = %d: %s", response.Code, response.Body.String())
		}
	}
	assertMetadataReads(t, fixture, view.Entity.DeviceID, true)
	after, err := fixture.service.GetEntity(context.Background(), fixture.power)
	if err != nil || after.Entity.Enabled || after.Entity.Name != "Power" {
		t.Fatalf("name-only reset changed enablement = %#v, %v", after, err)
	}
}

type metadataReadName struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	AdapterName  string          `json:"adapter_name"`
	NameOverride json.RawMessage `json:"name_override"`
}

func assertMetadataReads(t *testing.T, fixture entityEventAPIFixture, deviceID devices.DeviceID, reset bool) {
	t.Helper()
	get := func(path string, target any) {
		t.Helper()
		response := metadataRequest(fixture.router, http.MethodGet, path, "")
		if err := json.Unmarshal(response.Body.Bytes(), target); err != nil || response.Code != http.StatusOK {
			t.Fatalf("GET %s = %d: %s, %v", path, response.Code, response.Body, err)
		}
	}
	check := func(source string, items []metadataReadName, id, adapter string) {
		t.Helper()
		name, override := "Kitchen  ceiling", `"Kitchen  ceiling"`
		if reset && id != string(fixture.buttons) {
			name, override = adapter, "null"
		}
		for _, item := range items {
			if item.ID != id {
				continue
			}
			if item.Name != name || item.AdapterName != adapter || string(item.NameOverride) != override {
				t.Fatalf("%s %s: name=%q adapter=%q override=%s",
					source, id, item.Name, item.AdapterName, item.NameOverride)
			}
			return
		}
		t.Fatalf("%s missing %s", source, id)
	}
	var device struct {
		metadataReadName

		Entities []metadataReadName `json:"entities"`
	}
	var deviceList, entityList struct {
		Items []metadataReadName `json:"items"`
	}
	get("/v1/devices/"+string(deviceID), &device)
	get("/v1/devices", &deviceList)
	get("/v1/entities", &entityList)
	check("Device detail", []metadataReadName{device.metadataReadName}, string(deviceID), "Office buttons")
	check("Device list", deviceList.Items, string(deviceID), "Office buttons")
	for _, entity := range []struct{ id, adapter string }{
		{string(fixture.power), "Power"}, {string(fixture.buttons), "Buttons"},
	} {
		var detail metadataReadName
		get("/v1/entities/"+entity.id, &detail)
		check("Entity detail", []metadataReadName{detail}, entity.id, entity.adapter)
		check("Entity list", entityList.Items, entity.id, entity.adapter)
		check("Device Entities", device.Entities, entity.id, entity.adapter)
	}
}
