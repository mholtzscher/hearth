# Telemetry

**Traces locate time in HTTP requests and completed operations. Completion events and counters record outcomes. Gauges show readiness and Adapter health.**

`hearthd` can export OpenTelemetry traces, logs, and metrics over OTLP/HTTP JSON to an external Collector such as ClickStack. Telemetry is off by default and Hearth stores no telemetry in SQLite. For why, see [ADR 0030](../adr/0030-export-telemetry-to-an-external-otlp-backend.md) and [ADR 0031](../adr/0031-keep-retention-in-the-collector-and-outcomes-in-events.md).

## Principles

1. **Spans measure time.** HTTP server spans use route templates, and completion spans cover terminal durable reports. Domain spans carry canonical IDs and counts, never an outcome or failure status. Only an HTTP 5xx response or a failed response write marks its server span Error.
2. **Completion events record outcomes.** Each durable operation reports one Info `*.completed` event from its committed record after the transaction commits. The same hook increments one counter per operation.
3. **Gauges report snapshot state.** Readiness and Adapter health are gauges. Latency comes from spans and outcome rates come from completion counters, so Hearth exports no duplicate request histograms.
4. **The Collector decides retention.** The versioned [Collector configuration](../../deployments/clickstack/otel/custom.config.yaml) exports every received trace without tail sampling. The process sampler only decides whether spans are created.

## Turn telemetry on

Telemetry is configured only by standard `OTEL_*` environment variables. Hearth adds no YAML keys or flags. With no enabled endpoint, no exporter starts and no telemetry is queued or exported.

```text
OTEL_EXPORTER_OTLP_ENDPOINT
OTEL_EXPORTER_OTLP_TRACES_ENDPOINT
OTEL_EXPORTER_OTLP_LOGS_ENDPOINT
OTEL_EXPORTER_OTLP_METRICS_ENDPOINT
OTEL_EXPORTER_OTLP_HEADERS
OTEL_LOGS_EXPORTER
OTEL_METRICS_EXPORTER
OTEL_METRIC_EXPORT_INTERVAL
OTEL_SDK_DISABLED
OTEL_SERVICE_NAME
OTEL_RESOURCE_ATTRIBUTES
OTEL_TRACES_SAMPLER
OTEL_TRACES_SAMPLER_ARG
```

| Setting | Effect |
| --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Base OTLP/HTTP URL such as `http://clickstack:4318`. Traces, logs, and metrics use `/v1/traces`, `/v1/logs`, and `/v1/metrics` beneath its path and query. A nonempty base endpoint turns telemetry on. |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | Full traces URL used as given. A nonempty value also turns telemetry on. |
| `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` | Full logs URL used as given. |
| `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` | Full metrics URL used as given. |
| `OTEL_EXPORTER_OTLP_HEADERS` | Comma-separated `name=value` request headers, such as `authorization=<ingestion key>`. |
| `OTEL_LOGS_EXPORTER=none` | Keeps traces and metrics on and stops log export. |
| `OTEL_METRICS_EXPORTER=none` | Keeps traces and logs on and stops metric export. |
| `OTEL_METRIC_EXPORT_INTERVAL` | Milliseconds between metric exports, from 1 to 9223372036854. The default is 60000. |
| `OTEL_SDK_DISABLED=true` | Turns telemetry off even when an endpoint is set. |
| `OTEL_SERVICE_NAME` | Overrides `service.name`, which defaults to `hearthd`. |
| `OTEL_RESOURCE_ATTRIBUTES` | Adds or overrides resource attributes, such as `deployment.environment=simulator`. |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | Choose trace sampling. The default records every root trace and follows a valid parent's sampling decision. |

Only a nonempty base endpoint or traces endpoint enables telemetry. Setting only a logs or metrics endpoint leaves telemetry off. With only a traces endpoint set, logs and metrics remain enabled and default to `http://localhost:4318/v1/logs` and `http://localhost:4318/v1/metrics` unless their exporters are set to `none`. `OTEL_SDK_DISABLED` accepts trimmed case-insensitive `true` and skips the remaining telemetry configuration when it disables telemetry.

An enabled base endpoint must be an `http://` or `https://` URL with a host or IP address and an optional port from 1 to 65535. It cannot contain user information, a fragment, a backslash, control characters, or a malformed percent escape. The endpoint is limited to 8192 bytes. Explicit signal endpoints must pass the same validation. An invalid enabled setting fails configuration instead of partially enabling export. The optional `content-type` and transport headers are managed by the exporter and cannot be overridden.

