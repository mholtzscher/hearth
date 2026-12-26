---
name: inspect-hearth-telemetry
description: Find why a Hearth operation was slow or failed, or whether Hearth is healthy, using OpenTelemetry traces, logs, and metrics in ClickStack. Use for Commands, Automation Runs, Agent turns, Function invocations, notification attempts, HTTP requests, readiness, or Adapter health in the single hearthd service, locally or on wanda.
---

# Inspect Hearth telemetry

Answer one question: which operation failed or took the time, which emitted span, completion event, or counter covers it, and what the logs say. `hearthd` is the only telemetry service. All Adapters run inside it, and there are no spans for work inside an operation. Read the [telemetry guide](../../../docs/guides/telemetry.md) for deployment and retention.

## Know what the telemetry contains

- **HTTP server spans:** one `<METHOD> <route>` span per non-probe HTTP request, with `http.request.method`, `http.route`, and `http.response.status_code`. Probe routes `/healthz` and `/readyz` start no span; unmatched paths use route `/*`. A request with status 5xx or a failed response write (status 0) has Error status; 4xx stays non-Error and keeps its status code.
- **Completion spans:** one Internal span per committed terminal operation, named and keyed below. They are emitted after commit, never have Error status, and have no child spans. Their start is reconstructed from the committed `duration_ms` (or equals the completion time when it is absent), so they show total operation time only.
- **Trace context:** HTTP spans continue a strict lowercase W3C `traceparent` version `00` header and follow its sampled flag when the sampler is parent-based; a malformed header is ignored and starts a root trace. A completion span becomes a child of a request context only when that context was registered for the operation ID, and that correlation is consumed once; otherwise it is a root trace. Exported logs keep the context even when the sampler drops the span.
- **Logs:** completion events are Info records with `event` as a log attribute (`LogAttributes['event']`), no body, and no EventName. A terminal record that cannot be mapped emits the Warn event `completion.report_skipped` with `error_code=completion_report_skipped` and no trace context. Those two kinds are the only exported logs: there are no Error-severity records, stderr lines outside them are not exported, and exporter failures emit no logs.
- **Metrics:** the five outcome counters below; `hearth.core.ready` (1 or 0) with `hearth.readiness.reason` equal to `ready` or `not_ready`; and one-hot `hearth.adapter.health` gauges with `hearth.adapter.id` and `hearth.adapter.health.status` in `healthy`, `unhealthy`, or `unknown`. `hearth.telemetry.dropped` counts records dropped when the bounded 256-entry log or span buffer is full. `hearth.telemetry.export.failures` is a cumulative counter with no labels (unit `{failure}`) that increments on failed OTLP POSTs; it is visible only when a later metrics export succeeds.
- **Failures:** a failed domain operation is reported in its completion event `status` and failure or reason code and in the matching counter, not as a span fault. Failed spans have OTLP Error status only. No `error.type` attribute is emitted.

The resource carries `service.name` (default `hearthd`, overridable with `OTEL_SERVICE_NAME`), `service.instance.id`, `service.version`, and `host.name` when a hostname is available.

## 1. Choose the ClickStack and window

- **Worktree:** run `mise run clickstack-start`, then start the workload you inspect with its OTLP endpoint and ingestion-key headers. The `hearth-clickstack` MCP server loads in a new OpenCode session started in that worktree. Telemetry is off when `OTEL_EXPORTER_OTLP_ENDPOINT` and `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT` are unset, or when `OTEL_SDK_DISABLED=true`.
- **wanda:** after the wanda-stacks change lands, use the `clickstack-wanda` MCP server from the global OpenCode config; the intended deployment keeps 7 days of telemetry. Once live, production telemetry holds household identity metadata: quote span names, IDs, durations, and log events in answers, never raw row dumps.

Call `clickstack_list_sources` and keep the IDs of the `Traces`, `Logs`, and `Metrics` sources.

Set an explicit time window on every query: the incident time the user gave, padded by 15 minutes on each side, or the last hour when they gave none. Say which window you used. A query without a window answers about the wrong time.

