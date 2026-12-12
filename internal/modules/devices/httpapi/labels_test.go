package httpapi //nolint:testpackage // Tests exercise package-private transport mappings and fixtures.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

const (
	apiAreaID = devices.LabelID("lbl_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	apiTagID  = devices.LabelID("lbl_01890f47-7a6b-7c4d-8e9f-0123456789ac")
)

func apiLabel(id devices.LabelID, name string, kind devices.LabelKind) devices.Label {
	at := time.Date(2026, 9, 1, 8, 0, 0, 0, time.UTC)
	return devices.Label{ID: id, Name: name, Kind: kind, CreatedAt: at, UpdatedAt: at.Add(time.Hour)}
}

func labelRequest(handler http.Handler, method, path, body, contentType string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestListLabelsReturnsCatalog(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(t, &stubDevices{listLabels: func(context.Context) ([]devices.Label, error) {
		return []devices.Label{apiLabel(apiAreaID, "Kitchen", devices.LabelKindArea)}, nil
	}})
	response := performRequest(router, "/v1/labels")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}
	var body LabelCollectionBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	want := LabelBody{
		ID: string(apiAreaID), Name: "Kitchen", Kind: "area",
		CreatedAt: "2026-09-01T08:00:00Z", UpdatedAt: "2026-09-01T09:00:00Z",
	}
	if len(body.Items) != 1 || body.Items[0] != want {
		t.Fatalf("items = %#v", body.Items)
	}
}

func TestListLabelsEmptyCatalogIsAnArray(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(t, &stubDevices{listLabels: func(context.Context) ([]devices.Label, error) {
		return nil, nil
	}})
	response := performRequest(router, "/v1/labels")
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &raw); err != nil || string(raw["items"]) != "[]" {
		t.Fatalf("body = %s, %v", response.Body.String(), err)
	}
}

func TestCreateLabel(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name       string
		body       string
		err        error
		status     int
		code       string
		detail     string
		wantParams *devices.CreateLabelParams
	}{
		{
			name: "created", body: `{"name":"Kitchen","kind":"area"}`, status: http.StatusCreated,
			wantParams: &devices.CreateLabelParams{Name: "Kitchen", Kind: devices.LabelKindArea},
		},
		{name: "invalid", body: `{"name":" ","kind":"tag"}`, err: devices.ErrInvalidLabel, status: http.StatusBadRequest},
		{
			name: "name conflict", body: `{"name":"Kitchen","kind":"tag"}`, err: devices.ErrLabelNameConflict,
			status: http.StatusConflict, code: "label_name_conflict", detail: "a label with this name already exists",
		},
		{
			name: "limit", body: `{"name":"Kitchen","kind":"tag"}`, err: devices.ErrLabelLimitReached,
			status: http.StatusConflict, code: "label_limit_reached", detail: "the household label limit has been reached",
		},
		{name: "unknown kind", body: `{"name":"Kitchen","kind":"floor"}`, status: http.StatusUnprocessableEntity},
		{name: "missing kind", body: `{"name":"Kitchen"}`, status: http.StatusUnprocessableEntity},
		{name: "extra field", body: `{"name":"Kitchen","kind":"tag","x":1}`, status: http.StatusUnprocessableEntity},
		{name: "internal", body: `{"name":"Kitchen","kind":"tag"}`, err: errors.New("db"), status: http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var got *devices.CreateLabelParams
			router, api := testAPI(t, &stubDevices{createLabel: func(
				_ context.Context, params devices.CreateLabelParams,
			) (devices.Label, error) {
				got = &params
				return apiLabel(apiAreaID, params.Name, params.Kind), test.err
			}})
			response := labelRequest(router, http.MethodPost, "/v1/labels", test.body, "application/json")
			if response.Code != test.status {
				t.Fatalf("status = %d: %s", response.Code, response.Body.String())
			}
			if test.wantParams != nil && (got == nil || *got != *test.wantParams) {
				t.Fatalf("params = %#v", got)
			}
			switch test.status {
			case http.StatusCreated:
				var body LabelBody
				if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.ID != string(apiAreaID) ||
					body.Kind != "area" || body.Name != "Kitchen" {
					t.Fatalf("body = %s, %v", response.Body.String(), err)
				}
			case http.StatusConflict:
				assertLabelProblem(t, api, response, "/v1/labels", http.MethodPost, test.detail, test.code)
			}
		})
	}
}