Header values are percent-decoded without treating `+` as a space. Duplicate header names are case-insensitive and the last value wins. The header list allows at most 32 headers, 128 bytes per name, 4096 bytes per value, and 16384 total bytes. Forbidden transport headers are rejected, and `authorization` cannot be empty. Invalid enabled header settings fail configuration.

`service.name` defaults to `hearthd`, `service.instance.id` is a new random UUID for each process start, and `host.name` is set from the hostname when available. `service.version` is the release version in [providers.blood](../../blood/hearthd/src/providers.blood), the same value reported when an Adapter runtime activates. `OTEL_RESOURCE_ATTRIBUTES` accepts comma-separated `key=value` pairs whose values are percent-decoded, overrides or adds attributes, and lets duplicate keys resolve to the last value. `OTEL_SERVICE_NAME` applies after resource attributes and overrides `service.name`.

`OTEL_TRACES_SAMPLER` accepts `parentbased_always_on` (the default), `always_on`, `always_off`, `traceidratio`, `parentbased_always_off`, and `parentbased_traceidratio`, case-insensitively after trimming. Ratio samplers parse `OTEL_TRACES_SAMPLER_ARG` as a finite number from 0 to 1, defaulting to 1. Invalid sampler names or ratio arguments fail configuration. Parent-based samplers follow a valid parent trace's sampled flag. Other samplers decide a root trace from its trace ID. An unsampled trace queues no spans, but its completion logs and outcome counters still export through their enabled signals.

## Export transport and bounds

One process-local export thread sends pending telemetry as OTLP/HTTP JSON POST requests using trusted system libcurl. It posts queued logs and spans as batches become available and includes cumulative metric points once per metric export interval. Request bodies are limited to 1 MiB, endpoint strings to 8192 bytes, and each request timeout to at most 1000 ms. Only a complete HTTP 200 response counts as success; the response is bounded and discarded. A non-200 response or transfer failure is not retried and its failed batch is not requeued. The exporter increments `hearth.telemetry.export.failures` once for that failed attempt; the cumulative count reaches the Collector in a future metric export. See [export_worker.blood](../../blood/hearthd/src/telemetry/export_worker.blood) and [export.blood](../../blood/hearthd/src/telemetry/export.blood).

The exporter uses a direct HTTP/1.1 connection with TLS certificate and host verification and a minimum of TLS 1.2. `SSL_CERT_FILE`, when set, selects the certificate authority file. It ignores proxy settings, redirects, `.netrc`, credentials embedded in the URL, and libcurl HTTP authentication. It overrides and never forwards the wire `Host` header. Malformed endpoints, headers, and oversized bodies are rejected before transport.

Queued logs and spans each have a 256-entry bound. When a queue is full, the new record is dropped without blocking commits, requests, or shutdown. Each drop increments the cumulative counter `hearth.telemetry.dropped` with unit `{record}` and no attributes. Outcome counters still increment and completion stderr lines still write when the log queue is saturated. Completion reporting and queueing are independent of a collector outage; telemetry never vetoes a domain commit.

Shutdown joins the export thread within one shared five-second absolute deadline. The final flush sends each enabled signal once while budget remains, with each request timeout clamped to the remaining budget between 1 ms and 1000 ms. A Collector that accepts a connection and stalls cannot block HTTP probes, reads, or process exit. Export failures and dropped records do not change SQLite evidence or public operation outcomes. No telemetry is persisted locally.

## Logs and trace shape

Hearth exports its five completion events and `completion.report_skipped` as OTLP log records when logging export is enabled. Only Info and Warn records are emitted: completion events use Info (severity number 9), and `completion.report_skipped` uses Warn (severity number 13). Each record carries the resource attributes, scope name `hearthd.telemetry`, a timestamp, severity, the `event` attribute, the completion's fixed fields, and the trace and span IDs when a trace context exists. The `event` remains a log attribute, not an OpenTelemetry EventName.

ClickStack queries filter completion events with `LogAttributes['event']`, for example `LogAttributes['event'] = 'command.completed'`. `completion.report_skipped` is a Warn record with `error_code=completion_report_skipped` and no trace or span context. Diagnostics outside these records remain on stderr only. Stderr is the source of truth for supervisors.

### HTTP server spans

Each non-probe HTTP request that enters Core may start one server span named `<METHOD> <route>`. The route is a template, never a concrete path or query. Known OpenAPI operations use templates such as `POST /v1/entities/:entity_id/commands` and `POST /v1/notification-destinations/:id/notifications`. Fixed routes include `/mcp`, `/openapi.json`, `/docs`, and `/schemas/:name`; Agent and Device Fact streams use `/v1/agent/conversations/:id/messages/stream` and `/v1/debug/device-facts/stream`. Disallowed methods use the route template of the path when one exists. Any unmatched path uses the bounded route `/*`. `/healthz` and `/readyz` create no span, including with query strings.

