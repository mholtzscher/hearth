package httpapi //nolint:testpackage // Tests exercise package-private transport mappings and fixtures.

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

const artworkJPEG = "\xff\xd8\xff\xe0\x00\x10JFIF\x00image"

func artworkRequest(router http.Handler, ifNoneMatch string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/v1/entities/"+string(apiEntityID)+"/artwork?v=3f2a", nil)
	if ifNoneMatch != "" {
		request.Header.Set("If-None-Match", ifNoneMatch)
	}
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	return response
}

func TestGetEntityArtworkServesTheImageWithLockedDownHeaders(t *testing.T) {
	t.Parallel()
	stub := &stubDevices{fetchArtwork: func(_ context.Context, id devices.EntityID) (devices.Artwork, error) {
		if id != apiEntityID {
			t.Errorf("FetchArtwork ID = %q", id)
		}
		return devices.Artwork{ContentType: "image/jpeg", Data: []byte(artworkJPEG), ETag: "0123456789abcdef"}, nil
	}}
	router, openapi := testAPI(t, stub)
	response := artworkRequest(router, "")
	if response.Code != http.StatusOK || response.Body.String() != artworkJPEG {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
	for header, want := range map[string]string{
		"Content-Type":            "image/jpeg",
		"Cache-Control":           "private, max-age=3600",
		"ETag":                    `"0123456789abcdef"`,
		"X-Content-Type-Options":  "nosniff",
		"Content-Security-Policy": "default-src 'none'",
	} {
		if got := response.Header().Get(header); got != want {
			t.Errorf("%s = %q, want %q", header, got, want)
		}
	}
	operation := openapi.OpenAPI().Paths["/v1/entities/{entity_id}/artwork"].Get
	if operation == nil || operation.OperationID != "get-entity-artwork" ||
		operation.Responses["200"].Content["image/webp"] == nil || operation.Responses["304"] == nil ||
		operation.Responses["502"] == nil || operation.Responses["504"] == nil {
		t.Fatalf("GET operation = %#v", operation)
	}
}

func TestGetEntityArtworkRevalidatesWithoutFetching(t *testing.T) {
	t.Parallel()
	stub := &stubDevices{artworkETag: func(context.Context, devices.EntityID) (string, error) {
		return "0123456789abcdef", nil
	}}
	router, _ := testAPI(t, stub)
	for _, header := range []string{`"0123456789abcdef"`, `W/"0123456789abcdef"`, `"stale", "0123456789abcdef"`, `*`} {
		response := artworkRequest(router, header)
		if response.Code != http.StatusNotModified || response.Body.Len() != 0 ||
			response.Header().Get("ETag") != `"0123456789abcdef"` ||
			response.Header().Get("Cache-Control") != "private, max-age=3600" ||
			response.Header().Get("Content-Type") != "" {
			t.Fatalf("If-None-Match %s: status = %d, headers %v, body %q", header, response.Code,
				response.Header(), response.Body.String())
		}
	}
}

func TestGetEntityArtworkWildcardStillNeedsArtwork(t *testing.T) {
	t.Parallel()
	stub := &stubDevices{artworkETag: func(context.Context, devices.EntityID) (string, error) {
		return "", devices.ErrArtworkNotFound
	}}
	router, _ := testAPI(t, stub)
	if response := artworkRequest(router, "*"); response.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 when no artwork exists", response.Code)
	}
}

func TestGetEntityArtworkFetchesWhenTheETagChanged(t *testing.T) {
	t.Parallel()
	stub := &stubDevices{
		artworkETag: func(context.Context, devices.EntityID) (string, error) { return "fedcba9876543210", nil },
		fetchArtwork: func(context.Context, devices.EntityID) (devices.Artwork, error) {
			return devices.Artwork{ContentType: "image/jpeg", Data: []byte(artworkJPEG), ETag: "abcd1234abcd1234"}, nil
		},
	}
	router, _ := testAPI(t, stub)
	for _, header := range []string{`"0123456789abcdef"`, `"stale", *`} {
		response := artworkRequest(router, header)
		if response.Code != http.StatusOK || response.Body.String() != artworkJPEG ||
			response.Header().Get("ETag") != `"abcd1234abcd1234"` {
			t.Fatalf("If-None-Match %s: status = %d, headers %v, body %q", header, response.Code,
				response.Header(), response.Body.String())
		}
	}
}

func TestGetEntityArtworkMapsErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		err    error
		want   int
		detail string
	}{
		{"not found", devices.ErrArtworkNotFound, http.StatusNotFound, "artwork not found"},
		{"unavailable", devices.ErrArtworkUnavailable, http.StatusBadGateway, "artwork unavailable"},
		{"timeout", devices.ErrArtworkTimeout, http.StatusGatewayTimeout, "artwork fetch timed out"},
		{"internal", errors.New("database closed"), http.StatusInternalServerError, "internal error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			const path = "/v1/entities/{entity_id}/artwork"
			router, api := testAPI(t, &stubDevices{
				fetchArtwork: func(context.Context, devices.EntityID) (devices.Artwork, error) { return devices.Artwork{}, tc.err },
			})
			assertReadProblem(t, api, artworkRequest(router, ""), path, tc.want, tc.detail)

			router, api = testAPI(t, &stubDevices{
				artworkETag: func(context.Context, devices.EntityID) (string, error) { return "", tc.err },
			})
			assertReadProblem(t, api, artworkRequest(router, `"0123456789abcdef"`), path, tc.want, tc.detail)
		})
	}
}

func TestGetEntityArtworkRejectsMalformedEntityIDs(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(t, &stubDevices{})
	if response := performRequest(router, "/v1/entities/not-an-id/artwork"); response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", response.Code)
	}
}
