---
name: inspect-hearth-telemetry
description: Find where a slow or failing Hearth operation spent its time, or whether Hearth is healthy, using OpenTelemetry traces, logs, and metrics in ClickStack. Use for latency, slow Commands, Automation Runs, Agent turns, dashboard requests, Adapter round trips, health checks, or errors to correlate with their trace, locally or on wanda.
---

# Inspect Hearth telemetry

Answer one question with a named culprit: which span, in which process, held
the time or failed, and what its logs say. The
[telemetry guide](../../../docs/guides/telemetry.md) is the source of truth for
span names, attributes, metrics, and what is not traced.

## 1. Choose the ClickStack and the window

- **Worktree:** run `mise run clickstack-start`, then `mise run simulator-start`.
  The `hearth-clickstack` MCP server loads in a new OpenCode session started in
  that worktree. The simulator daemons export only while the ingestion-key
  file exists, so starting them without ClickStack leaves telemetry off.
- **wanda:** after the wanda-stacks change lands, use the `clickstack-wanda`
  MCP server from the global OpenCode config; the intended deployment keeps 7
  days of telemetry. Once live, production telemetry holds household identity
  metadata: quote span names, IDs, durations, and log events in answers, never
  raw row dumps.

Call `clickstack_list_sources` and keep the IDs of the `Traces`, `Logs`, and
`Metrics` sources.

Set an explicit time window on every query: the incident time the user gave,
padded by 15 minutes on each side, or the last hour when they gave none. Say
which window you used. A query without a window answers about the wrong time.

Check freshness before trusting an empty result: in the window, the newest
`Timestamp` per `ServiceName` on the trace source shows which processes are
exporting. A missing or stale service means that process exports nothing:
check its `OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_EXPORTER_OTLP_HEADERS` first.

## 2. Triage health (for "is Hearth healthy?" or no named operation)

1. Call `clickstack_service_health` with `spanKind: "all"`. The default covers
   only server spans and misses client, producer, and consumer spans, including
   Adapter HTTP and publish spans and Runs.
2. Count boundary faults by `ServiceName` and `SpanName` with the filter
   `StatusCode:"Error"`, then every boundary code, including a modeled one such
   as a 4xx, with `SpanAttributes.error.type:*`. Error status appears only at a
   transport or system boundary; a failed SQLite statement records only
   `error.type`. A rejected domain operation is not a span fault. Add p95
   `Duration` by `SpanName` to find the operation that regressed.
3. Read the state metrics, or open the `Hearth health` dashboard:
   `hearth.core.ready` with `hearth.readiness.reason`, `hearth.adapter.health`,
   `hearth.outbox.oldest_age`, `hearth.nats.consumer.pending`,
   `hearth.ingest.lag`, and the outcome counters `hearth.commands`,
   `hearth.automation.runs`, `hearth.function.invocations`,
   `hearth.notification.attempts`, and `hearth.agent.turns`, grouped by
   `hearth.status` and the failure or reason code.

Done when you can say healthy, or name the failing operation, metric, or
Adapter and continue at step 3 from its completion event, counter, or entry
span.

## 3. Find the trace

Pick the start that matches the question. An outcome question starts from the
completion event in Logs, or from its counter, and then follows the event's
`TraceId`. Query Logs with `clickstack_search` and `whereLanguage: "sql"`. A
latency question starts on the operation's span in Traces.