| Attribute | Value |
| --- | --- |
| Span name | `<METHOD> <route>` |
| Span kind | Server |
| `http.request.method` | HTTP method name |
| `http.route` | Matched or fixed route template |
| `http.response.status_code` | Response status integer when known; omitted when the response write fails |

An HTTP 5xx response or a failed response write, represented as status 0, marks the span Error. A 4xx response records only its status code and does not mark the span Error. Decision and stream endpoints record their status at response begin and ignore later chunks and termination for span writes.

A valid incoming `traceparent` makes the server span a child that continues the caller's trace. Hearth accepts only an exact lowercase W3C version `00` value with nonzero trace and span IDs and a 2-character flags field. Malformed headers are ignored and the request starts a root trace. Unknown fields and probe traffic contribute no route or span attributes. The pending-request table bounds concurrent tracked requests to 64; requests above the bound record no span. See [traffic.blood](../../blood/hearthd/src/telemetry/traffic.blood) and [route_names.blood](../../blood/hearthd/src/api/route_names.blood).

### Completion spans

Every published completion report that is sampled also queues one Internal span named for its operation. The span records canonical IDs only, such as `cmd_...`, `ent_...`, `arn_...`, `aut_...`, `ntf_...`, `afi_...`, or `aconv_...`, and never records the outcome, failure code, or Error status. Its fixed span name is never an ID. Its start is the completion time minus the committed duration, clamped to zero, or the completion time when no duration exists.

| Event | Span name | Span attributes |
| --- | --- | --- |
| `command.completed` | `devices.execute_command` | `hearth.command.id`, `hearth.entity.id` |
| `automation.run_completed` | `automations.run` | `hearth.automation.id`, `hearth.automation.run.id` |
| `notification.attempt_completed` | `notifications.attempt` | `hearth.notification.attempt.id` |
| `function.invocation_completed` | `functions.invocation` | `hearth.function.invocation.id` |
| `agent.turn_completed` | `agent.turn` | `hearth.agent.conversation.id` |

When an HTTP request admitted a Command, Notification, or Function Invocation, the routing boundary can correlate that request's context with the durable operation ID. The completion span then continues the request's trace as a child, and the completion log carries the same context. The correlation table retains at most 256 valid canonical effect IDs, evicts the oldest entry when full, and consumes an entry on its first completion. Clearing an entry leaves later completions as roots. Completion spans never fail, because the owning completion event holds the outcome.

No other spans are emitted. SQLite statements, provider and upstream HTTP calls, MCP tool execution, Agent model calls, Adapter handlers, queues, and timers create no spans.

## Completion events

Each durable report comes from the terminal record the owning SQLite transaction committed. The required completion hook publishes one Info event and increments the operation counter once per changed record. A rollback, failed commit, or idempotent replay publishes nothing. A crash after commit can lose the best-effort report while SQLite and the APIs remain authoritative. The Agent service is the exception: an Agent turn has no durable outcome row, so the Agent service owns `agent.turn_completed` and reports live turns only.

| Event | Fields | Owner | Counter |
| --- | --- | --- | --- |
| `command.completed` | `command_id`, `entity_id`, `status`, `failure_code` when present, `duration_ms` when the committed record has a completion time | Devices command transaction | `hearth.commands` |
| `automation.run_completed` | `run_id`, `automation_id`, `parent_run_id` for a Sub-Automation Run, `status`, `failure_code` when present, `duration_ms` | Automations transaction | `hearth.automation.runs` |
| `function.invocation_completed` | `invocation_id`, `status`, `reason_code` when present, `duration_ms` | Adapters Function transaction | `hearth.function.invocations` |
| `notification.attempt_completed` | `attempt_id`, `status`, `reason_code` when present, `duration_ms` | Notifications Attempt transaction | `hearth.notification.attempts` |
| `agent.turn_completed` | `conversation_id`, `status`, `stage` and `failure_code` for a failed turn, `duration_ms` when the turn held the conversation, `input_tokens`, `output_tokens` | Agent service | `hearth.agent.turns` |

Statuses and fixed codes come from the owning domain:

