# Adapter health and effective Entity availability

Adapter health has one authoritative record in the Adapters module on
`adapter_instances`. Devices resolves effective Entity availability from that
record and its own eligible per-Entity reports in the same SQLite read snapshot.
There is no projected health copy, publication outbox, broker stream, inbox
redelivery, catch-up cursor or refresh worker.

## What an operator sees

`GET /v1/adapters/{adapter_id}` exposes the Adapter instance, its activation time
as `claimed_at`, online or offline runtime status, software name and version,
health status and reason, retirement time and retained evidence. Runtime lease
and heartbeat fields do not exist. `GET /v1/entities/{entity_id}` and Entity
lists return effective availability resolved from the current health record in
the same read snapshot, so availability has no separate projection delay.
Separate HTTP responses can still observe different committed transactions.

Commands check supported Operations, enablement, authoritative health and the
active runtime route in their own admission transaction. An unhealthy owner
prevents a new Command, unknown health requires an active runtime route, and an
unavailable Entity owned by a healthy Adapter is still attempted. A fresh
Adapter rejection can report `entity_unavailable` without changing
availability. Disablement takes precedence.

## Authoritative record and lifetimes

The Adapters module owns the single record in `adapter_instances` and the runtime
rows in `adapter_runtimes`:

- Health fields are `health_status`, `health_reason_code`, `health_source`,
  `health_since`, `health_evidence_at`, `health_source_observed_at` and
  `health_revision`. Status is `unknown`, `healthy` or `unhealthy`. A reason
  is present for `unknown` and `unhealthy`, absent for `healthy`, and must be
  a dotted lowercase code beginning with `adapter.` or equal to
  `hearth.external_system_unavailable`; other Core lifecycle `hearth.*` reasons
  are reserved for Core.
- `health_source` is `core` for activation, shutdown and worker-loss evidence
  and `adapter` for an Adapter health report. Core evidence has no source
  observation time; Adapter evidence carries the mandatory UTC source time.
- `active_runtime_id` names the online generation and `health_runtime_id` names
  the generation that supplied the current health evidence. Each
  `adapter_runtimes` row has a `run_` identity, software name and version,
  activation time `claimed_at`, and optional `ended_at` and `end_reason`. The
  schema permits one open runtime per Adapter instance.

Activation rejects an already-online instance, creates one runtime row, clears
`retired_at`, and records `unknown` with `hearth.awaiting_health`. A fresh
instance starts at health revision 1; each replacement activation advances the
revision. Activation appends an Adapter transition to `health_transitions`.
Health reports are accepted only from the current active, non-retired runtime.
A healthy report records `healthy` with no reason; an unhealthy report records
its reason. The revision advances when health moves from `unknown` or when the
status and reason pair changes. Reports with the same pair refresh evidence and
observed times without advancing the revision or appending a transition.

The supervisor fences worker loss without a lease. It arms a 15-second stall
watchdog only when queued work or a due timer requires a worker turn; idle time
and slow asynchronous transfers alone do not arm it. A stalled or exited worker
closes its route and records offline health with `hearth.worker_stalled` or
`hearth.worker_exited`. Startup recovery fences an abandoned generation with
`hearth.core_restarted`. Orderly shutdown records runtime reason `stopped` and
health reason `hearth.stopped`. Late replies cannot revive a fenced generation.
See [health](../../blood/hearthd/src/core/adapters/health.blood),
[instances](../../blood/hearthd/src/core/adapters/instances.blood),
[lifetime](../../blood/hearthd/src/runtime/lifetime.blood) and
[supervisor](../../blood/hearthd/src/supervisor.blood).

## Entity availability reports

An Adapter reports availability as a bounded batch of 1 to 256 unique Entities
with an `avl_` request identity, each carrying `available` or
`unavailable(reason)` and a mandatory source observation time. The Adapter
passes the health revision it observed. Core accepts the batch only while the
reporting runtime is active and not retired, health is `healthy`, and the
supplied revision equals the current health revision. Otherwise the whole batch
fails with `StaleGeneration` or `StaleRevision`. A report ahead of health or
from an older revision is rejected, not retained for later eligibility.

