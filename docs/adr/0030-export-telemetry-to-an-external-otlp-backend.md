# Export telemetry to an external OTLP backend

Every Hearth executable exports OpenTelemetry traces, logs, and metrics over
OTLP/HTTP to an external backend, ClickStack in the household deployment. Hearth does not
store, index, or serve telemetry itself. The standard `OTEL_*` environment
variables are the only configuration: telemetry is on when an OTLP endpoint is
set and off otherwise, with no runtime toggle. Exported logs are the stderr
records at the configured level, carrying their trace context. Coding agents
query telemetry through the backend's own MCP endpoint, not through Hearth's
`/mcp` catalog.

Considered alternatives:

- An in-process span buffer queried through Core's HTTP API would need no new
  service, but it would add telemetry storage, a query API, and agent tooling to
  a home-automation product, and data would vanish on restart.
- Jaeger stores traces only. ClickStack keeps traces and logs in one store, so
  a slow span and the log lines written inside it are one query apart.
- Having the backend's collector scrape container logs would need no code, but
  only on hosts that expose Docker logs, and it would correlate logs with spans
  by parsing text fields.
- A runtime on/off API would add a control endpoint and state that a restart
  discards. Setting or unsetting one environment variable covers the need.
- Per-executable YAML keys would mean editing 13 configuration schemas. One set
  of standard variables configures every service and every OpenTelemetry tool.

**Consequences:** Request/reply hops (Commands, Functions, Notifications) stay
inside one trace, while JetStream consumers start a new trace linked to the
producer, so each unit of work stays short. Spans and exported logs follow the
[logging safety rules](../guides/logging.md#shared-conventions): canonical IDs,
fixed codes, and counts only. Operating the backend, its retention, its
ingestion key, and its access control is a deployment concern. See the
[telemetry guide](../guides/telemetry.md).