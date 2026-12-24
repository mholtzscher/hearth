# Telemetry

**Traces show where an operation spent its time across Core, NATS, SQLite, and Adapters; completion events and counters record how it ended; metrics show the state the system is in.**

Every Hearth executable can export OpenTelemetry traces, logs, and metrics over
OTLP. The intended household deployment sends all three to ClickStack, and
coding agents query them through ClickStack's MCP endpoint. Hearth itself
stores no telemetry. For why, see
[ADR 0030](../adr/0030-export-telemetry-to-an-external-otlp-backend.md) and
[ADR 0031](../adr/0031-keep-retention-in-the-collector-and-outcomes-in-events.md);
the second decides what the Collector keeps.

## The four rules

1. **Spans measure time.** A domain span carries canonical IDs and the facts the
   catalog names, never a domain outcome. `error.type` and Error status appear
   only at a transport or system boundary, using that boundary's own fixed code.
2. **Completion events record outcomes.** Each durable operation emits one Info
   `*.completed` event after its terminal state commits, built from the
   committed record. The same hook increments one counter per operation.
3. **Gauges report state.** Backlogs, health, readiness, ingest lag, database
   wait, and runtime are metrics, not repeated spans or log lines.
4. **The Collector decides retention.** Tail sampling lives in the versioned
   Collector config, not in each process.

## Turn telemetry on

Telemetry is off unless an OTLP endpoint is set. With no endpoint, the
executables install no tracer, log, or metric exporter and behave exactly as
before. Set the standard OpenTelemetry variables in the environment of
`hearthd`, the simulator, and each Adapter, then restart them:

