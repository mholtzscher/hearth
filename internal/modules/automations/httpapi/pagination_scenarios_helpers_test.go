package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// restJSON reads one Huma route and returns its decoded JSON body, failing
// unless the route answered 200.
//
// Huma adds a $schema link to response bodies; comparisons here omit that link
// while metadata-specific tests assert schema publication separately.
func restJSON(t *testing.T, router http.Handler, path string) any {
	t.Helper()
	response := performJSON(router, http.MethodGet, path, "")
	if response.Code != http.StatusOK {
		t.Fatalf("GET %s status = %d: %s", path, response.Code, response.Body.String())
	}
	var body any
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode GET %s body %s: %v", path, response.Body.String(), err)
	}
	if object, ok := body.(map[string]any); ok {
		delete(object, "$schema")
	}
	return body
}

// canonicalJSON sorts object keys when comparing decoded HTTP bodies.
func canonicalJSON(t *testing.T, value any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal JSON value: %v", err)
	}
	return string(encoded)
}

// assertPageIDs checks both the ordered items and the presence of a usable continuation.
func assertPageIDs(t *testing.T, router http.Handler, path string, want []string, more bool) string {
	t.Helper()
	page := pageObject(t, restJSON(t, router, path))
	if got := pageItemIDs(t, page); !slices.Equal(got, want) {
		t.Fatalf("GET %s IDs = %v, want %v", path, got, want)
	}
	value, present := page["next_cursor"]
	if !more {
		if present {
			t.Fatalf("GET %s next_cursor = %#v, want field omitted", path, value)
		}
		return ""
	}
	cursor, ok := value.(string)
	if !ok || cursor == "" {
		t.Fatalf("GET %s next_cursor = %#v, want nonempty string", path, value)
	}
	return url.QueryEscape(cursor)
}

// pageItemIDs returns one page's item IDs in order.
func pageItemIDs(t *testing.T, body any) []string {
	t.Helper()
	items, ok := pageObject(t, body)["items"].([]any)
	if !ok {
		t.Fatalf("page body = %#v, want an items array", body)
	}
	ids := make([]string, len(items))
	for index, item := range items {
		object, isObject := item.(map[string]any)
		if !isObject {
			t.Fatalf("page item %d = %#v, want a JSON object", index, item)
		}
		id, _ := object["id"].(string)
		if id == "" {
			t.Fatalf("page item %d = %#v, want an id", index, object)
		}
		ids[index] = id
	}
	return ids
}

func pageObject(t *testing.T, body any) map[string]any {
	t.Helper()
	object, ok := body.(map[string]any)
	if !ok {
		t.Fatalf("page body = %#v, want a JSON object", body)
	}
	return object
}