- Commands use `satisfied`, `dispatched`, `rejected` with `upstream_rejected`, `entity_disabled` and `adapter_unhealthy` and `entity_unavailable` and `outcome_timeout` each with its own name as the code, `internal_failure` with `internal_error`, and `interrupted` with `core_restarted`.
- Runs use `succeeded`, `failed` with the domain's fixed failure code, or `interrupted` with `core_restarted`, `core_stopping`, or `executor_fault`.
- Function Invocations use `succeeded`, `failed`, `not_executed`, or `unknown`, with an allowed fixed `reason_code` when the status is not `succeeded`.
- Notification Attempts use `accepted`, `rejected`, `not_sent`, or `unknown`, with an allowed fixed `reason_code` when the status is not `accepted`.
- Agent turns use `completed`, `failed`, or `cancelled`. A failed turn pairs a fixed stage and code: `deadline/turn_deadline_exceeded`; `model/model_call_failed` or `model/model_response_invalid`; `tool/tool_call_failed`; `persist/trace_persist_failed` or `persist/turn_failed`; `history/conversation_not_found`, `history/admission_unavailable`, or `history/turn_failed`; `queue/admission_unavailable` or `queue/turn_failed`; or `runner/turn_failed`.

An operational failure is represented in the completion status and fixed code, not as an Error span. A retained row whose metadata cannot map into a valid report is skipped and logged as `completion.report_skipped` with `error_code=completion_report_skipped`. The transaction still commits the retained row.

## Outcome counters and gauges

The completion hook also increments one counter per operation. Counters accumulate regardless of log-queue saturation, and the exporter sends them as cumulative monotonic sums with fixed label keys; it never attaches operation-specific IDs or free-form attributes. `hearth.telemetry.export.failures` counts each failed POST once and carries no labels. A batch that fails to export is discarded rather than retried, so its failure increment is visible only in a later cumulative metric export when the metrics signal also succeeds.

| Metric | Unit | Attributes | Meaning |
| --- | --- | --- | --- |
| `hearth.commands` | `{command}` | `hearth.status`, plus `hearth.failure_code` when present | Finished Commands |
| `hearth.automation.runs` | `{run}` | `hearth.status`, plus `hearth.failure_code` when present | Finished Runs |
| `hearth.function.invocations` | `{invocation}` | `hearth.status`, plus `hearth.reason_code` when present | Finished Function Invocations |
| `hearth.notification.attempts` | `{attempt}` | `hearth.status`, plus `hearth.reason_code` when present | Finished Notification Attempts |
| `hearth.agent.turns` | `{turn}` | `hearth.status`, plus `hearth.failure_code` when present | Finished Agent turns |
| `hearth.telemetry.dropped` | `{record}` | none | Log or span records dropped from a full export queue |
| `hearth.telemetry.export.failures` | `{failure}` | none | Failed OTLP HTTP export attempts, including non-200 responses and transfer failures |

Two gauges report snapshot state:

| Metric | Unit | Attributes | Value |
| --- | --- | --- | --- |
| `hearth.core.ready` | `1` | `hearth.readiness.reason` | 1 with `ready`, or 0 with `not_ready` |
| `hearth.adapter.health` | `1` | `hearth.adapter.id`, `hearth.adapter.health.status` | One-hot: 1 for the Adapter's current status and 0 for the other two statuses |

The Writer thread publishes readiness and Adapter health as one replacement snapshot while metrics export is enabled and telemetry is active. The first snapshot and a readiness change publish immediately. Otherwise updates are limited to one per 250 ms of monotonic time. Each snapshot lists at most 200 nonretired Adapters from one database read and emits `healthy`, `unhealthy`, and `unknown` points for each listed Adapter. Retired Adapters never appear. An open writer transaction publishes `hearth.core.ready=0` with reason `not_ready` and no Adapter points. A failed Adapter list read keeps the readiness point and omits Adapter points for that snapshot. Replacing the whole snapshot removes Adapters that retired or disappeared since the previous update.

Metric coverage is limited to the counters and gauges in these tables. SQLite WAL and process evidence belong to SQLite and the APIs, not metrics.

### Readiness

`/healthz` reports process liveness with 200 `{"status":"ok"}`. `/readyz` returns 200 `{"status":"ready"}` while Core can serve work and 503 `{"status":"not_ready"}` during startup, drain, or after a startup or dispatch failure. The readiness gauge has only the two fixed reasons `ready` and `not_ready`. It does not promise provider health, upstream reachability, queue progress, or a physical outcome. Readiness and Adapter health are separate from logs and from each other.

## Local ClickStack and inspection

Start a worktree-local ClickStack before the simulator stack so the simulator reads its ingestion key at launch:

```sh
mise run clickstack-start
mise run simulator-start
```

