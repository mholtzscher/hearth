# Persistence error contracts

Notifications and Adapter Functions use typed module outcomes and raw
`hearthd.storage.StorageError` values for workflow decisions, not a universal
persistence wrapper around every database call. `Database.commit_write` returns
`.Committed`, `.RolledBack(error)`, or `.Indeterminate(error)`
([storage/commit.blood](../../blood/hearthd/src/storage/commit.blood)). Owners keep
the original error where a diagnostic cause matters. Unknown failures select a
safe internal fallback, never permission to retry effects.

## Producers

| Boundary | Notifications | Adapter Functions |
| --- | --- | --- |
| Startup recovery | `core.notifications.recover` marks running Attempts `.Unknown(.CoreRestarted)` in one transaction; storage failures propagate, and malformed retained Attempt evidence fails mapping with `InvalidColumn`. | `core.adapters.recover_invocations` marks running Invocations `unknown/core_restarted`; storage failures propagate. Malformed report rows are skipped from telemetry while the recovery update commits. |
| Admission or catalog write | `start` maps malformed identity or content to `Error.InvalidInput`, missing destination to `DestinationNotFound`, and reserved Attempt identity collision to `AttemptIdConflict`; raw storage failures propagate. Destination registration maps `sdk.DestinationError` and storage failures. | `register_catalog` maps fenced to `CatalogError.Closed`, changed to `Conflict`, uncertain commit to `Indeterminate`, and other storage failure to `Storage`. `start_invocation` maps checked input to `InvocationError.InvalidArguments`, collision to `IdConflict`, and current catalog, availability, and deadline checks to their typed outcomes; raw storage failures propagate. |
| Management and history reads | Raw storage and context errors pass through with `InvalidInput`, `AttemptNotFound`, and `DestinationNotFound`; stored destination or Attempt corruption fails as `StorageError.InvalidColumn`. | Discovery maps bad or missing Adapter and Function to `DiscoveryError`; unusable retained catalogs and descriptors map to `Storage`. Invocation reads pass through `InvocationError.NotFound` and raw `StorageError`; unusable retained invocation evidence fails with `InvalidColumn`. |
| Initial effect admission | Invalid input and missing destination stay domain outcomes; other admission failures remain raw `StorageError` and `AttemptIdConflict`. `Deliveries` adds work only after committed admission. | Lookup, preparation, and admission failures keep existing identities; raw database failures do not gain a universal Function persistence class. `Invocations` adds work only after committed admission. |
| Terminal write | `finish_attempt` returns `AttemptChange`; an exact duplicate with the same completion time and evidence returns `changed=false`, conflicting evidence returns `Error.CompletionConflict`, and uncertain rollback or commit returns `UncertainCompletion { cause }`. `Deliveries` maps code 9 to `WriteTimeout`, retries only `SQLITE_BUSY` with the same proposal, and otherwise returns `PersistenceFailed { id, cause }`. | `complete_invocation` returns `InvocationChange`; the first committed terminal row wins, and a late completion leaves it unchanged. Expired calls convert `Succeeded` and `Failed` to unknown `outcome_timeout`. `Invocations` maps code 9 to `WriteTimeout`, retries only `SQLITE_BUSY` with the same proposal, and otherwise returns `PersistenceFailed { id, cause }` with the committed Invocation ID. |

Read and registration failures do not need a universal persistence class: current
consumers preserve expected domain failures and use their existing internal fallback
otherwise. Do not wrap every service call merely to make the table symmetric, or
flatten a storage, identity conflict, missing resource, or private corruption cause
into text.

## Load-bearing consumers

| Consumer | Required distinction |
| --- | --- |
| Function HTTP and MCP mappings | Admission preserves typed outcomes: invalid input 422, catalog changed 409, adapter unavailable 503, and deadline, conflict, or storage failures as safe internal errors. Terminal persistence failure returns an internal error that still carries the committed `invocation_id` in the HTTP problem and tool result. It is never success or a retryable client outcome. |
| Function Step reconciliation | `StepEffect.reconcile` treats an `Unverified` receipt as `Unresolved`; a missing Invocation row resolves only to a recorded `NoInvocation` reason, otherwise `Pending`; mismatched identity, arguments, revision, fingerprint, or completion evidence returns `Conflict` or `Unresolved`. Only retained success advances the Step, never redispatch. |
| Notification HTTP diagnostics | `application_completions` logs one safe diagnostic per failed terminal result and the HTTP mapping returns 500 internal error. Caller disconnect leaves the durable Attempt and its completion running; only response delivery drops, and `HttpError.Gone` is silent. Read cancellation maps SQLite interrupt to `query_canceled` on history and state-change endpoints; notification reads keep domain not-found or invalid input distinct from internal storage failure. |
| Notification Step reconciliation | Reserved Attempt identity conflict, input mismatch, and completion conflict prohibit adopting an existing row; missing evidence plus persistence is not a truthful no-attempt rejection. A missing row resolves only to a recorded `NoAttempt` reason, otherwise `Pending`; mismatched retained Attempt evidence returns `Conflict`; only retained terminal evidence advances the Step. |

