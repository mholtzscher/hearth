# Telemetry

**Traces show where an operation spent its time across Core, NATS, SQLite, and Adapters; the logs written inside it sit beside them, and metrics show the state the system is in.**

Every Hearth executable can export OpenTelemetry traces, logs, and metrics over
OTLP. The intended household deployment sends all three to ClickStack, and
coding agents query them through ClickStack's MCP endpoint. Hearth itself
stores no telemetry. For why, see
[ADR 0030](../adr/0030-export-telemetry-to-an-external-otlp-backend.md);
[ADR 0031](../adr/0031-allow-core-unmatched-fact-sampling.md) records Core's
sampling exception.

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
| `OTEL_TRACES_SAMPLER`, `OTEL_TRACES_SAMPLER_ARG` | Override sampling. The default records every trace (`parentbased_always_on`). |

Export is configured only by the `OTEL_*` variables above. Core adds one
telemetry setting of its own: the unmatched-fact sampling ratio described under
[How traces are shaped](#how-traces-are-shaped). Each process logs
`telemetry.enabled` at Info once export is installed. If the backend is
unreachable, the process keeps running, logs `telemetry.export_failed` at Warn
on the first failure, and logs `telemetry.export_failures` with a count once a
minute while failures continue. These records stay on stderr and are never
exported, and they carry no endpoint or error text. At exit, logs flush first
within half of a five-second budget, then metrics, then traces with whatever
time remains.

Every span and log carries `service.name` (the binary name),
`service.instance.id` (new on each start), `service.version`, and `host.name`.
`service.version` is the module version of a tagged build, otherwise the VCS
revision the binary was built from. A deployment that pins release tags can set
it explicitly with `OTEL_RESOURCE_ATTRIBUTES`.

Exported logs are the stderr records at the `--log-level` threshold, starting
with `process.starting`. Each record's `event` field also becomes its OTel event
name, so ClickStack's EventName column filters on Hearth's event taxonomy.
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
webhook. The container is disposable: `mise run clickstack-stop` removes it,
its data, and the MCP entry. If the simulator stack was already running,
restart it after `clickstack-start`. The simulator daemons export only while
the ingestion-key file exists, so starting them without ClickStack leaves
telemetry off instead of accumulating export failures.

## Telemetry on wanda

The intended household deployment runs a ClickStack all-in-one beside Hearth
and keeps 7 days of telemetry. This applies once the wanda-stacks change
lands; until then, only the worktree ClickStack above exists. Every Hearth
process there would export to it with `OTEL_EXPORTER_OTLP_ENDPOINT` and an
`OTEL_EXPORTER_OTLP_HEADERS` ingestion key supplied by a Komodo variable,
never committed. Agents would reach it through the `clickstack-wanda` MCP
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
unless the trace was sampled out. Core exports only a share of unmatched Device
Fact consume traces, so a log line from one can name a trace ClickStack does not
hold.

## How traces are shaped

A request that expects a reply stays in one trace: an HTTP Command request
contains Core's dispatch, the Adapter's handler, and the SQLite statements of
both. A JetStream hop starts a new trace with a span link back to the
producer. The Observation an Adapter publishes for a Command therefore appears
in the Command's trace as `adapter.observation.publish`, while Core's
`devices.observation.ingest` is the root of a separate, linked trace. An
Adapter-initiated poll starts its own trace at `adapter.poll`, so the upstream
HTTP calls and Observation publications it makes are children instead of orphan
root traces. Each top-level Automation Run is also its own trace, linked to the
span that admitted it, such as `automations.device_fact.consume`. A Sub-Automation Run stays inside
its parent Run's trace.

Most Device Facts match no Automation, so Core exports only a share of the
`automations.device_fact.consume` traces that matched nothing: one in ten by
default. A consume trace that matched an Automation is always exported, and
Runs are separate traces, so sampling never hides a Run. Set
`telemetry.unmatched_fact_sample_ratio` (flag `--telemetry-unmatched-fact-sample-ratio`,
variable `HEARTHD_TELEMETRY_UNMATCHED_FACT_SAMPLE_RATIO`) from 0 to 1 to change
the share; 1 exports every trace. The consume span records
`hearth.automation.matched` and `hearth.automation.runs_started`.

| Process | Span name | Covers |
| --- | --- | --- |
| Core | `<METHOD> <route>`, such as `POST /v1/entities/:entity_id/commands` | One HTTP request. Records the method, route template, and status. |
| Core | `sqlite <QueryName>` | One sqlc statement, named by its query. Other SQL uses the `database/sql` method, such as `sqlite sql.tx.commit`. |
| Core | `devices.execute_command` | Command validation, persistence, and the caller's wait. |
| Core | `devices.command.await_observation` | An accepted Command's wait for its Observation. Records `hearth.observation.id`, which finds the `devices.observation.ingest` trace that completed it. |
| Core | `nats.command.request`, `nats.function.request`, `nats.notification.request` | Core waiting for an Adapter's reply. |
| Core | `nats.<kind>.handle`, such as `nats.registration.handle` | Core serving an Adapter's request. |
| Core | `devices.observation.ingest`, `devices.entity_event.ingest`, `devices.adapter_health.ingest` | One JetStream message, as a linked root. Records `messaging.message.delivery_attempt` and the acknowledgement decision as `hearth.messaging.settlement` (`ack`, `nak`, or `term`). |
| Core | `automations.device_fact.consume` | One Device Fact admission, as a linked root, with the same delivery attributes. |
| Core | `automations.run`, `automations.step` | One Run, as a linked root, and each of its Steps. The Step that ended a Run carries its outcome and failure code; every Step records `hearth.automation.step.continued`. |
| Core | `tools/call <tool>`, such as `tools/call list_entities` | One MCP tool call, under `POST /mcp` or the Agent's `agent.tool`. Records the tool name and `hearth.outcome`. |
| Core | `agent.turn`, `agent.turn.queue`, `agent.model.generate`, `agent.tool` | One Agent turn, its wait for the conversation, each provider call, and each tool call, native or bridged from MCP. |
| Core | `agent.starter_questions.refresh` | One starter-question pass, with its `agent.model.generate` call. |
| Core | `core.history.prune`, `core.history.prune.module` | One history pruning pass and each module's share of it. |
| Core | `core.startup`, `core.shutdown` | Startup until Core serves HTTP, and shutdown. Each finished stage is a span event with `hearth.stage`. |
| Adapter | `adapter.command.handle`, `adapter.function.handle`, `adapter.notification.handle` | The Adapter handling one request from Core. A rejected Command sets `error.type` to its rejection code without failing the span. |
| Adapter | `adapter.observation.publish`, `adapter.entity_event.publish` | One JetStream publish, including retries. |
| Adapter | `adapter.<kind>.request`, such as `adapter.claim.request` | The Adapter waiting for Core. |
| Adapter | `adapter.poll` | One poll, refresh, or pushed batch whose Observations are published together (PirateWeather, AccuWeather, Levoit, August, Music Assistant, Ecowitt). Records `hearth.poll.trigger` (`initial`, `schedule`, `refresh`, or `push`) and, for polls, `hearth.poll.observations`. Its upstream calls and Session requests are children. |
| Adapter | `adapter.connect` | Establishing one upstream connection (Zigbee2MQTT, Ecowitt, Z-Wave JS, ESPHome). It ends once connected, so work during the connection starts its own traces. Records `hearth.connection.generation` where the Adapter counts generations, and `hearth.device.id` for a connected ESPHome device. |
| Adapter | `adapter.reconcile` | Registering discovered devices (Zigbee2MQTT, Z-Wave JS). Records `hearth.reconcile.discovered`, `hearth.reconcile.registered`, and `hearth.reconcile.rejected` or `hearth.reconcile.isolated`. |
| Adapter | `adapter.discover` | One scheduled ESPHome mDNS browse pass. Records `hearth.discover.found`. |
| Adapter | `adapter.command.write` | One upstream Command write (Zigbee2MQTT, Z-Wave JS, ESPHome), under `adapter.command.handle`. Records `hearth.command.queued_ms`, the wait in the device's Command queue. |
| Adapter | `adapter.homekit.fact.apply`, `adapter.homekit.hap.write`, `adapter.homekit.reload` | The HomeKit bridge applying one Device Fact (a linked root), one batch of HomeKit writes sent to Core as Commands, and one accessory rebuild. |
| Adapter | `HTTP <METHOD>` | One upstream HTTP call. Records the method, host, and status. |

## Attributes and failures

Hearth's own span attributes use the `hearth.` namespace, such as
`hearth.entity.id`, `hearth.command.id`, `hearth.adapter.id`,
`hearth.automation.run.id`, and `hearth.outcome`. Standard OpenTelemetry keys
keep their names, such as `http.route`, `db.query.summary` (the sqlc query
name), `messaging.system`, and `gen_ai.usage.input_tokens`. Log records keep
the field names in the [logging guide](logging.md), such as `entity_id`.

Hearth's operation spans record `hearth.outcome`: Commands, Automation Runs
and the Step that ended one, Agent turns, Adapter cycles, and MCP tool calls.
The value is operation-specific, such as `observed` or `dispatched` for a
Command, `completed` for an Agent turn, `succeeded` for a Run or cycle, and
`accepted` or `rejected` for an Adapter `command.handle`. A Function reply
records its own status, such as `not_executed` or `unknown`, and an
interrupted Automation Run records `interrupted` with its failure code.

Failures that Hearth classifies record a fixed `error.type`, so
`SpanAttributes.error.type:*` finds them; `hearth.outcome=failed` accompanies
it when the operation has no richer value. A cancellation owned by the caller
or by shutdown records `hearth.outcome=cancelled` instead, with no
`error.type` and no Error status. One exception remains: an `agent.tool` call
cancelled by shutdown still records `tool_call_failed` and fails its span.

Only faults the operator must act on set the span's Error status: HTTP 5xx,
transport failures, and internal errors. Modeled outcomes, such as an HTTP
4xx, a rejected Command, a Command that ends without its Observation, or a
modeled MCP failure such as an unknown ID, record `error.type` without
failing the span. An HTTP 4xx uses the status code as its code, and MCP
failures use the tool's failure code. A modeled Command failure uses a
durable status code, such as `upstream_rejected`, `outcome_timeout`, or
`entity_unavailable`; a caller deadline uses `caller_deadline_exceeded`.
Only an unexpected Command failure uses `command_failed` and sets Error
status.

Adapter poll cycles treat throttling, a rejected request or credential, and an
expired session as modeled failures. A Command write whose deadline elapses is
modeled too: Zigbee2MQTT and ESPHome record `command_deadline`, and Z-Wave JS
records `ambiguous_set_value` because the write may have reached the device.
A refused or rejected Z-Wave JS write records `set_value_refused` or
`upstream_rejected`; a Levoit device reported offline records
`device_offline`, and a Music Assistant 4xx poll records its modeled response
code.

Boundary spans carry no `hearth.outcome`: HTTP client spans, SQLite statements,
and NATS client, server, and consumer spans record only `error.type`, with
Error status for the faults above. Some operation spans do not record an
outcome yet either: `agent.model.generate`, `agent.turn.queue`, and
`devices.command.await_observation` when it times out, which records only
`error.type`.

A failed SQLite statement sets `error.type` to `sqlite_busy`,
`sqlite_constraint`, or `sqlite_error` without failing its span, because its
caller's span already reports the fault.

Some work is not traced, to keep traces useful:

- Lease heartbeats, which repeat every lease interval.
- SQLite statements outside a trace, such as outbox relay and scheduler polls,
  and transaction begins, which take microseconds.
- Outbox relays and schedulers.
- Individual MQTT messages, Z-Wave JS and ESPHome frames, and HomeKit
  accessory traffic. Their connection, reconcile, and Command-write cycles are
  traced instead.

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
| `hearth.core.ready` | Core | 1 while runtime dependencies are ready, otherwise 0 with `hearth.readiness.reason`, such as `nats_disconnected` or `health_relay_unavailable`. |
| `hearth.commands`, `hearth.automation.runs`, `hearth.agent.turns` | Core | Finished Commands, Automation Runs, and Agent turns by `hearth.outcome` and, on failure, `error.type`. |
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

To add a span:

- Use the `natswire` helpers (`StartClientSpan`, `StartServerSpan`,
  `StartProducerSpan`, `StartConsumerSpan`, `EndSpan`) at NATS boundaries, so
  trace headers and linking stay consistent.
- For Adapter-initiated work, use the cycle helpers in `sdk/adapter`:
  `StartCycle` starts the span. `EndCycle` ends it with `succeeded` or, given
  a code, `failed` plus `error.type` and Error status. `EndCycleModeled`
  records a modeled failure: `failed` and `error.type`, without Error
  status. `FinishCycle(ctx, span, code, modeled...)` records `cancelled` when
  the caller's context is done, records a modeled failure without Error status
  when `code` is listed in `modeled`, and otherwise treats the code as a
  fault.
- Name it with a fixed dotted literal owned by the module, never a subject or ID.
- Get the tracer from `otel.Tracer("<import path>")`. Never hold a provider:
  `telemetry.Start` installs the global one.
- Wrap new upstream HTTP clients with `telemetry.HTTPTransport`. Add
  `telemetry.WithPropagation()` only for requests to Hearth's own services.
- Test span shape with `go.opentelemetry.io/otel/sdk/trace/tracetest`, as in
  `internal/app/hearthd/tracing_integration_test.go`.