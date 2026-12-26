# Adapters

Adapter management reads and retirement are available over HTTP and MCP. The
native `hearthd` process owns the configured Adapter instances and starts one
runtime generation per instance. Adapters use the shared Blood SDK for
registration, reports, health, availability, destinations and Function catalogs.
See [Adapter Functions](adapter-functions.md) for the Function operations on the
same resource and [Notifications](notifications.md) for destination and Attempt
evidence.

## List and detail

`GET /v1/adapters` and MCP `list_adapters` page Adapter instances ordered by
Adapter ID. `GET /v1/adapters/{adapter_id}` and MCP `get_adapter` return one
Adapter, retired or not.

HTTP lists accept `limit` from 1 through 200 (default 50), an opaque `cursor`,
and `include_retired`. Accepted `include_retired` values are `1`, `true`, `True`,
`TRUE`, `t`, `T` for true and `0`, `false`, `False`, `FALSE`, `f`, `F`, or empty
for false. Other values return HTTP 422. MCP accepts `limit`, `cursor`, and
boolean `include_retired`. A cursor is bound to `include_retired`; changing the
flag or supplying a malformed cursor returns HTTP 400 `invalid cursor` or MCP
`invalid_request`. `next_cursor` is present only when another page exists.

Both lists hide retired Adapters by default. The dashboard Adapters page never
sets `include_retired`, so retired Adapters drop out of it.

An HTTP Adapter item carries `id`, `health`, and optional `retired_at`. An MCP
list item carries `adapter_id`, `health` with `status` and optional
`reason_code`, and optional `retired_at`. MCP `get_adapter` adds the full health
fields below. `retired_at` is an RFC 3339 UTC timestamp; it is absent for an
Adapter that is not retired. Health history and Function invocations of a
retired Adapter stay readable.

## Health and evidence

HTTP Adapter health has these fields:

| Field | Meaning |
| --- | --- |
| `status` | `unknown`, `healthy`, or `unhealthy` |
| `source` | `core` or `adapter` |
| `since` | When the current status and reason began |
| `evidence_at` | When Core recorded the latest health evidence |
| `source_observed_at` | Adapter-supplied observation time; present only when `source` is `adapter` |
| `reason.code` | Present for `unknown` and `unhealthy`; absent for `healthy` |
| `runtime` | Optional `{id, status, software_name, software_version, claimed_at}` when a runtime is associated; HTTP `status` is `online` or `offline` |

MCP detail health uses `reason_code` instead of `reason.code` and includes
`{status, software_name, software_version}` in `runtime`.

Activation creates a runtime generation, clears `retired_at`, sets health to
`unknown / hearth.awaiting_health` with source `core`, and records a transition.
An existing Adapter continues its health revision sequence; a new Adapter starts
at revision 1.

Adapters report `Healthy` or `Unhealthy(reason)` with a mandatory UTC
`source_observed_at`. A reason is a lowercase dot-separated code up to 128
characters beginning with `adapter.` or `hearth.external_system_unavailable`;
Core lifecycle `hearth.*` reasons are reserved for Core. Repeating the same status and
reason updates `source_observed_at` and `evidence_at` without changing `since`
or advancing the health revision. A change of status or reason advances the
revision and appends one Adapter transition. Health reports from a stale
generation or a retired Adapter fail `StaleGeneration`.

Core records offline health when a runtime generation ends:

| Runtime end | Health reason |
| --- | --- |
| Orderly shutdown | `hearth.stopped` |
| Worker stalled after 15 seconds with unserviced work or a due timer | `hearth.worker_stalled` |
| Worker exited | `hearth.worker_exited` |
| Generation abandoned by startup recovery | `hearth.core_restarted` |

Entity availability derives from current Adapter health. An unhealthy Adapter
makes its Entities `unavailable` with the Adapter reason, an unknown Adapter
makes them `unknown` with the Adapter reason, and a healthy Adapter uses the
latest Entity availability report only for the current runtime and health
revision. Without that report, a healthy Adapter's Entities remain
`unknown / hearth.awaiting_entity_report`. Registration establishes each new
Entity's baseline from that rule.