Notifications and Functions intentionally have different authoritative-evidence
rules. A matching Notification duplicate is unchanged, while conflicting
completion is `CompletionConflict`. A Function retains its first terminal
Invocation row and treats a later completion as unchanged; Step reconciliation
then compares the stored evidence with the pinned effect. A shared classifier must
not erase these differences. Protocols retain their own status and code tables;
this document creates no mapping or retry policy.

## Conflicts and context

- Reserved Notification identity collision remains `Error.AttemptIdConflict`.
  Matching retained message bytes authorize neither adopting the old Attempt nor
  sending again. Effect admission maps the collision to `Unverified`, so an
  Automation Step leaves unresolved evidence rather than retrying.
- Conflicting Notification completion remains `Error.CompletionConflict` at
  `finish_attempt`. [Exact duplicates](notifications.md#completion-conflicts) are
  distinct. Neither send nor an Automation Step adopts conflicting terminal
  evidence.
- Reserved Function identity collision remains `InvocationError.IdConflict`, not
  an idempotency key. Its caller must neither redispatch nor adopt an old
  Invocation. A later completion of an already terminal Invocation leaves the
  retained row unchanged; it never converts failure or unknown evidence to success.
- Typed errors keep their causes where a consumer needs them, such as
  `UncertainCompletion { cause }`, `RetirementError.Indeterminate(StorageError)`,
  and `ExecutionError.Indeterminate(StorageError)`. Unknown failures stay internal
  and never expose their text.
- Cancellation belongs to the operation that owns it. A read probe interrupts
  SQLite work when the HTTP peer disconnects; history and state-change queries map
  that interrupt to `Canceled` or `query_canceled` (503), while other storage
  failures remain internal. A worker stop or fence after a reply cell accepted work
  yields unknown evidence or the owner's terminal outcome, not permission to retry.
  A terminal write-budget timeout is a persistence failure, not caller cancellation.
  HTTP disconnect after admission continues the effect against its pinned route and
  deadline and never resubmits it.

## Durable guarantees and validation

An initial write failure never dispatches. `Deliveries.send_reserved` and
`Invocations.start_reserved` add pending work only after committed admission, and
Automation effect admission starts nothing on failure or uncertainty. Terminal
write failure never invents success: an uncommitted Notification outcome remains
running for startup recovery to mark `unknown/core_restarted`. A failed Function
completion without a committed terminal row remains running for
`recover_invocations` to mark `unknown/core_restarted`; an indeterminate commit
can leave a committed terminal row that recovery preserves. The safe internal
response retains the Invocation ID. Existing terminal rows are never overwritten. A failed or
uncertain Automation admission holds attempted Run IDs in memory and uses one
fresh bounded cleanup transaction scoped to those IDs to interrupt confirmed
present, still-running, never-launched Runs with `executor_fault`; cleanup failure
stays unresolved for startup recovery and leaves committed Skips, sequence
evidence, and unrelated Runs untouched.

Terminal writes arm the 5-second write budget once per attempt. Expiry interrupts
SQLite with `SQLiteCode(9)` and blocks `COMMIT`; `commit_write` distinguishes a
known rollback from an indeterminate outcome. Failure surfaces a safe internal
result or unresolved Automation evidence and leaves rows for recovery; independent
future operations proceed when their own writes succeed. Only `SQLITE_BUSY` on
replayable terminal writes retries the same proposal and timestamp, and no retry can
enter dispatch. No sticky admission or readiness failure, automatic retry, resend,
or replay follows from these classes.

Stage-scoped service matrices pin raw versus typed failures, conflict identities,
dispatch counts, and terminal Invocation identity. Real SQLite suites
([attempts_tests.blood](../../blood/hearthd/src/core/notifications/attempts_tests.blood),
[attempt_completion_tests.blood](../../blood/hearthd/src/core/notifications/attempt_completion_tests.blood),
[invocations_tests.blood](../../blood/hearthd/src/core/adapters/invocations_tests.blood),
[invocation_completion_tests.blood](../../blood/hearthd/src/core/adapters/invocation_completion_tests.blood),
[write_budget_tests.blood](../../blood/hearthd/src/storage/write_budget_tests.blood),
[commands_tests.blood](../../blood/hearthd/src/core/devices/commands_tests.blood)) inject
initial and terminal faults, verify absent or retained rows, restart without replay,
and reject reserved collisions. Protocol and Automation owner tests pin precedence
and reconciliation distinctions. Synthetic service faults characterize the seam;
they are not database-outage reproductions. See [testing](../guides/testing.md).