`clickstack-start` starts the disposable ClickStack all-in-one container in Docker on worktree-managed loopback ports, registers a local account, prints the UI URL and local login, and writes the ingestion key to the ignored `.data/clickstack/otlp-headers` file. It registers the MCP endpoint as `hearth-clickstack` in the ignored `.opencode/opencode.json`; start a new OpenCode session in the worktree to load it. The simulator command reads the same key file and exports with `OTEL_EXPORTER_OTLP_ENDPOINT` pointed at ClickStack's OTLP port and `OTEL_RESOURCE_ATTRIBUTES=deployment.environment=simulator`. If the simulator stack was already running, restart it after `clickstack-start`. Starting the simulator without the ingestion-key file leaves its telemetry off.

`clickstack-start` applies the `Hearth health` dashboard, saved searches, and alerts from `deployments/clickstack`. The saved searches are `Agent turns`, `Command traces`, `Automation runs`, `Span faults` for HTTP Error spans, and `Completion reporting gaps` for Warn `completion.report_skipped` records. The previous `Failed spans` search, `Error logs` search, and `Error log spike` alert are retired because Hearth emits only Info and Warn log records. Dashboards and saved searches update in place by name. Alerts apply only when `CLICKSTACK_ALERT_WEBHOOK` names an existing webhook; an unset variable skips alerts, while a missing named webhook fails the run. After applying, every saved dashboard tile's query runs once, and an errored or unvalidated tile fails the run.

`clickstack-apply` fails when a ClickStack object tagged `hearth` has no matching definition in `deployments/clickstack`, naming each stale object. Existing operators handle the retired `Failed spans` or `Error logs` search and `Error log spike` alert by deleting each named object in the ClickStack UI under Saved Searches or Alerts, or restoring its JSON definition, then rerunning the script. Delete only the stale objects the script names. Rerun `web/scripts/clickstack-apply.ts` with `CLICKSTACK_MCP_URL` and `CLICKSTACK_ACCESS_KEY` when not using the local MCP entry.

The container mounts `deployments/clickstack/otel/custom.config.yaml`. There is no hot reload, so stop and start ClickStack after editing it. The configuration keeps no tail sampling, so kept traces do not wait for a sampling decision. `clickstack-stop` stops the container and removes its data, ingestion key, and `hearth-clickstack` MCP entry.

For an outcome question, use the completion event or its counter and then follow the event's `TraceId` to the trace. The [inspect-hearth-telemetry skill](../../.agents/skills/inspect-hearth-telemetry/SKILL.md) walks from an operation to the span and log records that explain a delay or failure. Open the ClickStack UI or use the MCP tools: `clickstack_trace_waterfall` returns one trace with its spans and logs, `clickstack_trace_top_time_consuming_ops` ranks child operations, and `clickstack_search` browses log or span rows.

For a missing or empty telemetry view, check the process environment for the enabled endpoint and headers without printing header values, then check Collector reachability, active time window, and whether `OTEL_LOGS_EXPORTER=none`, `OTEL_METRICS_EXPORTER=none`, or `OTEL_SDK_DISABLED=true` disabled the signal. Check the newest timestamp per service for the window before concluding that nothing happened. A stalled Collector or full export queue is nonfatal; inspect `hearth.telemetry.dropped` and retry after the Collector recovers. The APIs and SQLite remain available throughout.

## Safety and redaction

Span attributes contain canonical IDs, fixed statuses and codes, counts, and route templates. Resource attributes contain `service.name`, `service.version`, `service.instance.id`, `host.name` when available, and any operator-configured `OTEL_RESOURCE_ATTRIBUTES` values. Only this resource metadata can contain a raw host or URL, including the hostname in `host.name` and any configured attribute value. Span names and other attributes never contain concrete URL paths or query strings, request headers, request or response bodies, SQL text or arguments, State values, Command parameters, message content, provider error text, credentials, or export endpoints. A failed HTTP request records only an Error status and its known status code; its internal cause stays out of the span.

Exported logs use the same whitelist as completion records. Completion mapping validates canonical ID prefixes and allowed status/code pairs before reporting, and skips invalid metadata instead of echoing it. `OTEL_EXPORTER_OTLP_HEADERS` values and ingestion keys are credentials: keep them out of YAML, arguments, shell history, captured output, and reports. The exporter validates and bounds endpoint and header input before libcurl sees it, and it never logs endpoint strings, headers, or raw export error text.

ClickStack and its MCP endpoint hold household identity metadata such as Entity and Device IDs, route templates, and conversation IDs. Keep the UI and MCP endpoint on the trusted network as with the HTTP API. Treat captured telemetry like the SQLite database: quote only what an answer needs and never paste raw rows or full trace dumps. See [Application logging](logging.md) for diagnostic field conventions and redaction rules.