Every Entity must belong to the reporting Adapter; a missing or foreign Entity
rolls back the batch and returns `UnknownEntity`. Core keeps idempotent receipts
in `entity_availability_receipts`. Repeating an `avl_` identity with identical
batch bytes returns its original receipt time; different bytes under the same
identity fail with `Conflict`. The latest accepted report is stored in
`entity_availability_current` with its Adapter, runtime generation, health
revision, status, reason and evidence times. A changed effective status and
reason appends an Entity transition with source `entity_report`; same-pair
reports refresh evidence times while preserving `current_since`. Availability
reports are independent of enablement: reports are accepted while an Entity is
disabled and remain until re-enablement, unless the runtime generation or health
revision no longer matches.

## Effective availability

Devices computes effective availability in its read snapshot from the
authoritative Adapter record and an eligible report:

| Authoritative evidence | Effective availability |
| --- | --- |
| Adapter health `unknown` with reason R | `unknown` with reason R, such as `hearth.awaiting_health` |
| Adapter health `unhealthy` with reason R | `unavailable` with reason R, such as `hearth.stopped`, `hearth.worker_stalled`, `hearth.worker_exited`, `hearth.core_restarted` or an `adapter.` reason |
| Adapter health `healthy`, report matches active runtime, health runtime and current health revision | Reported `available` or `unavailable` with its reason |
| Adapter health `healthy`, no matching report | `unknown` with `hearth.awaiting_entity_report` |

There is no `hearth.awaiting_adapter_projection` result and no copied
projection. History supplies the start time (`since`) for the effective pair;
the current pair always comes from current evidence. Newer evidence updates
`evidence_at` without resetting `since` while the pair holds.

Retiring an Adapter sets `retired_at` only for an offline instance that owns no
Device bindings or mappings and has no running Function Invocation. Retirement preserves the
health record, history, runtime rows and effective availability, and only the
default Adapter list hides the instance. A later activation clears
`retired_at` and advances health. Reports from a retired instance are stale.
See [retirement](../../blood/hearthd/src/core/adapters/retirement.blood) and
[Adapters](../reference/adapters.md).

## Evidence and merged histories

`health_transitions` is the shared ordered evidence table for both resource
kinds. Its integer `receive_order` is the ordering authority and cursor.
Adapter rows record committed Adapter health transitions with source `core` or
`adapter`. Entity rows record registration baselines with source `core` and
accepted Entity report changes with source `entity_report`.

An Entity timeline is a merge of its Entity rows and its owner Adapter's
transitions after the Entity baseline. The merge derives Adapter rows without
storing new Entity rows: `unhealthy` becomes `unavailable` with the Adapter
reason, `unknown` becomes `unknown` with that reason, and `healthy` becomes
`unknown` with `hearth.awaiting_entity_report`. Registration writes one Entity
baseline only when the current effective pair differs from the preceding
timeline pair, and it never imports Adapter history from before registration.

Before paging, the merged timeline collapses adjacent equal
`(status, reason)` pairs. The first row of a pair keeps its `since` even as
newer reports advance evidence timestamps. Pages are newest first and the cursor
is the last returned `receive_order`. Adapter history returns every committed
Adapter transition newest first. Revision values are ordering evidence for
reports and eligibility, not history cursors; revisions preserved by legacy
conversion can have gaps relative to retained transitions. Read or decode
errors propagate; Core never fabricates history to fill a gap. See
[availability](../../blood/hearthd/src/core/devices/availability.blood),
[availability history](../../blood/hearthd/src/core/devices/availability_history.blood),
[availability pages](../../blood/hearthd/src/core/devices/availability_page.blood)
and [health history](../../blood/hearthd/src/core/adapters/health_history.blood).

