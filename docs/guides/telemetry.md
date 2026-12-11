# Telemetry

**Traces show where an operation spent its time across Core, NATS, SQLite, and Adapters; the logs written inside it sit beside them, and metrics show the state the system is in.**

Every Hearth executable can export OpenTelemetry traces, logs, and metrics over
OTLP. The intended household deployment sends all three to ClickStack, and
coding agents query them through ClickStack's MCP endpoint. Hearth itself
stores no telemetry. For why, see
[ADR 0030](../adr/0030-export-telemetry-to-an-external-otlp-backend.md) and
[ADR 0031](../adr/0031-keep-retention-in-the-collector-and-outcomes-in-events.md);
the second decides what the Collector keeps.

## Turn telemetry on

Telemetry is off unless an OTLP endpoint is set. With no endpoint, the
executables install no tracer, log, or metric exporter and behave exactly as
before. Set the standard OpenTelemetry variables in the environment of
`hearthd`, the simulator, and each Adapter, then restart them:

| Variable | Effect |
| --- | --- |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | Base OTLP/HTTP URL, such as `http://clickstack:4318`. Traces go to `/v1/traces` and logs to `/v1/logs` under it. |
| `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` | Full traces URL, used as given. Either endpoint variable turns telemetry on. |
| `OTEL_EXPORTER_OTLP_LOGS_ENDPOINT` | Full logs URL, used as given. Without it or the base endpoint, logs go to `localhost:4318`, so set it whenever you set only the traces endpoint. |
| `OTEL_EXPORTER_OTLP_HEADERS` | Request headers, such as `authorization=<ingestion key>` for ClickStack. |
| `OTEL_LOGS_EXPORTER=none` | Keeps traces on but stops log export. |
| `OTEL_METRICS_EXPORTER=none` | Keeps traces on but stops metric export. |
| `OTEL_METRIC_EXPORT_INTERVAL` | Milliseconds between metric exports. The default is 60000. |
| `OTEL_SDK_DISABLED=true` | Turns telemetry off even when an endpoint is set. |
| `OTEL_SERVICE_NAME` | Overrides `service.name`, which defaults to the binary name, such as `hearthd` or `hearth-adapter-august`. |
| `OTEL_RESOURCE_ATTRIBUTES` | Adds or overrides resource attributes, such as `deployment.environment=wanda` or `service.version=v0.38.0`. |
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | Override the SDK's export sampler. The default records every trace (`parentbased_always_on`); the Collector decides what it keeps. |

