# Core notifications

Core owns destination discovery and durable, immediate notification attempts.
Adapters own credentials and provider requests. No synthetic Devices or Entities,
delivery queue, automatic retry, or receipt reconciliation is involved.

## Discover and test a destination

Configure local keys, display names and secret references in the provider
adapter's settings in the household configuration. After its runtime activates,
the Adapter registers its destinations with `sdk.CorePort.destinations`. Core
returns stable `ndst_` identities for each adapter/local-key pair. Repeated
registration updates the name and route runtime without changing the identity;
omitted entries are not removed. A successor runtime must register its own
routes. Moving a key or adapter creates a different identity, not a migration.

Destination registration returns a `DestinationMap` mapping local keys to stable
IDs, or fails with `InvalidMapping`, `Busy`, `Closed`, `StaleGeneration`,
`Storage`, or `Indeterminate`. `StaleGeneration` means the runtime no longer owns
the Adapter and must stop. A transient failure returns no success, and retrying
the same batch preserves existing identities for existing adapter/local-key
pairs. Existing registrations survive Core restart, but their old route is
unavailable until the Adapter's new runtime registers it. A new runtime's
registration updates the stored runtime while preserving the identity.

The next examples use the default loopback listener. Substitute returned IDs.

```sh
curl http://127.0.0.1:8080/v1/notification-destinations
curl http://127.0.0.1:8080/v1/notification-destinations/<ndst_id>
curl -X POST http://127.0.0.1:8080/v1/notification-destinations/<ndst_id>/notifications \
  -H 'Content-Type: application/json' \
  -d '{"title":"Freezer","message":"Too warm"}'
curl http://127.0.0.1:8080/v1/notifications?limit=50
curl http://127.0.0.1:8080/v1/notifications/<ntf_id>
```

The send body accepts only optional string `title` (up to 256 Unicode code
points, blank allowed) and required nonblank string `message` (up to 2000).
Null, unknown fields and caller-supplied attempt IDs are rejected. Every
invocation creates a new attempt. Do not automatically repeat a send after an
ambiguous HTTP or MCP error: another invocation may deliver another message. An
admitted attempt continues after the client disconnects and can be inspected
through history.

Admission atomically snapshots destination identity and name, Adapter/local key,
and route runtime. Later registration or runtime changes cannot retarget that
attempt.

Availability is current Core routing evidence, not a provider connectivity
probe. A destination is available while its stored runtime matches the Adapter's
active runtime, that runtime has not ended, and the Adapter's health is not
unhealthy. `unknown` health still permits an attempt. Stopping the runtime,
worker exit or stall, unhealthy health, or a successor that has not registered a
route makes the destination unavailable. Destination identities remain visible
indefinitely. A route the Adapter no longer recognizes returns
`rejected / destination_unknown` without an external request.

## Read the evidence

A valid manual send returns HTTP 201 with the persisted terminal attempt, even
when it did not succeed. A terminal persistence failure returns HTTP 500 instead
of claiming an outcome.

| Status | Meaning |
| --- | --- |
| `accepted` | Provider explicitly confirmed acceptance, not human receipt. Discord and WhatsApp require a valid provider receipt; simulator acceptance may omit one. |
| `rejected` | Provider or adapter explicitly refused |
| `not_sent` | No external submission is established |
| `unknown` | Submission may have occurred; acceptance is unproven |

Known unavailable destinations record `not_sent / destination_unavailable`.
Core and the SDK allow concurrent sends without a fixed concurrency limit,
waiting queue, or ordering guarantee; an Adapter can impose its own limit, as
WhatsApp does with one active send and `adapter_busy` for another. Each send
retains its own ten-second deadline. After possible dispatch, timeout records
`unknown / outcome_timeout`; late responses do not revise terminal evidence. An
opaque accepted receipt is stored but never used to query or retry the provider.

Reason codes are lowercase ASCII slugs of at most 64 characters:

| Outcome | Allowed reason codes |
| --- | --- |
| `accepted` | None; an opaque receipt is optional |
| `rejected` | `destination_unknown`, `invalid_message`, `provider_forbidden`, `provider_rate_limited`, `provider_rejected` |
| `not_sent` | `destination_unavailable`, `adapter_busy`, `deadline_expired` |
| `unknown` | `outcome_timeout`, `invalid_response`, `transport_error`, `core_restarted`, `provider_error` |

`adapter_busy` is Adapter evidence, not a Core or SDK in-flight concurrency cap.
Only accepted evidence can carry a receipt.