| Operation | Start |
| --- | --- |
| Command outcome | Logs (SQL): `LogAttributes['event'] = 'command.completed' AND LogAttributes['command_id'] = 'cmd_…'` |
| Command latency | Traces (Lucene): `SpanName:"devices.execute_command" AND SpanAttributes.hearth.command.id:"cmd_…"` |
| Automation Run outcome | Logs (SQL): `LogAttributes['event'] = 'automation.run_completed' AND LogAttributes['run_id'] = 'arn_…'` |
| Automation Run latency | Traces (Lucene): `SpanName:"automations.run" AND SpanAttributes.hearth.automation.run.id:"arn_…"` |
| Function invocation outcome | Logs (SQL): `LogAttributes['event'] = 'function.invocation_completed' AND LogAttributes['invocation_id'] = 'afi_…'` |
| Notification attempt outcome | Logs (SQL): `LogAttributes['event'] = 'notification.attempt_completed' AND LogAttributes['attempt_id'] = 'ntf_…'` |
| Agent turn outcome | Logs (SQL): `LogAttributes['event'] = 'agent.turn_completed' AND LogAttributes['conversation_id'] = 'aconv_…'` |
| Agent turn latency | Traces (Lucene): `SpanName:"agent.turn" AND SpanAttributes.hearth.agent.conversation.id:"…"` |
| HTTP or dashboard request | Traces (Lucene): `ServiceName:"hearthd" AND SpanName:"<METHOD> <route>"` |
| MCP tool call | Traces (Lucene): `SpanName:"tools/call <tool>"`, such as `tools/call execute_entity_command` |
| Adapter handling a Core request | Traces (Lucene): `ServiceName:"hearth-adapter-…" AND SpanName:("adapter.command.handle" OR "adapter.function.handle" OR "adapter.notification.handle")` |
| Boundary failure | Traces (Lucene): `SpanAttributes.error.type:*`, narrowed by `ServiceName` or `SpanName` |
| Error log line | `clickstack_search` on the Logs source with `columns: "Timestamp, ServiceName, SeverityText, Body, TraceId, SpanId"`, then use the row's `TraceId` |

For a completion event, pass the trace source's `sourceId` and the row's
`TraceId` to `clickstack_trace_waterfall` as `traceId`. For a span filter,
pass the same `sourceId` and the filter as `pickFilter`, with
`pickFilterLanguage: "sql"` when it uses SQL, and `pickBy: "slowest"` for
latency or `"first_error"` for failures. Use the window from step 1. Done when you hold one trace whose duration or error explains the
complaint.

Some work continues in a linked trace rather than as a child:

- A top-level `automations.run` is its own trace, linked to the
  `automations.device_fact.consume` span that admitted it.
- A Command's `devices.command.await_observation` records
  `hearth.observation.id`; search `devices.observation.ingest` with that ID to
  find the trace that completed it.
- ClickStack's Collector keeps only a share of `automations.device_fact.consume`
  traces that matched no Automation, so a missing unmatched consume trace is
  expected, including when a log row's `TraceId` names it. A kept trace can
  appear about 15 seconds late while the Collector's decision waits.

## 4. Locate the time

1. Read the waterfall's span tree, then its inlined `logs[]`: each log row
   carries the span that wrote it.
2. For a recurring slowness, call `clickstack_trace_top_time_consuming_ops`
   with `parentFilter` set to the entry span, such as
   `SpanName = 'devices.execute_command'`, to rank child operations across many
   traces.

A domain span never carries an outcome or Error status; the completion event
holds the status, the failure or reason code, and `duration_ms`. Read the spans
with these meanings:

- **`nats.*.request` much longer than its child `adapter.*.handle`:** the time
  went to NATS delivery or to the Adapter's admission queue.
- **`adapter.command.handle` long:** the Adapter's handler or its upstream.
  Look for `HTTP <METHOD>` children. Adapter work outside a Core request has
  no poll parent: it appears as a root `HTTP <METHOD>` span.
- **`devices.command.await_observation` long:** the device or the Adapter was
  slow to report the new State; the linked ingest trace shows Core's share.
- **A gap before the first `sqlite` child:** Core holds one SQLite connection,
  so the gap is time spent waiting for it while other work holds it, such as
  `core.history.prune`.
- **Many short `sqlite` children:** a per-row query loop. Count them.
- **`agent.turn.queue` long:** another turn held the conversation.
- **`agent.model.generate` long:** provider latency. Token attributes show the
  prompt size.
- **A consumer span with `hearth.messaging.settlement` `nak` and a high
  `messaging.message.delivery_attempt`:** the message is being redelivered.

Done when one span, or one repeated pattern, accounts for most of the slow
duration or carries the failure, and you can name its owner from the guide's
span table.

## 5. Report

State the window, the completion event or counter that establishes the
outcome, the trace ID, the total duration, the culprit span with its duration
and share of the total, the log events that explain it, and the owning code
path. Name what telemetry cannot show, such as an untraced upstream, rather
than guessing inside it.