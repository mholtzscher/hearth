//go:build integration

package httpapi //nolint:testpackage // Public registrations are exercised with shared transport fixtures.

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

func TestRetireAdapterRouteOverRealHTTP(t *testing.T) {
	t.Parallel()
	retiredAt := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	stub := &stubAdapters{retireAdapter: func(_ context.Context, adapterID string) (time.Time, error) {
		switch adapterID {
		case "online":
			return time.Time{}, adapters.ErrAdapterActive
		case "missing":
			return time.Time{}, adapters.ErrAdapterNotFound
		default:
			return retiredAt, nil
		}
	}}
	router, _ := testAPI(t, stub)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)

	for _, test := range []struct {
		adapterID   string
		status      int
		contentType string
		code        string
	}{
		{"bridge", http.StatusNoContent, "", ""},
		{"online", http.StatusConflict, "application/problem+json", "adapter_online"},
		{"missing", http.StatusNotFound, "application/problem+json", ""},
		{"Bad.Adapter", http.StatusBadRequest, "application/problem+json", ""},
	} {
		response, body := retireOverHTTP(t, server, test.adapterID)
		if response.StatusCode != test.status || response.Header.Get("Content-Type") != test.contentType {
			t.Fatalf("%s status = %d, content type = %q, body = %s",
				test.adapterID, response.StatusCode, response.Header.Get("Content-Type"), body)
		}
		if test.status == http.StatusNoContent {
			if len(body) != 0 {
				t.Fatalf("%s 204 body = %q", test.adapterID, body)
			}
			continue
		}
		if test.status == http.StatusConflict {
			assertNoSchemaLink(t, response, body)
		}
		var problem struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(body, &problem); err != nil || problem.Code != test.code {
			t.Fatalf("%s problem = %s, want code %q", test.adapterID, body, test.code)
		}
	}
}

func retireOverHTTP(t *testing.T, server *httptest.Server, adapterID string) (*http.Response, []byte) {
	t.Helper()
	request, err := http.NewRequestWithContext(
		t.Context(), http.MethodDelete, server.URL+"/v1/adapters/"+adapterID, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, readErr := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if readErr != nil {
		t.Fatal(readErr)
	}
	return response, body
}

// assertNoSchemaLink checks that the coded 409 stays a plain problem document,
// without the $schema property or Link header Huma's schema-link transformer adds.
func assertNoSchemaLink(t *testing.T, response *http.Response, body []byte) {
	t.Helper()
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatalf("problem body = %s: %v", body, err)
	}
	if _, hasSchema := fields["$schema"]; hasSchema || response.Header.Get("Link") != "" {
		t.Fatalf("409 carries schema link: header %q, body %s", response.Header.Get("Link"), body)
	}
}