The external-work deadline is ten seconds from admission. Outcome persistence
has its own five-second context, so synchronous completion can take longer.
Malformed input is 422, unknown destinations or details are 404, closed admission
is 503, and persistence failure is 500. An initial write failure never dispatches.
An outcome write failure leaves unfinished evidence for conservative startup
recovery, without a cleanup retry. A persistence failure affects only that
attempt; it does not close or latch notification admission or `/readyz`. Core
never reports acceptance without durable evidence or revises an earlier attempt
merely because a later send succeeds. There are no queued retries or external
replay.

History includes IDs, destination and name snapshots, title and message, status,
UTC `started_at`, `deadline`, nullable `completed_at`, and optional
`reason_code` and `receipt`. Running records are visible during execution.
Private adapter, runtime and local-key snapshots and secrets are not public.
Treat messages and receipts as sensitive household data: the HTTP and MCP
listeners are unauthenticated and must remain on trusted networks.

HTTP lists return `{items,next_cursor}` with a null cursor at the end, default to
50 and accept limits 1–200. Destination lists sort by ID; attempts sort newest
first by `(started_at,id)`. `/v1/notifications` accepts optional `destination_id`,
which is bound into its cursor. An unknown canonical filtered ID returns an
empty page. Reuse the opaque cursor with the same filter. Pages are positions,
not snapshots.

## MCP

The `/mcp` catalog exposes these notification tools. MCP `tools/list` returns
their authoritative input schemas.

- `list_notification_destinations`: optional `limit`, `cursor`.
- `get_notification_destination`: required `destination_id`.
- `send_notification`: required `destination_id`, `message`; optional `title`.
- `list_notifications`: optional `destination_id`, `limit`, `cursor`.
- `get_notification`: required `id`, the Attempt ID from `notification_id`.

These tools call the same domain service as HTTP but own independent payloads.
Destination results use `destination_id`. Notification lists omit message text,
deadline, and provider receipts. Sends return `notification_id`, `destination_id`,
actual `status`, and any reason or receipt; use `get_notification` for message,
deadline and completion evidence. Accepted means provider acceptance, not verified
delivery. Non-accepted outcomes are successful tool results carrying evidence,
not transport failures. Admission and lookup errors use structured
`admission_closed` and `not_found` failures; argument validation uses
`invalid_arguments` or `invalid_input`, as distinguished under Validation
boundaries. Unexpected storage failures are generic `internal_error`. Terminal
collection pages omit `next_cursor`. Tool discovery publishes input schemas
only, with no resources.

## Recovery, shutdown and retention

Before serving, startup ends abandoned Adapter runtimes as
`hearth.core_restarted` and marks unfinished attempts `unknown / core_restarted`
without sending them again. Recovery failure prevents startup.

Shutdown closes public notification admission, so a new public send returns 503
and a new Automation notification Step is refused with
`notification_admission_closed`. Already-admitted attempts continue to settle,
and shutdown drains admitted Automation Runs and pending attempts before closing
the shared ingress, stopping workers, and closing SQLite. Provider adapters
should stop receiving work and join notification handlers before releasing their
runtime.

Core's writer pruning sweep deletes eligible terminal attempts. Active or
running records are never pruned; pruned detail returns 404. Retention is
eligibility, not an exact TTL: attempts with `completed_at` older than 30 days
are eligible, and the sweep deletes at most 32 per turn. The
[attempt retention query](../../blood/hearthd/src/core/notifications/retention.blood)
and [pruning sweep](../../blood/hearthd/src/pruning.blood) hold these bounds.
Notification history does not cascade to or from Automation history.

In the browser, open **Destinations**, select a destination, enter an optional
title and required message, then choose **Send test message**. Inspect the
returned attempt or open **History for this destination**; **Notifications**
lists standalone history across destinations, including non-accepted outcomes.
An ambiguous send error is never retried automatically: check history before
sending again.

## Validation boundaries

Core and the SDK validate send input before admitting an attempt. The SDK
`SendContent` enforces title at most 256 code points, message at most 2000 code
points, and a nonblank message; HTTP and MCP boundaries enforce their own JSON
and parameter rules, and Core checks canonical destination and Attempt IDs.
HTTP returns 422 for malformed send JSON, invalid send fields including title or
message length and blank-message violations, invalid IDs, page limits, and
cursors. At MCP, a non-object argument, missing or extra properties, incorrect
field types other than `limit`, an empty message, or an overlong title or
message returns `invalid_arguments` with diagnostics. Invalid destination or
Attempt IDs, malformed cursor tokens, bad `limit` values (including incorrect
types), a whitespace-only message, and other domain validation return
`invalid_input`; notification tools do not use `invalid_limit`.
Stored corruption, inconsistent retained evidence, and unexpected persistence
failures are internal failures using safe 500 HTTP responses or MCP
`internal_error`, not client input errors. Startup recovery failure prevents
startup. These rules do not add a clock fallback, dispatch retry, or history
repair.

