# Keep retention in the Collector, outcomes in completion events, and time in spans

This decision amends ADR 0030's process pipeline. ADR 0030's statement that the
standard `OTEL_*` environment variables are the only telemetry configuration
holds again: the in-process root filter, the unmatched-fact sampler with its
`telemetry.unmatched_fact_sample_ratio` setting, and the processor that copied
a log record's `event` field into an OTel EventName are removed. Every process
exports every span, every log record at its log level, and every metric over
OTLP, and ClickStack's Collector decides what it retains from the versioned
[`deployments/clickstack/otel/custom.config.yaml`](../../deployments/clickstack/otel/custom.config.yaml),
mounted through `CUSTOM_OTELCOL_CONFIG_FILE`. Retention lives in the Collector;
outcomes are domain completion events; spans measure time.

## Decision

Telemetry follows four rules:

- **Spans measure time.** A domain span carries canonical IDs and the few facts
  its catalog names. `error.type` and Error status appear only at a transport
  or system boundary (HTTP, SQLite, NATS, MCP, or the model provider), using
  that boundary's own code. No span carries a domain outcome attribute, and a
  domain span never sets a status.
- **Completion events record outcomes.** After its terminal state commits, each
  durable operation emits exactly one Info `*.completed` event built from the
  committed record: canonical IDs, the domain's own status, its own
  `failure_code` or `reason_code`, and `duration_ms`. The same hook increments
  one counter per operation. Fault diagnostics stay as separate Error events.
- **Gauges report state.** Backlogs, readiness, ingest lag, database wait, and
  runtime are metrics rather than repeated spans or log lines.
- **The Collector decides retention.** ClickStack's Collector tail-samples
  traces after they end. It keeps every trace with an Error span; every
  `automations.device_fact.consume` root that matched an Automation, started a
  Run, was not acknowledged, or was redelivered; one in ten of the remaining
  consume roots; and every other trace. The decision waits 15 seconds and is
  bounded by `num_traces`.

## Trade-offs

- A best-effort outcome record over a second copy of domain classification,
  because completion events are logs: a crash after commit can lose a record,
  while SQLite and the APIs stay the source of truth. The same hook's counter
  keeps health monitoring independent of the log level and log exporter.
- A 15-second delay on every trace over immediate visibility, because tail
  sampling must see all of a trace's spans before deciding.
- Versioned Collector configuration over a Hearth setting, because retention is
  an operator's or backend's concern and Hearth had to keep an in-process
  sampler in step with its span names.
- One Collector instance for all of a trace's spans over horizontal scaling,
  because a tail-sampling decision cannot see spans that reached another
  instance.

## Consequences

Queries find completion events by `LogAttributes['event']`, with no EventName
mapping to maintain. A deployment that changes retention edits the tracked
config and restarts the Collector; there is no hot reload, and an invalid file
stops the Collector from starting. The local simulator stack mounts the same
file and exports only while its ClickStack ingestion key exists. Outcome tiles
and alerts read the completion counters, so they do not depend on Info-level
log export; the completion events themselves remain best-effort logs. See the
[telemetry guide](../guides/telemetry.md).
