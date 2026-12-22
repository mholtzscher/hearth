package httpapi //nolint:testpackage // Exercise the independent HTTP ingress and schema boundary.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"
)

func TestHTTPDefinitionWriteSize(t *testing.T) {
	t.Parallel()
	router := echo.New()
	api := humaecho.New(router, huma.DefaultConfig("Values", "test"))
	service := &valueContractService{}
	Register(api, service, nil)
	const limit = 131_072
	const base = `{"name":"Values","enabled":true,"triggers":[],"steps":[{"id":"wait","kind":"delay","duration_ms":1}]}`
	for _, method := range []string{http.MethodPost, http.MethodPut} {
		for _, size := range []int{limit, limit + 1} {
			body := base[:1] + strings.Repeat(" ", size-len(base)) + base[1:]
			path, want := "/automations", http.StatusCreated
			if method == http.MethodPut {
				path += "/aut_01980000-0000-7000-8000-000000000001"
				body = `{"expected_revision":1,"definition":` + body + `}`
				want = http.StatusOK
			}
			if size > limit {
				want = http.StatusBadRequest
			}
			request := httptest.NewRequest(method, path, strings.NewReader(body))
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			if response.Code != want {
				t.Fatalf("%s size %d: status %d, want %d: %s", method, size, response.Code, want, response.Body)
			}
		}
	}
	if service.writes != 2 {
		t.Fatalf("writes = %d, want two at the limit", service.writes)
	}
}
