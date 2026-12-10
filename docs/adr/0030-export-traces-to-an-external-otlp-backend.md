# Export traces to an external OTLP backend

Every Hearth executable exports OpenTelemetry traces over OTLP/HTTP to an
external backend, Jaeger v2 in the household deployment. Hearth does not store,
index, or serve traces itself. The standard `OTEL_*` environment variables are
the only configuration: tracing is on when an OTLP endpoint is set and off
otherwise, with no runtime toggle. Coding agents inspect traces through the
backend's own MCP endpoint, not through Hearth's `/mcp` catalog.

Considered alternatives:

- An in-process span buffer queried through Core's HTTP API would need no new
  service, but it would add trace storage, a query API, and agent tooling to a
  home-automation product, and traces would vanish on restart.
- A runtime on/off API would add a control endpoint and state that a restart
  discards. Setting or unsetting one environment variable covers the need.
- Per-executable YAML keys would mean editing 13 configuration schemas. One set
  of standard variables configures every service and every OpenTelemetry tool.

**Consequences:** Request/reply hops (Commands, Functions, Notifications) stay
inside one trace, while JetStream consumers start a new trace linked to the
producer, so each unit of work stays short. Spans follow the
[logging safety rules](../guides/logging.md#shared-conventions): canonical IDs,
fixed codes, and counts only. Operating the backend, its retention, and its
access control is a deployment concern. See the [tracing guide](../guides/tracing.md).