package mcpapi

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

// metaCarrier reads and writes W3C trace-context keys in an MCP _meta map.
type metaCarrier mcp.Meta

func (carrier metaCarrier) Get(key string) string {
	value, _ := carrier[key].(string)
	return value
}

func (carrier metaCarrier) Set(key, value string) { carrier[key] = value }

func (carrier metaCarrier) Keys() []string {
	keys := make([]string, 0, len(carrier))
	for key := range carrier {
		keys = append(keys, key)
	}
	return keys
}

// InjectTraceMeta returns meta, or a new map when meta is nil, carrying the
// traceparent and tracestate of ctx. In-process MCP clients, such as the
// household agent's bridge, use it because their transport carries no HTTP
// headers to propagate the caller's trace.
func InjectTraceMeta(ctx context.Context, meta mcp.Meta) mcp.Meta {
	if !trace.SpanContextFromContext(ctx).IsValid() {
		return meta
	}
	if meta == nil {
		meta = mcp.Meta{}
	}
	propagation.TraceContext{}.Inject(ctx, metaCarrier(meta))
	return meta
}

// traceFromMeta continues the trace carried in a tool call's _meta when ctx
// has none. Calls over HTTP already belong to the request's server span, so
// their _meta never replaces it.
func traceFromMeta(ctx context.Context, meta mcp.Meta) context.Context {
	if meta == nil || trace.SpanContextFromContext(ctx).IsValid() {
		return ctx
	}
	return propagation.TraceContext{}.Extract(ctx, metaCarrier(meta))
}
