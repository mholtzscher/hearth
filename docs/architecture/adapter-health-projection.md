# Adapter health and projected Entity availability

Adapter health is authoritative in the Adapters module. Entity availability is
a separate Devices-owned projection delivered over NATS JetStream. SDK claim,
heartbeat, release, and availability-report contracts are unchanged.

## What an operator sees

`GET /v1/adapters/{adapter_id}` can show unhealthy while an Entity still shows
available. Commands still check authoritative runtime and health in their own
transaction, so the Command can fail as `adapter_unhealthy` before the display
catches up. Unknown health keeps its existing active-runtime eligibility rules.
There is no canonical-health overlay and no bounded catch-up latency guarantee.

Entity history records effective changes when Devices applies them. Its existing
receive-order cursors remain the ordering authority. An obsolete revision makes
no change. Revision gaps are allowed and do not fabricate skipped Entity history.
Source observation times remain diagnostic. Adapter history retains every
committed authoritative health transition.

Reports are admitted only for the current healthy runtime and are stamped with
the authoritative health revision. A report ahead of local health is retained
but not yet eligible. Once that healthy snapshot arrives, it can make the Entity
available without another report. Older health updates cannot erase newer reports.
An accepted request retry retains its original receipt and generation.

Effective availability uses only that Devices projection and eligible reports:

| Devices evidence | Effective availability |
| --- | --- |
| No projected Adapter health | `unknown / hearth.awaiting_adapter_projection` |
| Projected unhealthy | `unavailable` with the Adapter reason |
| Projected unknown | `unknown` with the Adapter reason |
| Projected healthy, exact report runtime and revision match | Reported availability and reason |
| Projected healthy, report ahead of projection | `unknown / hearth.awaiting_adapter_projection` |
| Projected healthy, no eligible report | `unknown / hearth.awaiting_entity_report` |

The projection transaction records one effective-availability transition when
the effective status or reason code changes, and queues one Availability Device
Fact only when the effective status itself changes. A reason-code-only or
source-only change is history, not a Fact: holds compare status, and expiry reads
the reason code from current effective availability. A recomputation that leaves
status, source and reason unchanged does neither. See
[ADR 0030](../adr/0030-publish-availability-changes-as-device-facts.md).

A pre-loss report cannot become eligible under a later healthy revision.
Revisions are Adapter-scoped ordering tokens, not credentials. They continue
across runtime replacement and Core restart. Heartbeat refreshes do not advance
them; claims and material health transitions do. A lower revision is obsolete.
An equal revision with identical canonical bytes is a duplicate; different bytes
produce permanent `health_revision_conflict`. Neither duplicates nor obsolete
updates add history.

## Delivery and readiness

Core publishes immutable full snapshots on
`hearth.v1.core.adapter-health.<adapter_id>` through `HEARTH_ADAPTER_HEALTH_V1`.
The single Devices durable is `hearthd-device-availability-v1`. This is an internal
WorkQueue feed, not a supported multi-consumer event feed. A second independent
consumer requires a new retention decision.

The file-backed stream has no age expiry and uses DiscardNew behavior. A full
stream rejects publication while SQLite retains the outbox row. Correct PubAck
precedes deletion; Devices commits its
projection and all availability effects before acknowledgement. Broker duplicate
suppression is only an optimization. Semantic duplicates remain safe beyond the
broker's duplicate window, even with fresh notification IDs.

The consumer permits unlimited delivery attempts. Permanent wire, identity,
corruption, and revision conflicts terminate that message without a mutation. Transient storage failure
uses a delayed negative acknowledgment. Applied results are
acknowledged after commit; duplicates and obsolete updates after establishing
that no mutation is needed. Health history, heads, and projections have no age
expiry, and unpublished outbox rows are never age-pruned.

The current stream and consumer settings are owned by the
[health resources](../../internal/modules/adapters/nats/health_resources.go) and
[Devices consumer resources](../../internal/modules/devices/nats/adapter_health_resources.go).
Adapter health and Device Facts share the [platform relay](outbox-relays.md)
and drain in their original worker. Their tables, transactions, and streams
remain separate.

Public `/readyz` checks resource compatibility, current relay health, and consumer
activity separately from the source dependencies used by lease expiry. A full
stream, corrupt outbox row, or stopped health consumer can fail public readiness
without preventing canonical lease expiry. Readiness does not promise convergence.
A terminated consumer requires Core restart; reconnect does not restart it.

## Retired Adapters

Retiring an Adapter sets `retired_at` on its instance and leaves health alone. A
retired Adapter keeps its health head, history and last runtime evidence, the
supervisor and outbox treat it as before, and Devices projects the same
availability. Only the default Adapter list hides it. A retirement needs an
offline Adapter, so no lease is left to expire. A later claim clears
`retired_at` and resumes revisions where they stopped. See
[Adapters](../reference/adapters.md).

## Recovery

Every Core startup queues a fresh notification of each immutable current head
before runtime ingress opens. This does not advance health revisions, restamp
snapshot evidence, change Adapter history, or replay external actions. Duplicate
snapshots add no Entity history. Older pending outbox rows remain ordered.

Startup notifications receive new `ahu_` identities with the same revision and
body. Retries of each notification reuse its identity.

NATS reconnect resumes pending SQLite outbox publication and durable consumption.
It does not queue fresh snapshots or repair manually deleted delivery state.
Startup synchronization repairs current projection state, not skipped historical
transitions. Do not purge the queue to clear work. If delivery state is manually
deleted while Core is running, restart Core to initiate synchronization, even if
NATS has reconnected since the deletion.

Shutdown joins admitted public work, stops the existing health supervisor and
joins runtime ingress, drains and joins the sole relay, then drains and joins
the health consumer before closing SQLite or NATS. A timeout ends a wait, not
ownership of unfinished work. Pending
outbox rows and unacknowledged messages remain recoverable.

## Upgrade boundary and rollback

Migration `00015_adapter_health_projection.sql` adds health heads, publication
outbox, local projection, report revisions, and effective availability. Existing
IDs, history rows, timestamps, and cursors are untouched. Old Entity history
retains its original meaning; only new effective changes have application-time
semantics. Do not interpret old timestamps as processing times.

Matching reports from the current healthy legacy runtime are backfilled to
revision one. Startup establishes immutable revision-one legacy heads without
inventing Adapter history. Before their first projection, Entity availability can
be unknown. Eligible legacy reports survive that baseline, avoiding a resend
solely for this upgrade. Bootstrap reuses equivalent retained Entity transitions
instead of duplicating them just to initialize the cache.

Back up SQLite and broker state together before upgrading. Restore them
consistently, or recreate this internal stream and durable before starting an
older restored database. Never deliver queued higher revisions from a newer
database into a rolled-back one. Migration Down discards new publication and
projection data and cannot restore the previous same-transaction history
semantics. It is not a lossless binary rollback.