## Retire

`DELETE /v1/adapters/{adapter_id}` (operation `retire-adapter`) and MCP
`retire_adapter` set `retired_at`. Nothing is deleted: runtimes, health
transitions, the Function catalog and invocations stay as they are, and
Function invocations still expire under the existing thirty-day retention. The
Hearth Agent can discover `retire_adapter` through `tool_search` like any other
management tool and calls it without a confirmation step.

Retirement succeeds only when the Adapter exists, is offline, owns nothing and
has no running Function invocation. All checks and the `retired_at` update run
in one SQLite writer transaction:

| Condition | HTTP | MCP |
| --- | --- | --- |
| Success | 204 with no body | Receipt `{adapter_id, retired_at, retired: true}` |
| Adapter retired earlier, without ownership conflict | 204; the original `retired_at` stays | The same receipt with the original `retired_at` |
| Invalid Adapter ID | 400 | `invalid_adapter_id` |
| Unknown Adapter | 404 | `adapter_not_found` |
| Active runtime, or any runtime without `ended_at` | 409 problem with `code: adapter_online` | `adapter_online` |
| Any Binding or Entity mapping, including a Device with no Entities | 409 problem with `code: adapter_owns_devices` | `adapter_owns_devices` |
| A Function invocation with status `running` | 409 problem with `code: adapter_function_running` | `adapter_function_running` |
| Storage failure | 500 problem | `internal_error` |

The 409 body is an `application/problem+json` document whose `code` is one of the
three values above. The ownership check happens first, so an Adapter that owns
Devices reports `adapter_owns_devices` even while online. The same check runs
first for an Adapter that is already retired, so one that now owns Devices
returns 409 `adapter_owns_devices` rather than 204. Remove an Adapter's Devices
before retiring it.

Retirement changes no health. A retired Adapter keeps its last health, which is
typically `unhealthy` with the Core reason that ended its runtime, and keeps its
health history and last runtime evidence. An Adapter cannot report health or
availability while retired. Because the ownership, runtime, invocation and
retirement checks share a transaction with the update, a runtime start, mapping
registration or Function invocation cannot interleave with a successful retirement.

## Revive

Starting `hearthd` with the retired Adapter still configured activates a new
runtime generation. Activation clears `retired_at` in the same transaction that
creates the runtime and sets health to `unknown / hearth.awaiting_health`. The
Adapter reappears in the default list with its earlier health history, and its
health revisions continue from the retained revision. There is no
`restore_adapter` operation, so restarting the daemon is the only way to undo a
retirement.

Function discovery still returns a retired Adapter's retained catalog with
`callable: false`. Function calls to a retired Adapter fail with
`adapter_unavailable` because it has no active runtime, and HTTP returns 503
without creating an invocation.

## Adapter SDK checked results

Core and Adapters exchange canonical SDK values. A successful port call records
a durable result; domain rejection and duplicate decisions are successful
results, not transport failures. The shared errors have these meanings:

| Error | Meaning |
| --- | --- |
| `Busy` | No handoff occurred; the shared ingress was full or the deadline expired before enqueue |
| `Closed` | No work was accepted because the runtime generation or Core admission is closed; discard remaining work |
| `Storage` | Persistence failed without a confirmed answer |
| `Indeterminate` | The call was handed to Core, but no confirmed reply arrived before the deadline or the commit outcome is unknown. Observation, Event and Availability errors carry their original ID; do not assume commit or automatically repeat an effect |

### Registration

`sdk.CorePort.register` returns a `Registration` with the canonical Device ID and
each Entity key's `Registered` result carrying its canonical Entity ID, or fails
with `InvalidMapping`, `Busy`, `Closed`, `StaleGeneration`, `Deadline`, `Storage`,
or `Indeterminate`. A mapping conflict, such as an external ID already owned by
another Binding or Entity mapping, or a Device, Entity key, Entity type, or
support mismatch, rejects the whole registration with `InvalidMapping`. An
existing Entity keeps its user enablement in Core; `Registration` does not
return enablement. Omitted Entities are not removed.

