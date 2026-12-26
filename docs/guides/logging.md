# Application logging

**Stderr explains startup and failures. APIs and SQLite hold current state and durable outcomes.**

`hearthd` writes one diagnostic per stderr line. It has no logging flags or JSON output mode, and configuration rejects unknown flags. Supply the selected Agent provider credential through the environment or a supervisor before launch, and keep configuration files private.

For a focused run, build the release binary, copy the example configuration to a private path, and capture stderr outside the repository. Prepare the selected provider credential in the environment first. The example binds loopback and uses `.data/hearthd.db`; edit `http_addr`, `sqlite_path`, household settings, and any `adapters` entries for the run.

```sh
mise run blood-build
cp -n configs/simulator.example.yaml configs/simulator.yaml
log_dir=$(mktemp -d /tmp/hearth-logs.XXXXXX)
printf '%s\n' "$log_dir"
.data/blood-hearthd/bin/hearthd --config configs/simulator.yaml --create 2>"$log_dir/hearthd.log"
```

Add `--create` only when `sqlite_path` names a fresh database. The process runs in the foreground; stop it with Ctrl+C when collection is complete. The managed stack (`mise run simulator-start`) runs the same binary in the background with explicit `kind: simulator` Adapters on a numeric loopback address.

## Structured records and completion events

Startup and assembly diagnostics use the `hearthd: <message>` prefix. Completion events and some boundary diagnostics use `key=value` fields, beginning with `level=` and `event=`. Field values are fixed codes, canonical IDs, counts, or booleans, not free-form error text.