func assertLabelProblem(
	t *testing.T, api huma.API, response *httptest.ResponseRecorder, path, method, detail, code string,
) {
	t.Helper()
	status := http.StatusBadRequest
	want := map[string]any{"detail": detail}
	if code != "" {
		status = http.StatusConflict
		want["type"] = "about:blank"
		want["code"] = code
	} else {
		want["$schema"] = "https://example.com/schemas/ErrorModel.json"
	}
	want["status"] = float64(status)
	want["title"] = http.StatusText(status)
	var got map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if response.Code != status || response.Header().Get("Content-Type") != "application/problem+json" ||
		!reflect.DeepEqual(got, want) {
		t.Fatalf("%s %s = %d %v %s, want %v", method, path, response.Code, response.Header(), response.Body, want)
	}
	if err := deviceErrorSchema(t, api, path, method, status).Validate(got); err != nil {
		t.Fatal(err)
	}
}

func TestUpdateLabel(t *testing.T) {
	t.Parallel()
	path := "/v1/labels/" + string(apiAreaID)
	for _, test := range []struct {
		name        string
		path        string
		body        string
		contentType string
		err         error
		status      int
		renamed     string
	}{
		{name: "rename", path: path, body: `{"name":"Pantry"}`, status: http.StatusOK, renamed: "Pantry"},
		{name: "empty reads", path: path, body: `{}`, status: http.StatusOK},
		{name: "invalid name", path: path, body: `{"name":" "}`, err: devices.ErrInvalidLabel, status: http.StatusBadRequest},
		{name: "not found", path: path, body: `{"name":"Pantry"}`, err: devices.ErrLabelNotFound, status: http.StatusNotFound},
		{
			name: "conflict", path: path, body: `{"name":"Pantry"}`, err: devices.ErrLabelNameConflict,
			status: http.StatusConflict, renamed: "Pantry",
		},
		{name: "bad id", path: "/v1/labels/bad", body: `{"name":"Pantry"}`, status: http.StatusBadRequest},
		{name: "null name", path: path, body: `{"name":null}`, status: http.StatusUnprocessableEntity},
		{name: "kind rejected", path: path, body: `{"kind":"tag"}`, status: http.StatusUnprocessableEntity},
		{name: "unknown rejected", path: path, body: `{"name":"x","x":1}`, status: http.StatusUnprocessableEntity},
		{name: "not object", path: path, body: `null`, status: http.StatusUnprocessableEntity},
		{name: "media type", path: path, body: `{"name":"x"}`, contentType: "application/json", status: http.StatusUnsupportedMediaType},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var renamed *string
			router, api := testAPI(t, &stubDevices{
				renameLabel: func(_ context.Context, id devices.LabelID, name string) (devices.Label, error) {
					if id != apiAreaID || test.body == "{}" {
						t.Fatalf("unexpected RenameLabel(%q, %q)", id, name)
					}
					renamed = &name
					return apiLabel(id, name, devices.LabelKindArea), test.err
				},
				listLabels: func(context.Context) ([]devices.Label, error) {
					return []devices.Label{apiLabel(apiAreaID, "Kitchen", devices.LabelKindArea)}, nil
				},
			})
			contentType := test.contentType
			if contentType == "" {
				contentType = mergePatchContentType
			}
			response := labelRequest(router, http.MethodPatch, test.path, test.body, contentType)
			if response.Code != test.status {
				t.Fatalf("status = %d: %s", response.Code, response.Body.String())
			}
			if test.renamed != "" && (renamed == nil || *renamed != test.renamed) {
				t.Fatalf("expected RenameLabel with %q", test.renamed)
			}
			assertUpdatedLabel(t, api, response, test.renamed)
		})
	}
}

func assertUpdatedLabel(t *testing.T, api huma.API, response *httptest.ResponseRecorder, wantName string) {
	t.Helper()
	switch response.Code {
	case http.StatusOK:
		if wantName == "" {
			wantName = "Kitchen"
		}
		var body LabelBody
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || body.ID != string(apiAreaID) ||
			body.Name != wantName || body.Kind != "area" {
			t.Fatalf("body = %s, %v", response.Body.String(), err)
		}
	case http.StatusConflict:
		assertLabelProblem(t, api, response, "/v1/labels/{label_id}", http.MethodPatch,
			"a label with this name already exists", "label_name_conflict")
	}
}

