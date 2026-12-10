# Tracing

**Traces show where an operation spent its time across Core, NATS, SQLite, and Adapters.**

Every Hearth executable can export OpenTelemetry traces to an OTLP backend. The
household deployment uses Jaeger v2, and coding agents read traces through
Jaeger's MCP endpoint. Hearth itself stores no traces. For why, see
[ADR 0030](../adr/0030-export-traces-to-an-external-otlp-backend.md).

## Turn tracing on

Tracing is off unless an OTLP endpoint is set. With no endpoint, the executables
install no tracer and behave exactly as before. Set the standard OpenTelemetry
variables in the environment of `hearthd`, the simulator, and each Adapter, then
restart them:

| Variable | Effect |
| --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Base OTLP/HTTP URL, such as `http://jaeger:4318`. Spans go to `/v1/traces` under it. |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | Full traces URL, used as given. Either endpoint variable turns tracing on. |
| `OTEL_SDK_DISABLED=true` | Turns tracing off even when an endpoint is set. |
| `OTEL_SERVICE_NAME` | Overrides `service.name`, which defaults to the binary name, such as `hearthd` or `hearth-adapter-august`. |
| `OTEL_RESOURCE_ATTRIBUTES` | Adds resource attributes, such as `deployment.environment=wanda`. |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | Override sampling. The default records every trace (`parentbased_always_on`). |

Hearth adds no YAML keys or flags for tracing. If the backend is unreachable,
the process keeps running and logs `telemetry.export_failed` only at Debug, so an
empty Jaeger is the visible sign. At exit, buffered spans get five seconds to
flush.

## Run a local Jaeger

In a worktree, run Jaeger next to the simulator stack:

```sh
mise run jaeger-start
mise run simulator-start
```

`jaeger-start` prints the Jaeger UI URL and registers its MCP endpoint as
`hearth-jaeger` in the ignored `.opencode/opencode.json`. Start a new OpenCode
session in the worktree to load it. The simulator daemons export to this Jaeger
whenever it runs. Its storage is in memory, so traces disappear when it stops.
Stop it with `mise run jaeger-stop`, which also removes the MCP entry.

## Inspect traces

Open the Jaeger UI, or use the MCP tools: `search_traces`, `get_trace_topology`,
`get_critical_path`, and `get_span_details`. The
[`inspect-hearth-traces` skill](../../.agents/skills/inspect-hearth-traces/SKILL.md)
walks an agent from a slow operation to the span that caused it.

While a span is recording, every log record emitted inside it carries `trace_id`
and `span_id`. Search Jaeger for that trace ID to go from an `ERROR` line to its
trace.

## How traces are shaped

A request that expects a reply stays in one trace: an HTTP Command request
contains Core's dispatch, the Adapter's handler, and the SQLite statements of
both. A JetStream hop starts a new trace with a span link back to the
producer. The Observation an Adapter publishes for a Command therefore appears
in the Command's trace as `adapter.observation.publish`, while Core's
`devices.observation.ingest` is the root of a separate, linked trace. Automation
Runs started by a Device Fact appear under `automations.device_fact.consume`.

| Process | Span name | Covers |
| --- | --- | --- |
| Core | `<METHOD> <route>`, such as `POST /v1/entities/:entity_id/commands` | One HTTP request. Records the method, route template, and status. |
| Core | `sqlite <QueryName>` | One sqlc statement, named by its query. Other SQL uses the `database/sql` method, such as `sqlite sql.tx.commit`. |
| Core | `devices.execute_command` | Command validation, persistence, and the caller's wait. |
| Core | `nats.command.request`, `nats.function.request`, `nats.notification.request` | Core waiting for an Adapter's reply. |
| Core | `nats.<kind>.handle`, such as `nats.registration.handle` | Core serving an Adapter's request. |
| Core | `devices.observation.ingest`, `devices.entity_event.ingest`, `devices.adapter_health.ingest` | One JetStream message, as a linked root. |
| Core | `automations.device_fact.consume` | One Device Fact admission, as a linked root. |
| Core | `automations.run`, `automations.step` | One Run and each of its Steps. |
| Core | `agent.turn`, `agent.model.generate`, `agent.tool` | One Agent turn, each provider call, and each bridged MCP tool call. |
| Adapter | `adapter.command.handle`, `adapter.function.handle`, `adapter.notification.handle` | The Adapter handling one request from Core. |
| Adapter | `adapter.observation.publish`, `adapter.entity_event.publish` | One JetStream publish, including retries. |
| Adapter | `adapter.<kind>.request`, such as `adapter.claim.request` | The Adapter waiting for Core. |
| Adapter | `HTTP <METHOD>` | One upstream HTTP call. Records the method, host, and status. |

Some work is not traced, to keep traces useful:

- Lease heartbeats, which repeat every lease interval.
- SQLite statements outside a trace, such as outbox relay and scheduler polls.
- Outbox relays, schedulers, history pruning, and starter-question passes.
- Upstream calls inside MQTT (Zigbee2MQTT, Ecowitt), Z-Wave JS, ESPHome, and
  HomeKit. These Adapters show only their SDK spans.

## Span safety

Spans follow the [logging rules](logging.md#shared-conventions). Attributes
carry canonical IDs, fixed codes, counts, route templates, query names, and
hosts. They never carry SQL text or arguments, State, Command parameters, full
NATS subjects, URL paths or queries, headers, message content, or error text. A
failed span records a fixed `error_code` as its status. Jaeger's UI and MCP
endpoint have no authentication, so keep them on the trusted network, as with
Core's HTTP API.

To add a span:

- Use the `natswire` helpers (`StartClientSpan`, `StartServerSpan`,
  `StartProducerSpan`, `StartConsumerSpan`, `EndSpan`) at NATS boundaries, so
  trace headers and linking stay consistent.
- Name it with a fixed dotted literal owned by the module, never a subject or ID.
- Get the tracer from `otel.Tracer("<import path>")`. Never hold a provider:
  `telemetry.Start` installs the global one.
- Wrap new upstream HTTP clients with `telemetry.HTTPTransport`. Add
  `telemetry.WithPropagation()` only for requests to Hearth's own services.
- Test span shape with `go.opentelemetry.io/otel/sdk/trace/tracetest`, as in
  `internal/app/hearthd/tracing_integration_test.go`.