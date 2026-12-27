# Native service lifecycle and worker guide

Use this map when adding or reviewing admission, workers, storage writes, or
service boundaries. Compare an existing primitive and a consumer before
introducing local bookkeeping. Source comments define the full contracts; this
guide identifies the owner to start from.

## Choose the owner

| Need | Shared owner | Consumers |
| --- | --- | --- |
| Admit and drain Core operations | [`runtime.Ingress`](../../blood/hearthd/src/runtime/ingress.blood) and `CoreSender` | public routes, Adapter registration, reports, events, health, catalogs, availability, destinations, mappings |
| Queue provider work and collect its reply cell | [`runtime.WorkQueue`](../../blood/hearthd/src/runtime/tickets.blood), `Pending`, `Collection`, [`Worker`](../../blood/hearthd/src/runtime/worker.blood) | Adapter workers, simulator control, provider workers |
| Cancel, join, and fence a worker generation | [`runtime.Lifetime`](../../blood/hearthd/src/runtime/lifetime.blood), `WorkerControl`, `Worker.shutdown`, `Worker.reap` | supervisor and application loop |
| Bound a terminal write after dispatch | [`storage/write_budget.blood`](../../blood/hearthd/src/storage/write_budget.blood), [`storage/commit.blood`](../../blood/hearthd/src/storage/commit.blood) | `Deliveries`, `Invocations`, `Commands`, Automation cleanup |
| Cancel a synchronous read from its caller | [`storage/read_cancellation.blood`](../../blood/hearthd/src/storage/read_cancellation.blood), `ReadProbe` | `api.Server.state_read` for HTTP history and state-change queries |
| Keep an effect reservation until terminal storage resolves | [`deliveries.blood`](../../blood/hearthd/src/deliveries.blood), [`invoking.blood`](../../blood/hearthd/src/invoking.blood), `Commands` | Core writer turn |
| Recover interrupted work at boot | module recovery operations | `core.notifications.recover`, `core.adapters.recover_invocations`, `core.automations.recover` |

One supervisor owns configuration, signals, exporter, admission, and drain. One
Core writer runs short domain transactions; readers take consistent snapshots.
Never wait on provider work, queue capacity, sleeps, or joins on the writer loop.
Each configured Adapter instance owns one joinable native Blood thread with
asynchronous transfers or joined blocking helpers. Core and Adapter instances
communicate only through in-process calls and bounded typed handoffs.

## Joining and cancellation are different

**Ingress** admits Core work into one 128-slot queue. `Ingress.close` stops
admission. `Ingress.drain` discards unprocessed requests and releases their reply
cells; neither joins producers. `CoreSender` hands off with `try_send` and waits
only until the caller's absolute monotonic deadline. A full or expired handoff
reports Busy; a closed queue reports Closed; a successful handoff whose reply is
lost or late reports Indeterminate, including the original report identity where
one exists. The writer rechecks the active generation and deadline before applying
work. Never resubmit an operation after Indeterminate.

**WorkQueue** holds one 16-slot FIFO per Adapter generation shared by
Notification, Command, and Function tickets. `try_send` returns the item on Full
or Closed, and `Worker.enqueue`, `enqueue_command`, and `enqueue_call` report
typed Busy or Closed before work. `Pending` owns one completion cell; only the
writer's `collect` polls it, without blocking the writer. `Collection`
distinguishes Waiting, Answer, UnstartedExpired (work never began), Expired (work
may have begun), Discarded, Stopped, Fenced, and Unavailable. A claim has exactly
one winner between handoff and cancellation, so losing cancellation means work may
have begun. A missing route or mismatched generation fences even a timely reply.