func TestUpdateLabelEmptyPatchOfUnknownLabelIsNotFound(t *testing.T) {
	t.Parallel()
	for _, catalog := range [][]devices.Label{nil, {apiLabel(apiTagID, "Lights", devices.LabelKindTag)}} {
		router, _ := testAPI(t, &stubDevices{listLabels: func(context.Context) ([]devices.Label, error) {
			return catalog, nil
		}})
		response := labelRequest(router, http.MethodPatch, "/v1/labels/"+string(apiAreaID), `{}`, mergePatchContentType)
		if response.Code != http.StatusNotFound {
			t.Fatalf("catalog %v: status = %d: %s", catalog, response.Code, response.Body.String())
		}
	}
}

func TestDeleteLabel(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		path   string
		err    error
		status int
	}{
		{name: "deleted", path: "/v1/labels/" + string(apiAreaID), status: http.StatusNoContent},
		{name: "not found", path: "/v1/labels/" + string(apiAreaID), err: devices.ErrLabelNotFound, status: http.StatusNotFound},
		{name: "bad id", path: "/v1/labels/bad", status: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var deleted []devices.LabelID
			router, _ := testAPI(t, &stubDevices{deleteLabel: func(_ context.Context, id devices.LabelID) error {
				deleted = append(deleted, id)
				return test.err
			}})
			response := labelRequest(router, http.MethodDelete, test.path, "", "")
			var want []devices.LabelID
			if test.status != http.StatusBadRequest {
				want = []devices.LabelID{apiAreaID}
			}
			if !reflect.DeepEqual(deleted, want) {
				t.Fatalf("deleted = %v, want %v", deleted, want)
			}
			if response.Code != test.status || (test.status == http.StatusNoContent && response.Body.Len() != 0) {
				t.Fatalf("status = %d: %s", response.Code, response.Body.String())
			}
		})
	}
}

func TestPatchEntityLabelFieldsAreWritesWithOmittedVersusNull(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		body     string
		wantArea *devices.AreaEdit
		wantTags *devices.TagEdit
	}{
		{name: "area set", body: `{"area_id":"` + string(apiAreaID) + `"}`, wantArea: &devices.AreaEdit{AreaID: new(apiAreaID)}},
		{name: "area null", body: `{"area_id":null}`, wantArea: &devices.AreaEdit{}},
		{name: "tags", body: `{"tag_ids":["` + string(apiTagID) + `"]}`, wantTags: &devices.TagEdit{TagIDs: []devices.LabelID{apiTagID}}},
		{name: "tags clear", body: `{"tag_ids":[]}`, wantTags: &devices.TagEdit{TagIDs: []devices.LabelID{}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			var got devices.EntityPatch
			router, _ := testAPI(t, &stubDevices{patchEntity: func(
				_ context.Context, _ devices.EntityID, patch devices.EntityPatch,
			) (devices.EntityWithState, error) {
				got = patch
				return apiEntityWithState(nil), nil
			}})
			response := patchEntityRequest(router, string(apiEntityID), test.body)
			if response.Code != http.StatusOK {
				t.Fatalf("status = %d: %s", response.Code, response.Body.String())
			}
			if got.Enabled != nil || got.NameEdit != nil || !equalAreaEdit(got.AreaEdit, test.wantArea) ||
				!equalTagEdit(got.TagEdit, test.wantTags) {
				t.Fatalf("patch = %#v", got)
			}
		})
	}
}