| Variable | Effect |
| --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Base OTLP/HTTP URL, such as `http://clickstack:4318`. Exporters append `/v1/traces`, `/v1/logs`, or `/v1/metrics`. |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`, `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT`, `OTEL_EXPORTER_OTLP_METRICS_ENDPOINT` | Full URL for one signal. Without a base URL, other enabled signals default to `localhost:4318`. |
| `OTEL_EXPORTER_OTLP_HEADERS` | Request headers, such as `authorization=<ingestion key>` for ClickStack. |
| `OTEL_LOGS_EXPORTER=none` | Keeps traces on but stops log export. |
| `OTEL_METRICS_EXPORTER=none` | Keeps traces on but stops metric export. |
| `OTEL_METRIC_EXPORT_INTERVAL` | Milliseconds between metric exports. The default is 60000. |
| `OTEL_SDK_DISABLED=true` | Turns telemetry off even when an endpoint is set. |
| `OTEL_SERVICE_NAME` | Overrides `service.name`, which defaults to the application name. Go and Blood Adapters both use `hearth-adapter-<adapter>`. |
| `OTEL_RESOURCE_ATTRIBUTES` | Adds or overrides resource attributes, such as `deployment.environment=wanda` or `service.version=0.38.0`. |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | Override the SDK's export sampler. The default records every trace (`parentbased_always_on`); the Collector decides what it keeps. |

Go processes require the base or traces endpoint and send OTLP/HTTP protobuf.
Blood Adapters accept any of the four endpoints and send **OTLP/HTTP JSON
only**. Leave `OTEL_EXPORTER_OTLP_PROTOCOL` unset or set it to `http/json`
for Blood. A protobuf setting for any enabled signal disables export and
reports `telemetry.start_failed` on stderr.

Hearth adds no YAML keys or flags for telemetry: the `OTEL_*` variables are
its only telemetry configuration, and a Collector config decides trace
retention (see [How traces are shaped](#how-traces-are-shaped)). Each process
logs `telemetry.enabled` at Info once export is installed. If the backend is
unreachable, the process keeps running, logs `telemetry.export_failed` at Warn on
the first failure, and logs `telemetry.export_failures` with a count once a
minute while failures continue. These records stay on stderr and are never
exported, and they carry no endpoint or error text. At exit, processes allow
up to five seconds to flush queued logs and traces.

Every exported span and log carries `service.name` (the application name by default),
`service.instance.id` (new on each start), `service.version`, and `host.name`.
`service.version` is the Hearth release version in
`internal/process/telemetry/version.go` for Go or
`blood/settings/src/version.blood` for Blood, the same value Adapters and the
simulator report when they register a Session. Release-please updates it in each
release pull request. `OTEL_RESOURCE_ATTRIBUTES` overrides it for telemetry
only.

Exported logs are the stderr records at the `--log-level` threshold, starting
with `process.starting`. A record's `event` field stays a log attribute, so
ClickStack queries filter with `LogAttributes['event']`, such as
`LogAttributes['event'] = 'command.completed'`. No record sets an OTel
EventName. Telemetry startup and export failures stay on stderr alone.
Stderr remains the source of truth for supervisors.

## Run a local ClickStack

In a worktree, start ClickStack before the simulator stack so the simulator
daemons pick up its ingestion key:

```sh
mise run clickstack-start
mise run simulator-start
```

`clickstack-start` runs the ClickStack all-in-one image in Docker, registers a
local account, and prints the UI URL and login. It writes the ingestion key to
the ignored `.data/clickstack/otlp-headers` and registers the MCP endpoint as
`hearth-clickstack` in the ignored `.opencode/opencode.json`. Start a new
OpenCode session in the worktree to load it. `clickstack-start` also
applies the dashboard and saved searches in `deployments/clickstack`, and
applies its alerts when a webhook is configured. Rerun
`web/scripts/clickstack-apply.ts` (with `CLICKSTACK_MCP_URL` and
`CLICKSTACK_ACCESS_KEY` when not using the local MCP entry) to apply them
again; alerts are skipped unless `CLICKSTACK_ALERT_WEBHOOK` names an existing
webhook. The script runs every saved dashboard tile's query after applying and
fails if a tile errors or the query does not report every saved tile. It also
fails when a ClickStack object tagged `hearth` no longer has a definition,
naming each stale object, so a deleted definition must be removed in ClickStack
rather than lingering. The container mounts
`deployments/clickstack/otel/custom.config.yaml`, the versioned Collector
config that decides trace retention; there is no hot reload, so stop and start
ClickStack after editing it. A kept trace may appear about 15 seconds late
while the tail-sampling decision waits. The container is disposable:
`mise run clickstack-stop` removes it, its data, and the MCP entry. If the
simulator stack was already running, restart it after `clickstack-start`. The
simulator daemons export only while the ingestion-key file exists, so starting
them without ClickStack leaves telemetry off instead of accumulating export
failures.

## Telemetry on wanda

The intended household deployment runs a ClickStack all-in-one beside Hearth
and keeps 7 days of telemetry. This applies once the wanda-stacks change
lands; until then, only the worktree ClickStack above exists. Every Hearth
process there would export to it with `OTEL_EXPORTER_OTLP_ENDPOINT` and an
`OTEL_EXPORTER_OTLP_HEADERS` ingestion key supplied by a Komodo variable,
never committed, and ClickStack's Collector would mount the same
`custom.config.yaml`. Agents would reach it through the `clickstack-wanda` MCP
server in the global OpenCode config.

That deployment also applies the same dashboard and saved searches plus the
alerts in `deployments/clickstack/alerts`, with a one-shot run of
`web/scripts/clickstack-apply.ts` using `CLICKSTACK_MCP_URL`,
`CLICKSTACK_ACCESS_KEY`, and `CLICKSTACK_ALERT_WEBHOOK`. Alerts would run
only on wanda, because only it names a webhook; the run fails if that webhook
does not exist.

wanda's telemetry would hold household identity metadata, such as Entity and
Device IDs and route templates. Treat it like the database: quote what an
answer needs, never export or paste raw rows.

## Inspect telemetry

For an outcome question, start from the operation's completion event or its
counter, then follow the event's `TraceId` to the trace. The
[`inspect-hearth-telemetry` skill](../../.agents/skills/inspect-hearth-telemetry/SKILL.md)
walks an agent from an operation to the span that caused a delay or a boundary
failure.

Open the ClickStack UI, or use the MCP tools. `clickstack_trace_waterfall`
returns one trace as a span tree with its log lines,
`clickstack_trace_top_time_consuming_ops` ranks the child operations of slow
spans, and `clickstack_search` browses log or span rows.

Logs written with a recording span carry its trace and span IDs on export.
On stderr, these records carry `trace_id` and
`span_id`, so a trace ID from a log capture finds the trace in ClickStack,
unless the Collector dropped it. A consume trace that matched nothing is kept
one in ten, so its log rows can name a trace ClickStack does not hold.

## How traces are shaped

A request that expects a reply stays in one trace: an HTTP Command request
contains Core's dispatch, the Adapter's handler, and the SQLite statements of
both. Lease heartbeats are the exception: they carry no trace context and start
no span in either process. A JetStream hop starts a new trace with a span link
back to the producer. The Observation an Adapter publishes for a Command
therefore appears in the Command's trace as `adapter.observation.publish`, while
Core's `devices.observation.ingest` is the root of a separate, linked trace. An
Adapter's own periodic work is not traced: its upstream HTTP calls are root
`HTTP <METHOD>` spans. Each top-level Automation Run is also its own trace,
linked to the span that admitted it, such as `automations.device_fact.consume`.
A Sub-Automation Run stays inside its parent Run's trace.

A trace measures time. Its domain spans carry canonical IDs and the few facts
the catalog names, such as provider usage and the admission match counts, but
never a domain outcome or a status. Boundary spans record their own protocol
status, and `error.type` and Error status belong only to the transport and
system boundaries described in [Boundary failures](#boundary-failures).

Trace retention is decided by ClickStack's Collector, not Hearth:
`deployments/clickstack/otel/custom.config.yaml` tail-samples every trace after
it ends, so a kept trace may appear about 15 seconds late. The Collector keeps:

- every trace with an Error span;
- every `automations.device_fact.consume` trace whose consume span recorded
  `hearth.automation.matched` or `hearth.automation.runs_started` above zero,
  whose `hearth.messaging.settlement` is not `ack`, or whose
  `messaging.message.delivery_attempt` is above one;
- one in ten of the remaining consume traces, which matched nothing;
- every other trace.

Runs are separate traces, so sampling never hides a Run. There is no Hearth
sampling setting: `OTEL_TRACES_SAMPLER` would sample in each process before
export, but Hearth never sets it.

| Process | Span name | Covers and records |
| --- | --- | --- |
| Core | `<METHOD> <route>`, such as `POST /v1/entities/:entity_id/commands` | One HTTP request. Records `http.request.method`, `http.route`, and `http.response.status_code`. Probe routes start no span. |
| Core | `sqlite <QueryName>` | One sqlc statement, named by its query. Other SQL uses the `database/sql` method, such as `sqlite sql.tx.commit`. |
| Core | `devices.execute_command` | Command validation, persistence, and the caller's wait. Records `hearth.command.id`, `hearth.entity.id`, and `hearth.command.operation`. |
| Core | `devices.command.await_observation` | An accepted Command's wait for its Observation. Records `hearth.command.id` and, once committed, `hearth.observation.id`, which finds the `devices.observation.ingest` trace that completed it. |
| Core | `nats.command.request`, `nats.function.request`, `nats.notification.request` | Core waiting for an Adapter's reply. Records the operation's canonical ID and `hearth.adapter.id`. |
| Core | `nats.claim.handle`, `nats.release.handle`, `nats.registration.handle`, `nats.owned_mappings.handle`, `nats.entity_availability.handle`, `nats.entity_enablement.handle`, `nats.notification_registration.handle`, `nats.function_registration.handle` | Core serving an Adapter's request. Each server passes its fixed name from a `natswire` constant. A heartbeat starts no span because it carries no caller trace. |
| Core | `devices.observation.ingest`, `devices.entity_event.ingest`, `devices.adapter_health.ingest` | One JetStream message, as a linked root. Records `messaging.message.delivery_attempt` and the acknowledgement decision as `hearth.messaging.settlement` (`ack`, `nak`, or `term`). |
| Core | `automations.device_fact.consume` | One Device Fact admission, as a linked root, with the same delivery attributes plus `hearth.automation.matched` and `hearth.automation.runs_started`. |
| Core | `automations.run`, `automations.step` | One Run, as a linked root, and each of its Steps. Records `hearth.automation.id`, `hearth.automation.run.id`, and each Step's `hearth.automation.step.id` and `hearth.automation.step.kind`. The Run's outcome is on its completion event. |
| Core | `tools/call <tool>`, such as `tools/call list_entities` | One MCP tool call, under `POST /mcp` or the Agent's bridged call. Records `mcp.method.name` and `gen_ai.tool.name`. |
| Core | `agent.turn`, `agent.turn.queue` | One Agent turn and its wait for the conversation. The turn records `hearth.agent.conversation.id`. |
| Core | `agent.model.generate` | One provider model call. Records `gen_ai.provider.name` and, when the provider reports usage, `gen_ai.usage.input_tokens`, `gen_ai.usage.cache_read.input_tokens`, and `gen_ai.usage.output_tokens`. |
| Core | `agent.tool` | One native tool call. A tool bridged to Hearth's MCP catalog keeps only its `tools/call` span. |
| Core | `core.history.prune`, `core.history.prune.module` | One history pruning pass and each module's share of it, so SQLite contention has a timing record. The module span records `hearth.history.module`. |
| Core | `core.startup`, `core.shutdown` | Startup until Core serves HTTP, and shutdown. Each finished stage is a span event carrying `hearth.stage`. |
| Adapter | `adapter.command.handle` | The Adapter handling one Command from Core. A discard, `missing_response`, or `handler_failed` sets `error.type` and fails the span; a rejected Command or an expired one records only its code in `error.type`. |
| Adapter | `adapter.function.handle`, `adapter.notification.handle` | The Adapter handling one Function invocation or Notification from Core. Both start after validation and record a modeled reason code in `error.type` when one exists, without failing the span. |
| Adapter | `adapter.observation.publish`, `adapter.entity_event.publish` | One JetStream publish, including retries. A permanent failure sets `error.type` from the transport and fails the span. |
| Adapter | `adapter.claim.request`, `adapter.release.request`, `adapter.registration.request`, `adapter.owned_mappings.request`, `adapter.entity_availability.request`, `adapter.entity_enablement.request`, `adapter.notification_registration.request`, `adapter.function_registration.request` | The Adapter waiting for Core. Every lifecycle request passes its fixed name from a `natswire` constant. Heartbeats are marked untraced and start no span. |
| Adapter | `adapter.homekit.fact.apply` | The HomeKit bridge applying one Device Fact, as a linked root. |
| Adapter | `HTTP <METHOD>` | One upstream HTTP call, including Adapter-initiated work outside a request. Records `http.request.method`, `server.address`, and `http.response.status_code`. |

## Completion events

Each durable operation reports its terminal outcome once, after its terminal
state commits, through the owning module's repository transaction helper. That
helper collects the terminal records the transaction changed and calls the
module's required completion hook once per record after a successful commit. A
rollback, a failed commit, or an idempotent replay reports nothing, so a crash
after commit can lose a best-effort record while SQLite and the APIs stay the
source of truth.

The completion hook is a required constructor argument: a repository panics
with a clear message when it is given a nil hook, rather than silently
discarding every outcome. Reporting never vetoes the domain write. A retained
row that cannot be mapped into a report is skipped and logged as
`completion.report_skipped` with `error_code=completion_report_skipped`, so
recovery still commits the rows it can report.

An Agent turn is the exception: it has no durable record, so the Agent service
owns `agent.turn_completed` and reports live turns only.

Each hook writes one Info record and increments the operation's counter from
the same committed record. It never re-derives or re-classifies the outcome.

| Event | Fields | Owner | Counter |
| --- | --- | --- | --- |
| `command.completed` | `command_id`, `entity_id`, `status`, `failure_code` when present, `duration_ms` when the committed record has a completion time | Devices SQLite command transaction | `hearth.commands` |
| `automation.run_completed` | `run_id`, `automation_id`, `parent_run_id` for a Sub-Automation Run, `status`, `failure_code` when present, `duration_ms` | Automations SQLite transaction | `hearth.automation.runs` |
| `function.invocation_completed` | `invocation_id`, `status`, `reason_code` when present, `duration_ms` | Adapters SQLite Function transaction | `hearth.function.invocations` |
| `notification.attempt_completed` | `attempt_id`, `status`, `reason_code` when present, `duration_ms` | Notifications SQLite transaction | `hearth.notification.attempts` |
| `agent.turn_completed` | `conversation_id`, `status`, `stage` for a failed turn, `failure_code` for a failed turn, `duration_ms` when the turn held the conversation, `input_tokens`, `output_tokens` | Agent service | `hearth.agent.turns` |

The Agent turn event reports `completed`, `failed`, or `cancelled` on every
path. A failed turn also writes the separate Error record `agent.turn_failed`
with its `stage`; the completion event remains the outcome.

Status values come from the owning domain:

- Commands use their `CommandStatus`, such as `satisfied`, `rejected`,
  `adapter_unhealthy`, `entity_unavailable`, `outcome_timeout`, or
  `interrupted`, with the domain's `failure_code` when it has one.
- Runs use `succeeded`, `failed`, or `interrupted`, with the domain's
  `failure_code` when it has one.
- Function invocations use `succeeded`, `failed`, `not_executed`, or
  `unknown`, with the domain's `reason_code` when it has one.
- Notification attempts use `accepted`, `rejected`, `not_sent`, or
  `unknown`, with the domain's `reason_code` when it has one.
- Agent turns use `completed`, `failed`, or `cancelled`, with
  `failure_code` on a failure.

Startup recovery reports each Run it interrupts as its own
`automation.run_completed` with status `interrupted`. There is no aggregate
interruption event. A recovery statement that changes no row reports nothing.

## Outcome counters

The completion hook also increments one counter per operation, so outcome
monitoring survives a `--log-level warn` or `OTEL_LOGS_EXPORTER=none` setting.

| Metric | Unit | Attributes |
| --- | --- | --- |
| `hearth.commands` | `{command}` | `hearth.status`, plus `hearth.failure_code` when present |
| `hearth.automation.runs` | `{run}` | `hearth.status`, plus `hearth.failure_code` when present |
| `hearth.function.invocations` | `{invocation}` | `hearth.status`, plus `hearth.reason_code` when present |
| `hearth.notification.attempts` | `{attempt}` | `hearth.status`, plus `hearth.reason_code` when present |
| `hearth.agent.turns` | `{turn}` | `hearth.status`, plus `hearth.failure_code` when present |

Each instrument carries only the domain's own status and code. It has no
operation-specific IDs, route names, or free-form attributes. The Hearth health
dashboard groups these counters by `hearth.status` and, in its failures tiles,
by `hearth.failure_code` or `hearth.reason_code`.

## Boundary failures

A span records a failure only where Hearth calls something it does not own, or
where a system boundary owns the fault. Every boundary uses its own fixed
code, and the Error status means an operator must act.

### HTTP

The server middleware names each request from its method and route template. A
4xx response sets `error.type` to the numeric status without failing the
span; a 5xx sets the same code and fails it. `telemetry.HTTPTransport` names
each upstream call `HTTP <METHOD>`; a failed request sets `request_failed` and
fails the span, a 4xx sets the numeric status, and a 5xx sets it and fails the
span. The Adapter decides what a 4xx means, so it records only the code.

### SQLite

`otelsql` names each statement span. A failed statement records one fixed
`error.type` — `sqlite_busy`, `sqlite_constraint`, `sqlite_error`,
`canceled`, or `timeout` — without failing the span, because the caller's span
already reports the fault. Statement text, arguments, and SQLite messages are
never recorded. Statements outside a trace, such as relay and scheduler polls,
and transaction begins start no span.

### NATS

Every Core and SDK request uses the same fixed request vocabulary for
`error.type`: `nats_disconnected`, `no_responders`, `request_timeout`,
`request_failed`, or `invalid_response` for an undecodable or mismatched
reply, with Error status. An owner-context cancellation leaves the span unset,
as does a modeled rejection such as `entity_unavailable`. A publish that
permanently fails ends its producer span with the transport code. Server spans
continue only a caller's trace, so a heartbeat starts none.

A consumer span records `hearth.messaging.settlement` as `ack`, `nak`, or
`term` and `messaging.message.delivery_attempt`. `nak` and `term` never fail
the span, because the consumer records the processing failure that caused
them. A failed settlement call sets `error.type` to `ack_failed`,
`nak_failed`, or `term_failed` and fails the span, because the broker will
redeliver. A message whose broker metadata cannot be read sets
`metadata_unavailable` and fails the span. Nothing else fails a consumer span.

### MCP

`tools/call <tool>` records `mcp.method.name` and `gen_ai.tool.name`. A
modeled `ToolError` sets `error.type` to its stable `Code`. Only
`internal_error` fails the span; a domain rejection keeps its code without
failing it. A protocol error sets `protocol_error` and fails the span, and an
unexpected failure sets `unexpected_error` and fails it. Messages and causes
are never recorded.

### Model provider

`agent.model.generate` is the provider boundary. A provider failure sets
`error.type` to the fixed model failure code — `empty_response`,
`provider_status`, `provider_stream_error`, `response_incomplete`,
`inconsistent_tool_completion`, `invalid_function_call`, `malformed_response`,
`deadline_exceeded`, `canceled`, or `unclassified` — and fails the span.
A call ended by its own turn's cancellation or deadline leaves the span unset;
a dependency's context error keeps `canceled` or `deadline_exceeded`.
Provider error text is never recorded.

## Metrics

Metrics answer questions about state that no single trace can: whether a queue
is backing up, whether SQLite has been contended all day, or when an Adapter
went unhealthy. Latency comes from spans, and outcome rates come from the
completion counters above, so there are no duplicate request histograms.

| Metric | Process | Shows |
| --- | --- | --- |
| `go.*` (for example `go.goroutine.count`, `go.memory.used`) | Go processes | Go runtime state. |
| `process.uptime` | Blood Adapters | Seconds since the telemetry worker started. |
| `hearth.telemetry.export.failures` | All | Failed OpenTelemetry exports. |
| `db.sql.connection.*` | Core | SQLite pool state and wait time by `hearth.sqlite.pool`: `write` for the single writer and `read` for the read-only WAL pool on file-backed databases. |
| `hearth.outbox.pending`, `hearth.outbox.oldest_age` | Core | Unpublished Device Facts and Adapter health updates (`hearth.outbox`), and the age of the oldest. |
| `hearth.nats.consumer.pending`, `.ack_pending`, `.redelivered` | Core | Depth of each durable consumer (`messaging.consumer.group.name`). |
| `hearth.ingest.lag` | Core | Seconds from an Adapter receiving a report to JetStream storing it, by `hearth.adapter.id` and `hearth.fact.family`. |
| `hearth.adapter.health` | Core | 1 for each Adapter's current `hearth.adapter.health.status`, 0 for the others. |
| `hearth.adapter.lease.remaining` | Core | Seconds until each Adapter's runtime lease expires. |
| `hearth.core.ready` | Core | 1 while Core can serve work; 0 with a fixed `hearth.readiness.reason` otherwise. |
| `hearth.commands`, `hearth.automation.runs`, `hearth.function.invocations`, `hearth.notification.attempts`, `hearth.agent.turns` | Core | Finished operations by `hearth.status` and the domain's failure or reason code. |

Core reads the backlog, consumer, Adapter health, and readiness gauges from
SQLite and JetStream once per export interval. Readiness is read first, and
each read group has its own two-second budget, so a slow group cannot spend
another group's time.

### Readiness reasons

`/readyz` and `hearth.core.ready` share one computation, so the endpoint and
the gauge agree on whether Core can serve work and why it cannot. Dependency
readiness is evaluated first, then the health projection, then every admission
gate. The gauge is 1 with reason `ready`, or 0 with one of these fixed codes:

- Dependencies: `dependencies_uninitialized`, `sqlite_unavailable`,
  `nats_disconnected`, `device_fact_stream_invalid`,
  `device_fact_relay_unavailable`, `observation_resources_invalid`,
  `entity_event_resources_invalid`, `observation_consumer_inactive`,
  `entity_event_consumer_inactive`, `automation_consumer_invalid`,
  `automation_consumer_inactive`, `automation_scheduler_uninitialized`, and
  `automation_scheduler_inactive`.
- Health projection: `health_dependencies_uninitialized`,
  `health_relay_unavailable`, `health_consumer_inactive`,
  `health_stream_invalid`, and `adapter_health_consumer_invalid`.
- Admission gates: `command_admission_closed`,
  `automation_admission_closed`, `function_admission_closed`, and
  `agent_admission_closed`.
- A readiness check that runs out of its caller's budget reports
  `readiness_timeout`, because that says nothing about the dependency it was
  reading. An error the check did not classify reports `unknown`.

## Telemetry safety

Spans and exported logs follow the [logging rules](logging.md#shared-conventions).
Span attributes carry canonical IDs, fixed codes, counts, route templates,
query names, and hosts. Request input is recorded only after validation. Spans
never carry SQL text or arguments, State, Command parameters, full NATS
subjects, URL paths or queries, headers, message content, or error text. A
failed span records a fixed `error.type`. Exported logs are the
same records as stderr, so the same rules already cover them. Keep the
ClickStack UI and MCP endpoint on the trusted network, as with Core's HTTP API.

Blood Adapters use [blood/telemetry](../../blood/telemetry) for span creation
and pass trace context through the standalone SDK.
The Go SDK spans the NATS boundaries, and Go
upstream HTTP clients are wrapped with
`internal/process/telemetry.HTTPTransport`. The HomeKit Fact consumer,
`adapter.homekit.fact.apply`, is the one hand-written Go Adapter span. Do not add
poll, connect, reconcile, or Command-write spans.

To add a span in Core:

- Use the `natswire` helpers (`StartClientSpan`, `StartServerSpan`,
  `StartProducerSpan`, `StartConsumerSpan`, `EndSpan`) at NATS boundaries, so
  trace headers, linking, and fixed failure codes stay consistent.
- Name it with a fixed dotted literal owned by the module, never a subject or ID.
  Request/reply sites pass an explicit `natswire` span-name constant from their
  call site; never derive one from a display kind.
- Domain spans carry canonical IDs only. Record `error.type` and the Error
  status only at a transport or system boundary, using that boundary's own fixed
  code.
- Get the tracer from `otel.Tracer("<import path>")`. Never hold a provider:
  `telemetry.StartProcess` installs the global one.
- Test span shape with `go.opentelemetry.io/otel/sdk/trace/tracetest`, as in
  `internal/app/hearthd/tracing_integration_test.go`.