Hearth adds no YAML keys or flags for telemetry: the `OTEL_*` variables are
its only telemetry configuration, and a Collector config decides trace
retention (see [How traces are shaped](#how-traces-are-shaped)). Each process
logs `telemetry.enabled` at Info once export is installed. If the backend is
unreachable, the process keeps running, logs `telemetry.export_failed` at Warn on
the first failure, and logs `telemetry.export_failures` with a count once a
minute while failures continue. These records stay on stderr and are never
exported, and they carry no endpoint or error text. At exit, logs and then
traces get five seconds in total to flush.

Every span and log carries `service.name` (the binary name),
`service.instance.id` (new on each start), `service.version`, and `host.name`.
`service.version` is the module version of a tagged build, otherwise the VCS
revision the binary was built from. A deployment that pins release tags can set
it explicitly with `OTEL_RESOURCE_ATTRIBUTES`.

Exported logs are the stderr records at the `--log-level` threshold, starting
with `process.starting`. A record's `event` field stays a log attribute, so
ClickStack queries filter with `LogAttributes['event']`, such as
`LogAttributes['event'] = 'process.starting'`; Hearth maps no EventName.
Only a telemetry startup failure, which prevents export entirely, stays on
stderr alone. Stderr remains the source of truth for supervisors.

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
applies the dashboard and saved searches in `deployments/clickstack`. Rerun
`web/scripts/clickstack-apply.ts` (with `CLICKSTACK_MCP_URL` and
`CLICKSTACK_ACCESS_KEY` when not using the local MCP entry) to apply them
again; alerts are skipped unless `CLICKSTACK_ALERT_WEBHOOK` names an existing
webhook. The container mounts `deployments/clickstack/otel/custom.config.yaml`,
the versioned Collector config that decides trace retention; there is no hot
reload, so stop and start ClickStack after editing it. A kept trace may appear
about 15 seconds late while the tail-sampling decision waits. The container is
disposable: `mise run clickstack-stop` removes it, its data, and the MCP
entry. If the simulator stack was already running, restart it after
`clickstack-start`. The simulator daemons export only while the ingestion-key
file exists, so starting them without ClickStack leaves telemetry off instead
of accumulating export failures.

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

Open the ClickStack UI, or use the MCP tools. `clickstack_trace_waterfall`
returns one trace as a span tree with its log lines,
`clickstack_trace_top_time_consuming_ops` ranks the child operations of slow
spans, and `clickstack_search` browses log or span rows. The
[`inspect-hearth-telemetry` skill](../../.agents/skills/inspect-hearth-telemetry/SKILL.md)
walks an agent from a slow operation to the span that caused it.

Every exported log record carries the trace and span of the operation that wrote
it. On stderr, records written inside a recording span carry `trace_id` and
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

| Process | Span name | Covers |
| --- | --- | --- |
| Core | `<METHOD> <route>`, such as `POST /v1/entities/:entity_id/commands` | One HTTP request. Records the method, route template, and status. |
| Core | `sqlite <QueryName>` | One sqlc statement, named by its query. Other SQL uses the `database/sql` method, such as `sqlite sql.tx.commit`. |
| Core | `devices.execute_command` | Command validation, persistence, and the caller's wait. |
| Core | `devices.command.await_observation` | An accepted Command's wait for its Observation. Records `hearth.observation.id`, which finds the `devices.observation.ingest` trace that completed it. |
| Core | `nats.command.request`, `nats.function.request`, `nats.notification.request` | Core waiting for an Adapter's reply. |
| Core | `nats.claim.handle`, `nats.registration.handle`, and the other `nats.<request>.handle` names | Core serving an Adapter's request. Each server passes its fixed name from a `natswire` constant. Heartbeats start no span. |
| Core | `devices.observation.ingest`, `devices.entity_event.ingest`, `devices.adapter_health.ingest` | One JetStream message, as a linked root. Records `messaging.message.delivery_attempt` and the acknowledgement decision as `hearth.messaging.settlement` (`ack`, `nak`, or `term`). |
| Core | `automations.device_fact.consume` | One Device Fact admission, as a linked root, with the same delivery attributes. |
| Core | `automations.run`, `automations.step` | One Run, as a linked root, and each of its Steps. The Step that ended a Run carries its outcome and failure code; every Step records `hearth.automation.step.continued`. |
| Core | `tools/call <tool>`, such as `tools/call list_entities` | One MCP tool call, under `POST /mcp` or the Agent's `agent.tool`. Records the tool name and `hearth.outcome`. |
| Core | `agent.turn`, `agent.turn.queue`, `agent.model.generate`, `agent.tool` | One Agent turn, its wait for the conversation, each provider call, and each tool call, native or bridged from MCP. |
| Core | `agent.starter_questions.refresh` | One starter-question pass, with its `agent.model.generate` call. |
| Core | `core.history.prune`, `core.history.prune.module` | One history pruning pass and each module's share of it. |
| Core | `core.startup`, `core.shutdown` | Startup until Core serves HTTP, and shutdown. Each finished stage is a span event with `hearth.stage`. |
| Adapter | `adapter.command.handle` | The Adapter handling one Command from Core. A discard, `missing_response`, or `handler_failed` sets `error.type` and fails the span; a rejected Command or an expired one records only its code in `error.type`. |
| Adapter | `adapter.function.handle`, `adapter.notification.handle` | The Adapter handling one Function invocation or Notification from Core. Both start after validation and record a modeled reason code in `error.type` when one exists, without failing the span. |
| Adapter | `adapter.observation.publish`, `adapter.entity_event.publish` | One JetStream publish, including retries. A permanent failure sets `error.type` from the transport and fails the span. |
| Adapter | `adapter.<request>.request`, such as `adapter.claim.request` | The Adapter waiting for Core. Every lifecycle request passes its fixed name from a `natswire` constant; heartbeats are marked untraced and start no span. |
| Adapter | `adapter.homekit.fact.apply` | The HomeKit bridge applying one Device Fact, as a linked root. |
| Adapter | `HTTP <METHOD>` | One upstream HTTP call, including Adapter-initiated work outside a request. Records the method, host, and status. |

## Attributes and failures

Hearth's own span attributes use the `hearth.` namespace, such as
`hearth.entity.id`, `hearth.command.id`, `hearth.adapter.id`, and
`hearth.automation.run.id`. Standard OpenTelemetry keys
keep their names, such as `http.route`, `db.query.summary` (the sqlc query
name), `messaging.system`, and `gen_ai.usage.input_tokens`. Log records keep
the field names in the [logging guide](logging.md), such as `entity_id`.

Every failed operation sets `error.type` to a fixed code, so
`SpanAttributes.error.type:*` finds all failures. Only faults the operator must
act on also set the span's Error status: HTTP 5xx, transport failures, and
internal errors. An HTTP 4xx sets `error.type` to the status code, and a
modeled MCP failure, such as an unknown ID, sets it to the tool's failure
code, without failing the span. A failed SQLite statement sets `error.type`
to `sqlite_busy`, `sqlite_constraint`, or `sqlite_error` without failing its
span, because its caller's span already reports the fault.

Some work is not traced, to keep traces useful:

- Lease heartbeats, which carry no trace headers and start no span in either
  process.
- SQLite statements outside a trace, such as outbox relay and scheduler polls,
  and transaction begins, which take microseconds.
- Outbox relays and schedulers.
- Adapter poll, connect, reconcile, discover, and Command-write cycles. The
  upstream HTTP calls they make are root spans.
- Individual MQTT messages, Z-Wave JS and ESPHome frames, and HomeKit
  accessory traffic.

## Metrics

Metrics answer questions about state that no single trace can: whether a queue
is backing up, whether SQLite has been contended all day, or when an Adapter
went unhealthy. Request rates and latencies come from spans instead, so there
are no duplicate request histograms.

| Metric | Process | Shows |
| --- | --- | --- |
| `go.*` (for example `go.goroutine.count`, `go.memory.used`) | All | Go runtime state. |
| `hearth.telemetry.export.failures` | All | Failed OpenTelemetry exports. |
| `db.sql.connection.*` | Core | SQLite pool state, including time spent waiting for the single connection. |
| `hearth.outbox.pending`, `hearth.outbox.oldest_age` | Core | Unpublished Device Facts and Adapter health updates (`hearth.outbox`), and the age of the oldest. |
| `hearth.nats.consumer.pending`, `.ack_pending`, `.redelivered` | Core | Depth of each durable consumer (`messaging.consumer.group.name`). |
| `hearth.ingest.lag` | Core | Seconds from an Adapter receiving a report to JetStream storing it, by `hearth.adapter.id` and `hearth.fact.family`. |
| `hearth.adapter.health` | Core | 1 for each Adapter's current `hearth.adapter.health.status`, 0 for the others. |
| `hearth.adapter.lease.remaining` | Core | Seconds until each Adapter's runtime lease expires. |
| `hearth.core.ready` | Core | 1 while runtime dependencies are ready, otherwise 0 with `hearth.readiness.reason`, such as `nats_disconnected`. |
| `hearth.commands`, `hearth.automation.runs`, `hearth.agent.turns` | Core | Finished operations by `hearth.outcome` or `error.type`. |
| `gen_ai.client.token.usage` | Core | Tokens per Agent model response by `gen_ai.token.type`. |

Core reads the backlog, consumer, Adapter health, and readiness gauges from
SQLite and JetStream once per export interval, with a two-second limit.

## Telemetry safety

Spans and exported logs follow the [logging rules](logging.md#shared-conventions).
Span attributes carry canonical IDs, fixed codes, counts, route templates,
query names, and hosts. Request input is recorded only after validation. Spans
never carry SQL text or arguments, State, Command parameters, full NATS
subjects, URL paths or queries, headers, message content, or error text. A
failed span records a fixed `error.type`. Exported logs are the
same records as stderr, so the same rules already cover them. Keep the
ClickStack UI and MCP endpoint on the trusted network, as with Core's HTTP API.

An Adapter author writes no span code. The SDK spans the NATS boundaries, and
upstream HTTP clients are wrapped with
`internal/process/telemetry.HTTPTransport`. The HomeKit Fact consumer,
`adapter.homekit.fact.apply`, is the one hand-written Adapter span. Do not add
poll, connect, reconcile, or Command-write spans.

To add a span in Core:

- Use the `natswire` helpers (`StartClientSpan`, `StartServerSpan`,
  `StartProducerSpan`, `StartConsumerSpan`, `EndSpan`) at NATS boundaries, so
  trace headers, linking, and fixed failure codes stay consistent.
- Name it with a fixed dotted literal owned by the module, never a subject or ID.
  Request/reply sites pass an explicit `natswire` span-name constant from their
  call site; never derive one from a display kind.
- Carry canonical IDs only. Record `error.type` and the Error status only at a
  transport or system boundary, using that boundary's own fixed code.
- Get the tracer from `otel.Tracer("<import path>")`. Never hold a provider:
  `telemetry.Start` installs the global one.
- Test span shape with `go.opentelemetry.io/otel/sdk/trace/tracetest`, as in
  `internal/app/hearthd/tracing_integration_test.go`.