A storage error never authorizes resend. The stage that failed matters for
diagnosis, but the absence of a special class never proves a send is safe to
repeat.

## Completion conflicts

Completion writes only to an existing running attempt. Missing attempts return
`AttemptNotFound`. Repeating the exact outcome, reason, opaque receipt and
completion instant returns the retained attempt without changing it; equal
instants are the same completion.

Any mismatch against already-terminal evidence returns `CompletionConflict` and
no Attempt. This includes a changed receipt, reason, outcome or timestamp, and a
stale completion after startup recovery established `unknown / core_restarted`.
Established terminal evidence is never overwritten. Completion inputs are
validated before duplicate comparison.

Delivery treats a completion conflict as a persistence failure. HTTP returns its
safe 500 fallback and MCP returns `internal_error`. It does not adopt the earlier
attempt as the proposed send's outcome and never retries completion or provider
dispatch. No completion API or public 409 code is introduced. Automation Step
reconciliation verifies the reserved Attempt ID, destination, title and message
and refuses a conflicting retained row rather than adopting it.

This completion contract is not send idempotency: reserved attempt-ID collisions
still reject, and every public send uses a fresh identity. Duplicate completions
are synthetic regression cases; current production Send makes one completion
call.

## Automation notification Steps

Create or replace an Automation through HTTP (`POST /v1/automations`,
`PUT /v1/automations/{id}`) or MCP (`create_automation`, `replace_automation`).
Insert a fixed-destination notification leaf at top level or inside If/Choose sequences:

```json
{
  "id": "notify-freezer",
  "kind": "notification",
  "destination_id": "<discovered ndst_ identity>",
  "title": "Freezer warning",
  "message": "The freezer has been too warm for ten minutes."
}
```

The destination must exist when saving but may be unavailable. Title is required
but may be empty. Supply each literal string or its mutually exclusive `title_expr`
or `message_expr` alternative. Message bounds match manual sends and are checked
before reservation. See [Automation expressions](automation-expressions.md). Only
reached leaves send. The retained revision owns bindings and destination
identity; resolved strings commit with the execution reservation; notifications
snapshot routing when admitting the send. Acceptance permits the next Step;
rejected, not-sent or unknown outcomes stop the Run, and an admission refusal
fails it without an Attempt. Neither restart nor an ambiguous result retries or
resumes a Step.

HTTP and MCP Run detail include notification rows in their single `executions`
timeline. Each reached entry exposes `step_id`, global zero-based `sequence`,
`kind`, `phase`, timestamps, and `evidence`. Notification evidence contains
`inputs` with resolved `title` and `message`, a reserved `attempt_id`, and
optional authoritative `outcome` and `reason_code`. A pre-reservation value
failure has `value_failure` and neither an attempt ID nor provider outcome. A
reserved link may never have admitted a send. Startup interruption records
`reason_code: "core_restarted"` without inventing provider evidence; an admitted
unfinished Attempt separately becomes `unknown / core_restarted`.

On the Automation page, add a **Message** Step to choose a destination and edit
the title and message. Existing expression fields show their source; **Edit as
JSON** can switch between literal and expression forms. Save the draft to apply
changes. Run evidence is read-only. Attempt links open independent notification
history. A missing or pruned attempt returns 404 and does not turn a retained
accepted Step into a failure. Unknown means submission may have occurred, not
proof of non-delivery. Provider setup is documented in the
[Discord](../guides/discord.md) and [WhatsApp](../guides/whatsapp.md) adapter
guides; real provider smoke verification remains an explicit operator-only check
requiring credentials.

Offline migration from a stopped synthetic v0.46.0 Goose 36 database preserves
notification destinations, Attempts, and Automation notification Step evidence.
Older automation evidence whose inputs cannot be recovered stays
`legacy_unavailable` rather than inventing historical notification inputs.
Pruning a Run removes only its Automation evidence, never notification attempts.
Conversion is forward-only: keep the stopped source and matching previous stack
untouched for rollback. A binary rollback requires a compatible previous
database and cannot undo external effects or losslessly downgrade new writes.