## Fixed legacy cutoff

The marked schema stores one fixed `hearth_schema.legacy_receive_order` value:
0 for a fresh database, or the largest legacy `health_transitions.receive_order`
before conversion writes a migrated database. Legacy Entity history rows
already reflect projected Adapter changes through that cutoff. The merged
timeline therefore overlays owner Adapter transitions only after the later of
the Entity's registration baseline and the fixed cutoff. Older Adapter rows are
not counted twice, while transitions after the cutoff become effective Entity
history normally. A new Entity baseline masks earlier Adapter rows because its
baseline is later.

Offline conversion seeds an Entity baseline only when the final effective pair
differs from the last pair already present in the merged history through the
cutoff. It never duplicates a transition from the legacy Entity timeline. See
[schema](../../blood/hearthd/src/storage/schema.blood) and
[conversion](../../blood/hearthd/src/upgrade/migrate.blood).

## Recovery, shutdown and failure uncertainty

Startup recovery runs before ingress opens. Adapters fences every abandoned open
generation with `hearth.core_restarted`, clears its active pointer and records
offline health at the recovery timestamp. Core then recovers Notifications,
Commands, Function Invocations, sequence timers and Automations. Starting an
Adapter again creates a new generation and records `unknown` with
`hearth.awaiting_health`. A healthy report moves it to healthy, where the old
report no longer matches and availability remains `unknown` with
`hearth.awaiting_entity_report` until fresh evidence arrives. No report,
snapshot or effect is replayed. See
[application recovery](../../blood/hearthd/src/application_recovery.blood) and
[timer recovery](../../blood/hearthd/src/core/automations/timer_recovery.blood).

Shutdown stops public admission, lets admitted work drain, then the supervisor
closes each worker route and fences it with `stopped`, recording offline health
with `hearth.stopped`. Workers are joined before SQLite closes. A timed-out wait
is not evidence that a worker exited. If a writer transaction is unresolved,
Core fences in memory and leaves durable recovery to the next startup. A crash
can lose an uncommitted write; a commit that returned before the crash remains
evidence. Hearth does not keep an outbox or broker queue for health or
availability, so there is no pending publication to recover and no delivery
fault to fail readiness.

## Migration and rollback

Normal startup opens only an existing database with the required schema and one
valid `hearth_schema` row; it refuses legacy Goose 36 or unmarked files before
mutation. Only explicit `--create` initializes a fresh marked database, and it
requires an unused path. Offline conversion uses
`hearthd migrate --from SOURCE --to TARGET`, never an implicit startup upgrade.
It accepts only a stopped v0.46.0 Goose 36 database matching the pinned schema
and ledger, copies committed source and WAL contents through the
SQLite Backup API into a private legacy file, stages a new unmarked database,
and publishes the target only after validation without replacing an existing
path. The original source is never mutated.

Conversion records the fixed cutoff, copies retained evidence and definitions,
validates pinned Function contracts and Automation definitions, maps the legacy
Adapter health heads and revisions, and drops legacy lease fields and indexes as
well as obsolete health heads, outbox, projection, effective-availability and
Automation Fact receipt tables. Reconciliation ends abandoned open generations
with `hearth.core_restarted` at the supplied reconciliation timestamp and seeds
only the Entity baselines that the preserved merged history still needs. It
checks integrity, foreign keys and the target schema, then publishes the schema
marker last in its own transaction. See
[command](../../blood/hearthd/src/upgrade/command.blood),
[conversion](../../blood/hearthd/src/upgrade/migrate.blood),
[reconciliation](../../blood/hearthd/src/upgrade/reconcile.blood) and
[offline copy](../../blood/hearthd/src/storage/offline_copy.blood).

There is no in-place upgrade and no lossless downgrade. Keep the rollback stack
stopped and untouched against the original file; never run the old and new
stacks against one household at the same time. Rollback cannot undo external
effects or downgrade writes committed through the new schema.
