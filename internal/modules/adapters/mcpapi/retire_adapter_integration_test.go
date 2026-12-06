//go:build integration

package mcpapi //nolint:testpackage // MCP request mapping is owned by this transport.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

func TestRetireAdapterToolTranslatesToServiceCall(t *testing.T) {
	t.Parallel()
	var requested []string
	retiredAt := time.Date(2026, 12, 5, 9, 30, 0, 0, time.FixedZone("offset", 3600))
	session := mcpSession(t, &stubAdapters{retireAdapter: func(_ context.Context, adapterID string) (time.Time, error) {
		requested = append(requested, adapterID)
		return retiredAt, nil
	}})
	var receipt RetireAdapterReceipt
	mcpBody(t, mcpCallTool(t, session, "retire_adapter", map[string]any{"adapter_id": "homekit-pilot"}), &receipt)
	if len(requested) != 1 || requested[0] != "homekit-pilot" {
		t.Fatalf("service calls = %v", requested)
	}
	want := RetireAdapterReceipt{AdapterID: "homekit-pilot", RetiredAt: "2026-12-05T08:30:00Z", Retired: true}
	if receipt != want {
		t.Fatalf("receipt = %+v, want %+v", receipt, want)
	}
}

func TestRetireAdapterReceiptKeepsOriginalRetiredAt(t *testing.T) {
	t.Parallel()
	original := time.Date(2026, 12, 1, 9, 0, 0, 5, time.UTC)
	session := mcpSession(t, &stubAdapters{retireAdapter: func(context.Context, string) (time.Time, error) {
		// The service returns the stored time when the Adapter is already retired.
		return original, nil
	}})
	for range 2 {
		var receipt RetireAdapterReceipt
		mcpBody(t, mcpCallTool(t, session, "retire_adapter", map[string]any{"adapter_id": "bridge"}), &receipt)
		if receipt.RetiredAt != "2026-12-01T09:00:00.000000005Z" || !receipt.Retired {
			t.Fatalf("receipt = %+v", receipt)
		}
	}
}

func TestRetireAdapterFailuresMapToStableCodes(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		err  error
		code string
	}{
		{adapters.ErrAdapterNotFound, "adapter_not_found"},
		{adapters.ErrAdapterActive, "adapter_online"},
		{&adapters.AdapterActiveError{RetryAfter: time.Now()}, "adapter_online"},
		{adapters.ErrAdapterOwnsDevices, "adapter_owns_devices"},
		{adapters.ErrAdapterFunctionRunning, "adapter_function_running"},
		{errors.New("SENSITIVE-database-path"), "internal_error"},
	} {
		t.Run(test.code, func(t *testing.T) {
			t.Parallel()
			session := mcpSession(t, &stubAdapters{retireAdapter: func(context.Context, string) (time.Time, error) {
				return time.Time{}, fmt.Errorf("SENSITIVE-wrapper: %w", test.err)
			}})
			result := mcpCallTool(t, session, "retire_adapter", map[string]any{"adapter_id": "bridge"})
			if !result.IsError {
				t.Fatalf("result = %+v, want a tool error", result)
			}
			assertToolErrorCode(t, result, test.code)
		})
	}
}

func assertToolErrorCode(t *testing.T, result *mcp.CallToolResult, code string) {
	t.Helper()
	structured, ok := result.StructuredContent.(map[string]any)
	if !ok || structured["failure_code"] != code {
		t.Fatalf("tool error = %#v, want failure_code %q", result.StructuredContent, code)
	}
	for _, content := range result.Content {
		if text, isText := content.(*mcp.TextContent); isText && strings.Contains(text.Text, "SENSITIVE") {
			t.Fatalf("tool error leaks internal text: %s", text.Text)
		}
	}
}

func TestListAdaptersIncludesRetiredWhenRequested(t *testing.T) {
	t.Parallel()
	retiredAt := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	var forwarded []bool
	session := mcpSession(t, &stubAdapters{listAdapters: func(
		_ context.Context,
		params adapters.ListAdaptersParams,
	) (adapters.Page[adapters.AdapterInstance], error) {
		forwarded = append(forwarded, params.IncludeRetired)
		health := adapters.AdapterHealth{Status: "unhealthy", Source: "core"}
		items := []adapters.AdapterInstance{{ID: "active", Health: health}}
		if params.IncludeRetired {
			items = append(items, adapters.AdapterInstance{ID: "retired", Health: health, RetiredAt: &retiredAt})
		}
		return adapters.Page[adapters.AdapterInstance]{Items: items}, nil
	}, getAdapter: func(context.Context, string) (adapters.AdapterInstance, error) {
		return adapters.AdapterInstance{
			ID: "retired", Health: adapters.AdapterHealth{Status: "unhealthy", Source: "core"}, RetiredAt: &retiredAt,
		}, nil
	}})

	var byDefault AdapterPage
	mcpBody(t, mcpCallTool(t, session, "list_adapters", map[string]any{}), &byDefault)
	if len(byDefault.Items) != 1 || byDefault.Items[0].RetiredAt != nil {
		t.Fatalf("default page = %+v", byDefault)
	}
	var included AdapterPage
	mcpBody(t, mcpCallTool(t, session, "list_adapters", map[string]any{"include_retired": true}), &included)
	if len(included.Items) != 2 || included.Items[0].RetiredAt != nil || included.Items[1].RetiredAt == nil ||
		*included.Items[1].RetiredAt != "2026-12-05T09:30:00Z" {
		t.Fatalf("included page = %+v", included)
	}
	if len(forwarded) != 2 || forwarded[0] || !forwarded[1] {
		t.Fatalf("forwarded include_retired = %v, want [false true]", forwarded)
	}
	var detail AdapterDetail
	mcpBody(t, mcpCallTool(t, session, "get_adapter", map[string]any{"adapter_id": "retired"}), &detail)
	if detail.RetiredAt == nil || *detail.RetiredAt != "2026-12-05T09:30:00Z" {
		t.Fatalf("detail = %+v", detail)
	}
}