### Observation reports

`sdk.CorePort.report` returns a `Receipt` with the Observation ID and one
decision:

| Decision | Evidence and effect |
| --- | --- |
| `Applied` | The Observation committed and its value changed Entity State |
| `Unchanged` | The Observation committed, and its normalized value equals the retained State |
| `Duplicate` | An Observation with that ID was already retained; the first evidence and State stay unchanged |
| `Rejected(code)` | The rejection committed as evidence without projecting State |

Observation rejection codes are `UnknownEntity` (no mapping for the Entity),
`WrongAdapter` (the Entity belongs to another Adapter), `Disabled` (the Entity
is disabled and the reading is not a matching linked Command reading),
`UnsupportedValue` (unsupported State value, unit, range or type), and
`StaleRuntime` (the submitting runtime is no longer active).

Report errors are `Busy`, `Closed`, `Storage`, and
`Indeterminate(ObservationId)`. Rejected and duplicate decisions return `Ok`
after their evidence commits; they are not `ReportError` values.

A reading can carry `sdk.linked` Command evidence. Core satisfies an observed
Command only when a linked reading arrives from the live runtime generation,
after dispatch and before the Command deadline, while the Command is requested
or accepted, and the Adapter, runtime, Command, Entity, correlation, operation
and pinned parameters all match the observed policy. A rejected or expired
Command grants no satisfaction; other readings remain ordinary Observations.

### Entity Events

`sdk.CorePort.event` returns an `EventReceipt`. An accepted Event records an
occurrence and never projects Entity State.

| Decision | Meaning |
| --- | --- |
| `Recorded` | First accepted Event with this identity; recorded and available to Automation triggers and history |
| `Duplicate` | Same Event ID with the same fingerprint; no new record |
| `Conflict` | Same Event ID with different fingerprint; no new record |
| `Rejected(code)` | Durable rejection evidence; no occurrence |

Event rejection codes are `StaleRuntime`, `UnknownEntity`, `WrongAdapter`,
`EntityDisabled`, and `UnsupportedEvent`. The Event fingerprint covers Adapter,
runtime, Entity, event name, emission time, and correlation ID. Retain the same
correlation and emission time when repeating an Event ID, because changing any
of them produces `Conflict`. A rejected Event ID retains its rejection
fingerprint, so a later report with that ID resolves as `Duplicate` or
`Conflict`. Event errors are `Busy`, `Closed`, `Storage`, and
`Indeterminate(EventId)`.

### Availability

`sdk.CorePort.availability` reports 1 through 256 distinct Entities in one batch.
Each entry has `Available` or `Unavailable(reason)` plus a UTC
`source_observed_at`. It returns an `AvailabilityReceipt` with the batch ID,
Core's `reported_at` time, and entry count.

Reports require the current active, non-retired runtime and its current healthy
health revision. Errors are `Busy`, `Closed`, `StaleGeneration` (runtime is stale
or retired), `StaleRevision` (health is not healthy or the revision is stale),
`UnknownEntity` (the Entity is unknown or not owned by this Adapter; the whole
batch rolls back), `Conflict` (the batch ID was previously used with different
contents), `Storage`, and `Indeterminate(AvailabilityId)`. Repeating the same
batch ID with the same Adapter, runtime and contents returns the original
receipt without new history. A changed status records one Entity availability
transition; unchanged status keeps `current_since` and only updates evidence
time. Registration and availability history remain readable after restart and
retirement.

## Upgrade and rollback

Offline migration converts one stopped synthetic v0.46.0 Goose 36 database that
uses the legacy layout into a new marked database file:

```sh
hearthd migrate --from SOURCE --to TARGET
```

The source is never modified and an existing target is not replaced. Conversion
copies Adapter instances, runtime history, retirement, health transitions and
the validated health revision, and ends abandoned open runtimes with
`hearth.core_restarted` and offline health. The validated target is published
only after integrity and schema checks pass. Keep the stopped source and its
matching previous stack untouched for rollback; conversion is forward-only and
does not undo external effects or losslessly downgrade new writes.