---
name: inspect-hearth-telemetry
description: Find where a slow or failing Hearth operation spent its time using OpenTelemetry traces and logs in ClickStack. Use for latency, slow Commands, Automation Runs, Agent turns, dashboard requests, Adapter round trips, or errors to correlate with their trace, locally or on wanda.
---

# Inspect Hearth telemetry

Answer one question with a named culprit: which span, in which process, held
the time or failed, and what its logs say. The
[telemetry guide](../../../docs/guides/telemetry.md) is the source of truth for
span names, attributes, and what is not traced.

## 1. Choose the ClickStack

- **Worktree:** run `mise run clickstack-start`, then `mise run simulator-start`.
  The `hearth-clickstack` MCP server loads in a new OpenCode session started in
  that worktree.
- **wanda:** use the `clickstack-wanda` MCP server from the global OpenCode
  config. Production telemetry holds household identity metadata: quote span
  names, IDs, durations, and log events in answers, never raw row dumps.

Call `clickstack_list_sources` and keep the IDs of the `Traces` and `Logs`
sources. Done when a search of the trace source returns `ServiceName:"hearthd"`
rows, plus the Adapter or `hearth-simulator` the question involves. A missing
service means that process exports nothing: check its
`OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_EXPORTER_OTLP_HEADERS` first.

## 2. Find the trace

Pick the entry point of the slow or failing operation:

| Operation | Trace filter (Lucene) |
| --- | --- |
| HTTP or dashboard request | `ServiceName:"hearthd" AND SpanName:"<METHOD> <route>"` |
| Command | `SpanName:"devices.execute_command" AND SpanAttributes.hearth.command.id:"cmd_…"` |
| Automation Run | `SpanName:"automations.run" AND SpanAttributes.hearth.automation.run.id:"arn_…"` |
| MCP tool call | `SpanName:"tools/call <tool>"`, such as `tools/call execute_entity_command` |
| Agent turn | `SpanName:"agent.turn" AND SpanAttributes.hearth.agent.conversation.id:"…"` |
| Adapter upstream | `ServiceName:"hearth-adapter-…" AND SpanName:"HTTP GET"` |
| Error log line | search the Logs source, then use the row's `TraceId` |

Call `clickstack_trace_waterfall` with that filter as `pickFilter`, and
`pickBy: "slowest"` for latency or `"first_error"` for failures. Done when you
hold one trace whose duration or error explains the complaint.

## 3. Locate the time

1. Read the waterfall's span tree, then its inlined `logs[]`: each log row
   carries the span that wrote it.
2. For a recurring slowness, call `clickstack_trace_top_time_consuming_ops`
   with `parentFilter` set to the entry span, such as
   `SpanName = 'devices.execute_command'`, to rank child operations across many
   traces.

Read the spans with these meanings:

- **`nats.*.request` much longer than its child `adapter.*.handle`:** the time
  went to NATS delivery or to the Adapter's admission queue.
- **`adapter.command.handle` long:** the Adapter's handler or its upstream. Look
  for `HTTP <METHOD>` children. MQTT, Z-Wave JS, ESPHome, and HomeKit
  upstreams have no spans, so their time shows as handler self time.
- **A gap before the first `sqlite` child:** Core holds one SQLite connection,
  so the gap is time spent waiting for it while other work holds it.
- **Many short `sqlite` children:** a per-row query loop. Count them.
- **`agent.model.generate` long:** provider latency. Token attributes show the
  prompt size.
- **A trace that ends at `adapter.observation.publish`:** Core ingests the
  Observation in a separate trace. Search for `devices.observation.ingest`
  around the same time with the same `hearth.entity.id`.

Done when one span, or one repeated pattern, accounts for most of the slow
duration or carries the failure, and you can name its owner from the guide's
span table.

## 4. Report

State the trace ID, the total duration, the culprit span with its duration and
share of the total, the log events that explain it, and the owning code path.
Name what telemetry cannot show, such as an untraced upstream, rather than
guessing inside it.