---
name: inspect-hearth-traces
description: Find where a slow Hearth operation spent its time using OpenTelemetry traces in Jaeger. Use for latency, slow Commands, Automation Runs, Agent turns, dashboard requests, or Adapter round trips, locally or on wanda.
---

# Inspect Hearth traces

Answer one latency question with a named culprit span: which span, in which
process, held the time, and why its self time or wait is long. The
[tracing guide](../../../docs/guides/tracing.md) is the source of truth for span
names, attributes, and what is not traced.

## 1. Choose the Jaeger

- **Worktree:** run `mise run jaeger-start`, then `mise run simulator-start`.
  The `hearth-jaeger` MCP server loads in a new OpenCode session started in
  that worktree.
- **wanda:** use the `hearth-jaeger-wanda` MCP server from the global OpenCode
  config. Production traces hold household identity metadata: quote span names,
  IDs, and durations in answers, never raw span dumps.

If the MCP server is missing, query the same Jaeger over HTTP:
`curl 'http://<host>:<port>/api/v3/traces?query.service_name=hearthd&query.start_time_min=<RFC3339>'`.

Done when `get_services` lists `hearthd`, plus the Adapter or `hearth-simulator`
the question involves. A missing service means that process exports nothing:
check its `OTEL_EXPORTER_OTLP_ENDPOINT` before going further.

## 2. Find the trace

Call `read_skill` with `SKILL.md` once for Jaeger's own analysis playbooks.
Then search by the entry point of the slow operation:

| Operation | Search |
| --- | --- |
| HTTP or dashboard request | `service_name=hearthd`, span `<METHOD> <route>` |
| Command | span `devices.execute_command`, attribute `command_id` |
| Automation Run | span `automations.run`, attribute `run_id` or `automation_id` |
| Agent turn | span `agent.turn`, attribute `conversation_id` |
| Adapter upstream | the Adapter's service, span `HTTP <METHOD>` |
| Log line with `trace_id` | that trace ID directly |

Sort candidates by duration and take the slowest one that matches the reported
time. Done when you hold one trace ID whose duration explains the complaint.

## 3. Locate the time

1. `get_critical_path` names the spans that set the total duration. Start with
   the segment that has the largest self time.
2. `get_trace_topology` shows where that span sits, with its parents and
   siblings.
3. `get_span_details` gives attributes and status for at most a few suspect
   spans.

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
  Observation in a separate trace. Follow the span link from the
  `devices.observation.ingest` trace that links to it.

Done when one span, or one repeated pattern, accounts for most of the slow
duration and you can name its owner from the guide's span table.

## 4. Report

State the trace ID, the total duration, the culprit span with its duration and
share of the total, and the owning code path. Name what the traces cannot show,
such as an untraced upstream, rather than guessing inside it.