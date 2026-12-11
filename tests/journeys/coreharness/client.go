//go:build integration || e2e

package coreharness

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// FunctionNetworkRequest sends one HTTP request to a running Core at address and
// returns the status and body. It sets Content-Type only when body is non-empty,
// so a GET with no body stays a plain read.
func FunctionNetworkRequest(
	ctx context.Context,
	client *http.Client,
	address, method, path, body string,
) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://"+address+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	return response.StatusCode, raw, err
}

// SuccessfulFunctionCoreRequest sends method to core and fails the test unless
// the response is 200 OK, returning the body.
func SuccessfulFunctionCoreRequest(
	t *testing.T,
	client *http.Client,
	core *Core,
	method, path, body string,
) []byte {
	t.Helper()
	status, raw, err := FunctionNetworkRequest(t.Context(), client, core.Address, method, path, body)
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s %s: %d %s %v", method, path, status, raw, err)
	}
	return raw
}

// DecodeNotification decodes one JSON response body into T, failing the test on
// a malformed payload.
func DecodeNotification[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

// ConnectAutomationFunctionsMCP connects a journey MCP client to core's MCP
// endpoint and registers its close with the test's cleanup.
func ConnectAutomationFunctionsMCP(t *testing.T, core *Core) *mcp.ClientSession {
	t.Helper()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "automation-functions-journey", Version: "1"}, nil).
		Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: "http://" + core.Address + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

// AutomationFunctionsMCP calls one MCP tool with raw JSON arguments and returns
// the server's original JSON text.
func AutomationFunctionsMCP(t *testing.T, client *mcp.ClientSession, name, arguments string) []byte {
	t.Helper()
	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(arguments)})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if result == nil || result.IsError {
		t.Fatalf("%s: %+v", name, result)
	}
	// StructuredContent is decoded by the official client through float64. Text
	// contains the server's original JSON and is the exact-number public contract.
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok && json.Valid([]byte(text.Text)) {
			return []byte(text.Text)
		}
	}
	t.Fatalf("%s returned no JSON text: %+v", name, result)
	return nil
}