func TestPatchDeviceLabelFieldsAreWrites(t *testing.T) {
	t.Parallel()
	var got devices.DevicePatch
	router, _ := testAPI(t, &stubDevices{patchDevice: func(
		_ context.Context, _ devices.DeviceID, patch devices.DevicePatch,
	) (devices.Device, error) {
		got = patch
		return devices.Device{ID: apiDeviceID, Labels: devices.DeviceLabels{
			Area: &devices.LabelRef{ID: apiAreaID, Name: "Kitchen"},
			Tags: []devices.LabelRef{{ID: apiTagID, Name: "Lights"}},
		}}, nil
	}})
	response := metadataRequest(router, http.MethodPatch, "/v1/devices/"+string(apiDeviceID),
		`{"area_id":null,"tag_ids":["`+string(apiTagID)+`"]}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}
	if got.NameEdit != nil || !equalAreaEdit(got.AreaEdit, &devices.AreaEdit{}) ||
		!equalTagEdit(got.TagEdit, &devices.TagEdit{TagIDs: []devices.LabelID{apiTagID}}) {
		t.Fatalf("patch = %#v", got)
	}
	var body DeviceBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Area == nil || body.Area.Name != "Kitchen" || len(body.Tags) != 1 || body.Tags[0].Name != "Lights" {
		t.Fatalf("body = %s", response.Body.String())
	}
}

func TestPatchLabelFieldValidation(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(t, &stubDevices{})
	for _, path := range []string{"/v1/entities/" + string(apiEntityID), "/v1/devices/" + string(apiDeviceID)} {
		for _, test := range []struct {
			body   string
			status int
		}{
			{`{"tag_ids":null}`, http.StatusUnprocessableEntity},
			{`{"tag_ids":"lbl"}`, http.StatusUnprocessableEntity},
			{`{"area_id":5}`, http.StatusUnprocessableEntity},
			{`{"area_id":"bad"}`, http.StatusBadRequest},
			{`{"tag_ids":["bad"]}`, http.StatusBadRequest},
		} {
			if response := metadataRequest(router, http.MethodPatch, path, test.body); response.Code != test.status {
				t.Fatalf("%s %s = %d: %s", path, test.body, response.Code, response.Body.String())
			}
		}
	}
}

func TestPatchUnknownOrWrongKindLabelIsBadRequest(t *testing.T) {
	t.Parallel()
	router, api := testAPI(t, &stubDevices{
		patchEntity: func(context.Context, devices.EntityID, devices.EntityPatch) (devices.EntityWithState, error) {
			return devices.EntityWithState{}, errors.Join(devices.ErrInvalidMetadataPatch, devices.ErrLabelNotFound)
		},
		patchDevice: func(context.Context, devices.DeviceID, devices.DevicePatch) (devices.Device, error) {
			return devices.Device{}, devices.ErrInvalidMetadataPatch
		},
	})
	body := `{"area_id":"` + string(apiAreaID) + `"}`
	for _, test := range []struct{ path, schemaPath string }{
		{"/v1/entities/" + string(apiEntityID), "/v1/entities/{entity_id}"},
		{"/v1/devices/" + string(apiDeviceID), "/v1/devices/{device_id}"},
	} {
		response := metadataRequest(router, http.MethodPatch, test.path, body)
		assertLabelProblem(t, api, response, test.schemaPath, http.MethodPatch, "invalid metadata patch", "")
	}
}

func TestReadModelsPublishLabels(t *testing.T) {
	t.Parallel()
	view := apiEntityWithState(nil)
	view.Labels = devices.EntityLabels{
		Area: &devices.EffectiveArea{
			Label:  devices.LabelRef{ID: apiAreaID, Name: "Kitchen"},
			Source: devices.AreaSourceDevice,
		},
		Tags: []devices.LabelRef{{ID: apiTagID, Name: "Lights"}},
	}
	router, _ := testAPI(
		t,
		&stubDevices{getEntity: func(context.Context, devices.EntityID) (devices.EntityWithState, error) {
			return view, nil
		}},
	)
	response := performRequest(router, "/v1/entities/"+string(apiEntityID))
	var body PairedEntityBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Area == nil || body.Area.Source != "device" || body.Area.ID != string(apiAreaID) ||
		len(body.Tags) != 1 || body.Tags[0].ID != string(apiTagID) {
		t.Fatalf("body = %s", response.Body.String())
	}
}

func TestReadModelsWithoutLabelsPublishNullAreaAndEmptyTags(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(
		t,
		&stubDevices{getEntity: func(context.Context, devices.EntityID) (devices.EntityWithState, error) {
			return apiEntityWithState(nil), nil
		}},
	)
	response := performRequest(router, "/v1/entities/"+string(apiEntityID))
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &raw); err != nil ||
		string(raw["area"]) != "null" || string(raw["tags"]) != "[]" {
		t.Fatalf("body = %s, %v", response.Body.String(), err)
	}
}

func TestListEntitiesSelectorQuery(t *testing.T) {
	t.Parallel()
	var got devices.ListEntitiesParams
	router, _ := testAPI(t, &stubDevices{listEntities: func(
		_ context.Context, params devices.ListEntitiesParams,
	) (devices.Page[devices.EntityWithState], error) {
		got = params
		return devices.Page[devices.EntityWithState]{}, nil
	}})
	response := performRequest(
		router,
		"/v1/entities?label_id="+string(apiAreaID)+","+string(apiTagID)+"&type=hearth.power/v1",
	)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", response.Code, response.Body.String())
	}
	if len(got.Selector.Labels) != 2 || got.Selector.Labels[0] != apiAreaID || got.Selector.Labels[1] != apiTagID ||
		len(got.Selector.Types) != 1 || got.Selector.Types[0] != devices.EntityTypePowerV1 {
		t.Fatalf("selector = %#v", got.Selector)
	}
}

func TestListEntitiesSelectorErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, query, detail string
		err                 error
	}{
		{"malformed label id", "?label_id=bad", "label_id must be a canonical Hearth Label ID", nil},
		{"unknown label", "?label_id=" + string(apiAreaID), "label_id names an unknown Label", devices.ErrLabelNotFound},
		{"invalid selector", "?type=nonsense", "invalid label_id or type filter", devices.ErrInvalidEntitySelector},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubDevices{}
			if test.err != nil {
				stub.listEntities = func(context.Context, devices.ListEntitiesParams) (devices.Page[devices.EntityWithState], error) {
					return devices.Page[devices.EntityWithState]{}, test.err
				}
			}
			router, api := testAPI(t, stub)
			response := performRequest(router, "/v1/entities"+test.query)
			assertLabelProblem(t, api, response, "/v1/entities", http.MethodGet, test.detail, "")
		})
	}
}

func TestListEntitiesCursorIsScopedToSelector(t *testing.T) {
	t.Parallel()
	const lastID = devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ac")
	const nextID = devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ad")
	var after *devices.EntityID
	router, _ := testAPI(t, &stubDevices{listEntities: func(
		_ context.Context, params devices.ListEntitiesParams,
	) (devices.Page[devices.EntityWithState], error) {
		after = params.AfterID
		if after != nil {
			next := apiEntityWithState(nil)
			next.Entity.ID = nextID
			return devices.Page[devices.EntityWithState]{Items: []devices.EntityWithState{next}}, nil
		}
		last := apiEntityWithState(nil)
		last.Entity.ID = lastID
		return devices.Page[devices.EntityWithState]{
			Items: []devices.EntityWithState{apiEntityWithState(nil), last}, HasMore: true,
		}, nil
	}})
	path := "/v1/entities?limit=2&label_id=" + string(apiAreaID)
	first := performRequest(router, path)
	var page EntityCollectionBody
	if err := json.Unmarshal(first.Body.Bytes(), &page); err != nil || first.Code != http.StatusOK ||
		page.NextCursor == nil {
		t.Fatalf("first page = %s, %v", first.Body.String(), err)
	}
	same := performRequest(router, path+"&cursor="+*page.NextCursor)
	if after == nil || *after != lastID {
		t.Fatalf("expected continuation after %s, got %v", lastID, after)
	}
	if items := assertTerminalEntityPage(t, same); len(items) != 1 || items[0].ID != string(nextID) {
		t.Fatalf("continuation = %s", same.Body)
	}
	for _, query := range []string{
		"&cursor=", "&label_id=" + string(apiTagID) + "&cursor=",
		"&label_id=" + string(apiAreaID) + "&type=hearth.power/v1&cursor=",
	} {
		if response := performRequest(
			router,
			"/v1/entities?limit=2"+query+*page.NextCursor,
		); response.Code != http.StatusBadRequest {
			t.Fatalf("%s = %d: %s", query, response.Code, response.Body.String())
		}
	}
}

func assertTerminalEntityPage(t *testing.T, response *httptest.ResponseRecorder) []EntityBody {
	t.Helper()
	var page struct {
		Items      []EntityBody    `json:"items"`
		NextCursor json.RawMessage `json:"next_cursor"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil || response.Code != http.StatusOK ||
		page.Items == nil || page.NextCursor != nil {
		t.Fatalf("terminal page = %d: %s, %v", response.Code, response.Body.String(), err)
	}
	return page.Items
}

func equalAreaEdit(a, b *devices.AreaEdit) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.AreaID == nil || b.AreaID == nil {
		return a.AreaID == b.AreaID
	}
	return *a.AreaID == *b.AreaID
}

func equalTagEdit(a, b *devices.TagEdit) bool {
	if a == nil || b == nil {
		return a == b
	}
	if len(a.TagIDs) != len(b.TagIDs) || (a.TagIDs == nil) != (b.TagIDs == nil) {
		return false
	}
	for index := range a.TagIDs {
		if a.TagIDs[index] != b.TagIDs[index] {
			return false
		}
	}
	return true
}