The five durable completion events are `command.completed`, `automation.run_completed`, `function.invocation_completed`, `notification.attempt_completed`, and `agent.turn_completed`. Their exact fields, allowed statuses, and counters are in [Telemetry](telemetry.md#completion-events). Each writes one Info line after its terminal state commits, only for rows the transaction changed. The owning module supplies the committed record to its transaction completion hook. A rollback, failed commit, or idempotent replay writes no completion event.

The Agent service owns `agent.turn_completed` because a live turn has no durable row. It reports `completed`, `failed`, or `cancelled` on every path. Failure metadata is on that event as `stage` and `failure_code`. Provider, tool, and persistence error text never appears in the record.

A retained row that cannot map into a completion report does not fail its commit. The hook skips that report and writes:

```text
level=WARN event=completion.report_skipped error_code=completion_report_skipped
```

When telemetry is enabled, completion lines append `trace_id` and `span_id` fields. The same record is queued as an OTLP log entry. With telemetry off, the line omits trace fields and no log entry is queued. `completion.report_skipped` has no trace or span context.

Plain diagnostics mark boundaries that have no completion event. Examples include:

```text
hearthd: ready
hearthd: event=core.history_prune_failed error_code=history_prune_failed module=<module>
level=ERROR event=dashboard.http_internal_failure operation=<operation> stage=service error_code=internal_error error_type=<kind>
hearthd: automation admission gap: <reason> receive_order=<order> fact_id=<fact_id>
```

`hearthd: ready` prints after startup recovery and provider startup succeed and before the main serving loop. It proves neither Adapter health nor a physical outcome. A pruning failure logs `core.history_prune_failed` with the failing owner. A dashboard internal fault logs `dashboard.http_internal_failure` before returning a safe 500 problem.

## Find startup and failure evidence

Use the printed log directory in a second shell and filter by `event`, canonical IDs, and fixed codes. Do not paste credentials, provider payloads, or full configuration into a search query or report.

```sh
log_dir=/tmp/hearth-logs.REPLACE
grep 'event=command.completed' "$log_dir/hearthd.log"
grep 'event=completion.report_skipped' "$log_dir/hearthd.log"
grep 'command_id=cmd_...' "$log_dir/hearthd.log"
grep -E 'event=(automation.run_completed|function.invocation_completed|notification.attempt_completed|agent.turn_completed)' "$log_dir/hearthd.log"
grep -E 'event=(core.history_prune_failed|dashboard.http_internal_failure)' "$log_dir/hearthd.log"
```

For the current field lists, read the owning definitions in [outcomes.blood](../../blood/hearthd/src/telemetry/outcomes.blood), [terminal.blood](../../blood/hearthd/src/telemetry/terminal.blood), and [reasons.blood](../../blood/hearthd/src/telemetry/reasons.blood). Completion field validation rejects unknown statuses, noncanonical IDs, and private code text; it never echoes the rejected value.

Completion fields use `duration_ms` as whole milliseconds from committed timestamps. Backward timestamps clamp the duration to zero, and partial milliseconds truncate. Absent optional fields are omitted instead of written empty.

## Use APIs for outcomes and health

Use read APIs and SQLite evidence for current facts and durable outcomes. These examples do not submit Commands or Notifications:

```sh
curl http://127.0.0.1:8080/healthz
curl -i http://127.0.0.1:8080/readyz
curl 'http://127.0.0.1:8080/v1/entities?units=canonical'
curl 'http://127.0.0.1:8080/v1/entities/ent_.../events?limit=50'
curl 'http://127.0.0.1:8080/v1/entities/ent_.../state/history?disposition=all'
curl http://127.0.0.1:8080/v1/commands/cmd_...
curl http://127.0.0.1:8080/v1/automations/aut_.../history
curl http://127.0.0.1:8080/v1/adapters
```

`/healthz` returns `{"status":"ok"}` while the process serves requests. `/readyz` returns `{"status":"ready"}` with 200 while Core can serve work and `{"status":"not_ready"}` with 503 during startup, drain, or after a dispatch failure. Readiness does not promise Adapter health, upstream reachability, or report progress. Use `/v1/adapters` and Entity reads for those separate states.

A Command proves a completed attempt, not physical truth. Acceptance is not satisfaction: only a committed linked Observation satisfies an observed Command, while a dispatched Operation completes on durable acceptance without writing State. `command.completed` follows the terminal commit. If a retained terminal Command cannot be mapped for reporting, its row remains in `/v1/commands/{command_id}` and SQLite, and `completion.report_skipped` explains the missing event.

Entity Event history records accepted and rejected reports and never State. A rejection retains a fixed disposition code rather than raw content. Missing history does not prove that no physical event happened, and clock skew is diagnostic rather than a rejection reason. See [Entity Event durable history](../architecture/architecture.md#entity-event-durable-history).

Automation history provides immutable snapshots, Runs, Skips, and Command links. Startup recovery reports each interrupted unfinished Run as its own `automation.run_completed` with status `interrupted`; there is no aggregate interruption event. Missed schedule occurrences have no history or replay, and no-match ticks have no per-second logs. A Device Fact whose Automation admission fails after the Devices commit logs `automation admission gap` and is not retried or replayed. During drain, suppressed automatic triggers log their count, receive order, and Fact ID. See [schedules](../reference/automation-schedules.md) and [Automation history](../architecture/architecture.md#automation-and-agent).

Logs cannot reconstruct external delivery or replace durable evidence. The in-process writer consumes each committed Device Fact once and never retains it for replay. A crash after the Devices commit can therefore lose the Automation trigger while the accepted reading or Event remains durable.

Logs are best-effort diagnostics, not authoritative State, durable evidence, or proof of physical causation. A crash after commit can lose a record. APIs and SQLite remain the sources of truth. No complete teardown sequence is promised.

## Shared conventions

- Use whole, stable, lower-case dotted `event` names. Emit a completion event only through the owning module's post-commit reporting hook, once per changed durable record, from that record's status and fixed code. Do not classify outcomes again in a worker, handler, or exporter. The Agent service owns live `agent.turn_completed`.
- Keep fields flat, unique, and typed. Use canonical IDs, fixed codes, counts, and booleans. Omit unknown fields. Use integer milliseconds for `duration_ms` rather than a formatted duration string.
- Do not add logging-only health snapshots, retry counters, warned-class sets, recovery flags, timing loops, or ordering channels. Telemetry keeps its own bounded export queues, drop counter, and session metadata; logging never adds work to a request or commit path.
- Never log credentials, credential paths or contents, authorization headers, token values, full configuration, upstream URLs, request or response bodies, raw envelopes, Command parameters, State values, or SQLite row contents. Success and failure records carry canonical IDs, route templates, and allowlisted codes instead.
- Unknown error strings can contain secrets or rejected input. Log a fixed safe code and safe metadata, not the raw error. Do not add regex redaction. Completion mapping validates IDs, statuses, and code allowlists before reporting; invalid metadata is skipped and recorded only as `completion.report_skipped`.

Logs still contain household identity metadata, including canonical Entity and Device IDs, route templates, and conversation IDs. Keep captures outside the repository and review them before sharing. When telemetry is enabled, completion records are also sent to the configured Collector; see [Telemetry](telemetry.md) for export settings, limits, and redaction. Log rotation and HTTP access logging are outside `hearthd`.