**Worker** owns its joinable thread and generation. The monotonic watchdog arms
only when queued work or a due timer requires a loop turn. Fifteen seconds without
service marks the worker stalled; idle time and slow asynchronous transfers alone
never trigger it, while request deadlines still apply. On stall, exit, or loss the
supervisor closes the queue, fences the route, ends the generation with
`hearth.worker_stalled`, `hearth.worker_exited`, or `hearth.core_restarted`,
records offline health, and marks the Adapter unhealthy with that reason code.
Late answers cannot revive a fenced generation. Orderly shutdown records runtime
end reason `stopped` and health reason `hearth.stopped`.
`Worker.shutdown` requests stopping; `Worker.reap` joins the thread and its
controls. Cancel and join off the writer loop before replacement. A wedged native
call leaves other instances usable, but replacing that instance requires an
operator process restart; a trap stops everyone.

**Write budget** is a separate 5-second monotonic deadline armed once per terminal
write attempt after dispatch. `arm_write_budget` refuses an already expired
deadline, an open transaction, a read, or an active budget. SQLite's progress
handler interrupts a long statement with `SQLiteCode(9)`; `commit` rechecks
expiry before committing, and `commit_write` returns `RolledBack(error)` only
when rollback succeeds and `Indeterminate(error)` otherwise. Owners clear the
budget on every exit and classify code 9 as a timeout or canceled read, not as
success or retry permission. Only `SQLITE_BUSY` on replayable terminal writes
retries the same proposal and timestamp; retry never enters dispatch.

**Read probe** lets an HTTP read stop SQLite work when the peer disconnects.
SQLite checks the probe during statement progress and returns `SQLITE_INTERRUPT`;
history and state-change owners map that interrupt to `query_canceled` (503),
while other storage failures remain internal. A read probe is not a shutdown join.

For each primitive, a wait timeout ends the wait rather than proving work exited.
Ingress drain discards pending work. Worker shutdown requests cancellation, and
`Worker.reap` joins. `Deliveries`, `Invocations`, and `Commands` finish
before the supervisor stops or SQLite closes. An unresolved transaction fences in
memory and leaves durable rows for startup recovery
([application_drain.blood](../../blood/hearthd/src/application_drain.blood)).

## Keep policy with its owner

- The supervisor owns configuration, signal handling, admission, and drain order.
  The Core writer owns short transactions, recovery, retention, and direct
  in-process Fact handoff. Storage owns SQLite, commit classification, write
  budgets, and read probes; module services own row conversions and durable
  outcomes.
- Adapters own provider protocol, credentials, transports, and provider
  keepalives. Core owns projection, policy, and persistence. A provider failure
  isolates to its instance instead of becoming a module-wide fault gate.
- Adapters owns one health record and revision on `adapter_instances`. Devices
  reads it with `entity_availability_current` in one snapshot. Availability
  failure cannot undo health or restore routing.
- Operation persistence failures stay operation-scoped; see
  [persistence error contracts](persistence-error-contracts.md). They do not gate
  unrelated writes or readiness.
- Public readiness is separate from provider health. During startup the process
  serves `/healthz` 200 on its HTTP listener, `/readyz` 503, and 503
  startup-in-progress for other requests. After recovery completes, readiness
  reports the writer and admission as serving and 200 independently of provider
  success; it withdraws when admission stops or shutdown begins.
  ([api/startup.blood](../../blood/hearthd/src/api/startup.blood))
- Simulator control is enabled only by configured `kind: simulator` instances.
  Configuration rejects any non-numeric-loopback HTTP address when such an
  instance exists, and the HTTP surface binds numeric loopback. Other providers
  stay disabled unless configured.
- Shutdown closes new external work, ordinary reports, automatic Fact admission,
  sequence admission, and schedule admission together. It drains Agent, then
  Runs, Functions, Notifications, and Devices/Commands. Reserved dependencies,
  including linked evidence, commit without new automatic Runs and count
  suppressed triggers. Core serves completions until workers, helpers, watchers,
  and pruning have joined, then closes storage and flushes telemetry.
- When existing semantics differ, record the difference in review before deciding
  whether to extend the shared owner or keep a module-specific operation.