Check freshness before trusting an empty result. In the window, the newest `Timestamp` per `ServiceName` on the trace source should show `hearthd` (or the `OTEL_SERVICE_NAME` override). A missing or stale service means that process exports nothing: check `OTEL_EXPORTER_OTLP_ENDPOINT` or `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT`, `OTEL_EXPORTER_OTLP_HEADERS`, `OTEL_SDK_DISABLED`, `OTEL_TRACES_SAMPLER`, and the `OTEL_LOGS_EXPORTER` or `OTEL_METRICS_EXPORTER` switches. If only a traces endpoint is set, logs and metrics default to `http://localhost:4318/v1/logs` and `/v1/metrics` unless set explicitly.

The versioned Collector config keeps every trace with no tail-sampling wait, so a missing trace is not a Collector sampling decision; check the sampler, exporter settings, `hearth.telemetry.dropped`, and `hearth.telemetry.export.failures` (visible only after a metrics export succeeds).

## 2. Triage health

1. Call `clickstack_service_health` with `spanKind: "all"`. The default covers only server spans and misses Internal completion spans.
2. Count span faults by `ServiceName` and `SpanName` with filter `StatusCode:"Error"` (saved search `Span faults`: HTTP 5xx or a failed response write), then add p95 `Duration` by `SpanName`. Only HTTP server spans can be Error. A failed Command, Run, invocation, attempt, or turn appears in its completion event and counter, not as a span fault.
3. Read the gauges and counters, or open the `Hearth health` dashboard: `hearth.core.ready` with `hearth.readiness.reason`, `hearth.adapter.health` by adapter and status, and the five outcome counters by `hearth.status` and the failure or reason code. Check `hearth.telemetry.dropped` for gaps caused by buffer saturation.

Done when you can say healthy, or name the failing operation, metric, or Adapter and continue at step 3 from its completion event, counter, or HTTP span.

## 3. Find the trace

Pick the start that matches the question. An outcome question starts from the completion event in Logs, or from its counter, and then follows the event's `TraceId`. Query Logs with `clickstack_search` and `whereLanguage: "sql"`. A latency question starts on the operation's span in Traces.

| Operation | Outcome start (Logs, SQL) | Latency start (Traces, Lucene) |
| --- | --- | --- |
| Command | `LogAttributes['event'] = 'command.completed' AND LogAttributes['command_id'] = 'cmd_…'` | `SpanName:"devices.execute_command" AND SpanAttributes.hearth.command.id:"cmd_…"` |
| Automation Run | `LogAttributes['event'] = 'automation.run_completed' AND LogAttributes['run_id'] = 'arn_…'` | `SpanName:"automations.run" AND SpanAttributes.hearth.automation.run.id:"arn_…"` |
| Function invocation | `LogAttributes['event'] = 'function.invocation_completed' AND LogAttributes['invocation_id'] = 'afi_…'` | `SpanName:"functions.invocation" AND SpanAttributes.hearth.function.invocation.id:"afi_…"` |
| Notification attempt | `LogAttributes['event'] = 'notification.attempt_completed' AND LogAttributes['attempt_id'] = 'ntf_…'` | `SpanName:"notifications.attempt" AND SpanAttributes.hearth.notification.attempt.id:"ntf_…"` |
| Agent turn | `LogAttributes['event'] = 'agent.turn_completed' AND LogAttributes['conversation_id'] = 'aconv_…'` | `SpanName:"agent.turn" AND SpanAttributes.hearth.agent.conversation.id:"…"` |
| HTTP request | — | `ServiceName:"hearthd" AND SpanName:"<METHOD> <route>"`, such as `POST /v1/entities/:entity_id/commands`; unmatched requests use `/*` |
| Span fault | — | `StatusCode:"Error"` (HTTP 5xx or failed response write; saved search `Span faults`), narrowed by `SpanName` |
| Completion reporting gap | `LogAttributes['event'] = 'completion.report_skipped'` (Warn, no trace; saved search `Completion reporting gaps`) | — |

Completion events, counters, and spans come from one committed record:

- **Command:** event `command.completed` with `command_id`, `entity_id`, `status`, optional `failure_code`, and optional `duration_ms`; counter `hearth.commands` (unit `{command}`, attributes `hearth.status` and optional `hearth.failure_code`); span `devices.execute_command` with `hearth.command.id` and `hearth.entity.id`.
- **Automation Run:** event `automation.run_completed` with `run_id`, `automation_id`, optional `parent_run_id`, `status`, optional `failure_code`, and optional `duration_ms`; counter `hearth.automation.runs` (unit `{run}`, attributes `hearth.status` and optional `hearth.failure_code`); span `automations.run` with `hearth.automation.id` and `hearth.automation.run.id`.
- **Function invocation:** event `function.invocation_completed` with `invocation_id`, `status`, optional `reason_code`, and optional `duration_ms`; counter `hearth.function.invocations` (unit `{invocation}`, attributes `hearth.status` and optional `hearth.reason_code`); span `functions.invocation` with `hearth.function.invocation.id`.
- **Notification attempt:** event `notification.attempt_completed` with `attempt_id`, `status`, optional `reason_code`, and optional `duration_ms`; counter `hearth.notification.attempts` (unit `{attempt}`, attributes `hearth.status` and optional `hearth.reason_code`); span `notifications.attempt` with `hearth.notification.attempt.id`.
- **Agent turn:** event `agent.turn_completed` with `conversation_id`, `status`, `stage` and `failure_code` on failure, optional `duration_ms`, `input_tokens`, and `output_tokens`; counter `hearth.agent.turns` (unit `{turn}`, attributes `hearth.status` and optional `hearth.failure_code`); span `agent.turn` with `hearth.agent.conversation.id`. Agent turns are live reports, not durable records.

Counters carry no operation IDs, so they cannot locate one record; use Logs or Traces for that.

For a completion event, pass the trace source's `sourceId` and the row's `TraceId` to `clickstack_trace_waterfall` as `traceId`. For a span filter, pass the same `sourceId` and the filter as `pickFilter`, with `pickFilterLanguage: "sql"` when it uses SQL, and `pickBy: "slowest"` for latency or `"first_error"` for failures. Use the window from step 1. Done when you hold one trace whose durations or status explain the complaint, or establish that only a completion event or counter exists.

The ClickStack deployment's saved searches are `Span faults` (`StatusCode = 'Error'`: HTTP 5xx or a failed response write), `Completion reporting gaps` (Warn `completion.report_skipped`, no trace), `Automation runs`, `Command traces`, and `Agent turns`. The `Failed spans` and `Error logs` searches are retired; do not use their legacy filters. No `error.type` attribute is emitted, and completion events are Info or Warn, so there are no Error-severity log rows.

## 4. Locate the time

1. Read the waterfall's span tree, then its inlined `logs[]`: each log row carries the span that wrote it.
2. For a recurring pattern, call `clickstack_trace_top_time_consuming_ops` with `parentFilter` set to an entry span such as `SpanName = 'GET /v1/entities'`. Expect only a completion span as a child when a request continued into a deferred operation; completion spans have no deeper children.

Use the spans and events to assign only the time they cover:

- **`<METHOD> <route>` long:** time went to request handling through the response. It includes synchronous work and the response write path. There are no child spans for Adapter, Device, storage, provider, MCP tool, or Automation Step work, so the trace cannot split this time further.
- **`devices.execute_command` long:** total recorded Command duration; the completion event holds `status` and `failure_code`. No Adapter or Device span shows the phases inside it.
- **`automations.run` long:** total committed Run duration; the completion event holds `run_id`, `automation_id`, `parent_run_id`, `status`, and `failure_code`. There are no Step spans.
- **`functions.invocation` or `notifications.attempt` long:** total committed invocation or attempt duration; the completion event holds the failure or reason code. Provider work is not traced.
- **`agent.turn` long:** live turn duration when `duration_ms` is present. The completion event's `stage` and `failure_code` name the failed phase, such as history, queue, deadline, model, tool, persist, or runner; model and tool calls have no spans.
- **Completion duration much longer than the HTTP span, or a root completion:** the operation continued after the response or started outside that request. Compare the event's `duration_ms` with the HTTP span duration; do not attribute the difference to a component without evidence.
- **Completion event with a `TraceId` but no span:** the sampler dropped the span, trace export failed, or the span buffer dropped it; logs and spans export on separate paths. `completion.report_skipped` means the terminal record could not be mapped; check `hearth.telemetry.dropped` for buffer loss and `hearth.telemetry.export.failures` for failed exports after a later metrics export succeeds.

Done when the available span or completion record accounts for the reported duration or failure, and you can state which work is not visible.

## 5. Report

State the window, the completion event or counter that establishes the outcome, the trace ID, the total duration, each available span with its duration and share, the log events that explain it, and the owning subsystem. Name what telemetry cannot show, such as Adapter, Device, provider, MCP tool, or Automation Step internals, a sampler-dropped span, or a dropped record, rather than guessing inside it.
