# Architecture

**Status:** Evolving; only constraints backed by accepted decisions are stated here.

Hearth serves one trusted household. It is intended to replace Home Assistant
in operation, but may depend on specialist protocol services. The disposable
Home Assistant migration Adapter has been removed; first-party Adapters connect
directly to their upstream systems. `hearthd` is the single native Blood Core
daemon with all first-party Adapter workers in-process. `hearth-web` serves the
dashboard from a separate container. The [glossary](../../GLOSSARY.md) defines
the domain language used here.

## Accepted constraints

### Ownership and boundaries

Core owns the household model and durable SQLite evidence. Adapter workers
translate between external systems and Hearth's typed SDK contracts. Vendor
payloads, credentials, connections, and device-specific policies stay in
Adapter packages and their configuration; canonical Device and Entity models
do not depend on Home Assistant or upstream protocol vocabulary. Adapter
Functions may have opaque Adapter-defined schemas and payloads; Core validates
their structure without branching on Function names or vendor fields.

The `adapters` module owns runtime generation identity, authoritative Adapter
health, Function catalogs and Invocation evidence. The `devices` module owns
Devices, Entities, Bindings, State, Commands, Entity Events, effective
availability and Device Facts. The
`automations` module owns definitions, Runs, admission, schedules, sequences
and execution evidence. The `notifications` module owns destinations and
immediate Notification Attempts. The `views` module owns validated dashboard
definitions and composition, and the `agent` module owns conversation history
and turn state. Each module owns its tables and domain rules in the shared SQLite
schema under `blood/hearthd/src/storage`; cross-module reads are narrow,
transaction-local snapshots for current runtime, health, availability, mappings
or Command evidence.

Assembly in [application](../../blood/hearthd/src/application.blood) owns the
single writer turn, HTTP server, readiness, Agent turns, provider startup and
shutdown. [supervisor](../../blood/hearthd/src/supervisor.blood),
[runtime](../../blood/hearthd/src/runtime/worker.blood) and
[providers](../../blood/hearthd/src/providers.blood) own worker threads,
generations, fencing and native provider libraries. Separate domain operations
use separate commits, including the Devices-to-Automations Fact handoff.

The Core implementation uses Blood 0.0.23, SQLite through
[blood/hearthd/native/sqlite.c](../../blood/hearthd/native/sqlite.c), and native
provider and transport libraries. Go, NATS, JetStream, Echo, Huma, an external
message broker and internal wire contracts are not part of the runtime.
[blood/sdk](../../blood/sdk/package.blood) builds as a standalone typed library
without Core, provider, SQLite or transport dependencies; Adapters import the
SDK, never Core. SDK definitions and schemas supply the compatibility
vocabulary, and `scripts/blood-catalog` derives
`contracts/state-fields/v1` and `contracts/operation-parameters/v1` for the
web application. See [workspace](../../blood/workspace.blood),
[entity types](../../blood/sdk/entitytypes/) and
[units](../reference/units.md).

### Identity and Adapter activation

A Device groups independently addressable Entities. Hearth assigns stable
canonical IDs; names and external IDs are metadata or mappings, not identity.
An Adapter-scoped stable Binding key preserves identity when an external ID
changes. Ambiguous conflicts require reconciliation. Registration commits the
Binding, Device, submitted Entities, mappings and availability baselines
atomically before returning IDs. It is additive: omitted Entities stay
unchanged. Entity type, established unit interpretation and a known quantity
kind cannot change or disappear; a quantity kind can become known once. Invalid
interpretation rejects the whole batch without changing State or history. See
[registration](../../blood/hearthd/src/core/devices/registration.blood),
[support mapping](../../blood/hearthd/src/core/devices/support_mapping.blood)
and [units](../reference/units.md).

Each configured Adapter instance has at most one active runtime generation.
Activation creates a `run_` identity, records the activation time as
`claimed_at` with software name and version, rejects an already-online
instance, clears retirement, and records `unknown` with
`hearth.awaiting_health`. A fresh instance starts at health revision 1; each
replacement activation advances the health revision. The supervisor binds one
process-local generation number to the instance's SDK port and inbox. Queued
Commands, Notifications, Function calls and queued ingress check that generation
and their deadline; a fenced or replaced generation cannot revive through a late
reply. The runtime ID is neither the stable Adapter identity nor an
authentication credential. There is no lease, heartbeat, renewal, expiry sweep
or takeover. See [health](../../blood/hearthd/src/core/adapters/health.blood),
[lifetime](../../blood/hearthd/src/runtime/lifetime.blood) and
[tickets](../../blood/hearthd/src/runtime/tickets.blood).

The SDK owns typed registration, reporting, health, availability, catalog,
destination, inbound work and owner-scoped mapping views. It holds no durable
state, local outbox or availability and mapping caches. One receive returns the
oldest typed work item with its single-use linear reply handle. An accepted
Command grants the only capability that can submit Command-linked Observations;
its deadline cannot exceed the Command deadline, and returning from the handler
does not cancel it. Handler calls can overlap, including on one Entity;
Adapters are concurrency-safe and serialize when upstream requires it. Core and
Adapters exchange typed values through these ports rather than serialized
envelopes or subjects. See [SDK ports](../../blood/sdk/src/ports.blood) and
[SDK identities](../../blood/sdk/src/identity.blood).

### Observation and State

An Observation is an Adapter's value report, not proof of physical truth. Core
records each first-seen report and its disposition transactionally. Accepted
reports advance State in Core receive order, even when the value is unchanged;
diagnostic source times do not determine ordering. Current support validates
incoming values, but equality does not reinterpret stored State under support
restrictions narrowed after acceptance. Rejected history retains a code, not
the raw value. A never-observed Entity has null State. The Observation backing
current State remains retained until superseded.

Reports arrive through the Adapter's generation-bound `CorePort`. There is no
broker stream, consumer acknowledgement or inbox redelivery. A committed report
returns a receipt; a full handoff or closed port returns `Busy` or `Closed`,
storage failure returns `Storage`, and a lost reply after handoff returns
`Indeterminate` with the original Observation ID without authorizing a retry
of an effect. A duplicate report ID never projects State twice. Core does not
buffer input for offline protection: an uncommitted report can disappear, and
Adapter workers own in-process retry within their deadline.
`observation_retention` defaults to 30 days with an 8-day minimum; pruning
never removes the Observation backing current State, and duplicate-source
retention ends with history retention. See
[projection](../../blood/hearthd/src/core/devices/projection.blood) and
[retention](../../blood/hearthd/src/core/devices/retention.blood).

### Entity Event durable history

An Entity Event reports a named occurrence, not State or a Command outcome.
Acceptance means the report passed processing-time checks, not that it proves
physical truth or causation. Core records accepted and rejected reports without
changing State, Commands, Bindings, enablement, health or availability.
Rejections retain a code only: `stale_runtime`, `unknown_entity`,
`wrong_adapter`, `entity_disabled` or `unsupported_event`. Repeating an Event ID
with the same fingerprint returns `Duplicate`; the same ID with different
content returns `Conflict`; first-recorded evidence wins. A new ID is a new
occurrence even when its name repeats. An accepted new Event produces a Device
Fact; rejections, duplicates and conflicts produce none. Event reports use the
same generation-bound Core port as Observations, with no broker acknowledgement.
SQLite retains Event history and duplicate protection for 30 days from Core
record time. Public Event history exposes the event ID, Entity, reported name,
disposition, rejection code and diagnostic timestamps, never Adapter, runtime
or correlation IDs, fingerprint, receive order or raw envelopes. Rejected
reports for an unknown Entity have no browse route. See
[events](../../blood/hearthd/src/core/devices/events.blood),
[event history](../../blood/hearthd/src/core/devices/event_history.blood),
[api events](../../blood/hearthd/src/api/list_entity_events.blood).

### Device Fact delivery and recovery

The Devices transaction commits reception, history, rollups, State changes and
any Command satisfaction together. Only a first-seen accepted Observation or
Entity Event returns a linear `DeviceFact`. Rejections, duplicates, conflicts
and Command transitions return none. A linked Observation that satisfies a
Command still creates its own Observation Fact. A known rollback or
`Indeterminate` commit result consumes any candidate Fact and returns failure
without granting dispatch.

The Core writer consumes the returned Fact once before the next unrelated write.
It offers the committed body to live Device Facts watchers and HomeKit's
in-process bridge, then hands it to Automations admission in the same writer
turn. Automations advances sequences in original `receive_order` and records at
most one Run or Skip per matching Automation, even for multiple Triggers, in a
separate transaction. A Fact older than the 30-second cutoff produces a
`stale_fact` Skip. The unique retained `(fact_id, automation_id)` index keeps
retained admission evidence unique; there is no `automation_fact_receipts`
table, public Fact admission, outbox, retry or replay.

A crash or kill after the Devices commit can lose the trigger. No process retains
the Fact for retry; a missing Automation commit is not repaired on restart, and
the accepted reading or Event remains in SQLite as evidence. A failed Automation
commit keeps the Devices commit; Core reports the admission gap and never retries
admission or launches an effect. An uncertain Automation commit launches
nothing; Core uses one fresh bounded cleanup transaction scoped to attempted Run
IDs to interrupt only still-running unlaunched Runs with `executor_fault`.
Committed Skips, sequence evidence and unrelated Runs stay untouched. Cleanup
failure leaves an unresolved status for startup recovery. During shutdown Core
consumes automatic Facts without admitting new Runs and logs the visible
suppressed count.

Live browser Device Facts use `GET /v1/debug/device-facts/stream` with
`text/event-stream`. Every connection receives `gap` with reason
`connected`. Core uses process-local sequence numbers, keeps a 64-entry shared
watcher backlog, sends at most one frame per client per writer turn, ignores
replay cursors and sends `gap` with reason `overflow` before resuming live
when a client falls behind. A disconnected writer or failed stream write ends
its stream; backpressure does not block admission. The stream is not history; Observation and
Event history own durable browsing. No NATS inspector, broker WebSocket or
`/nats-monitor` proxy exists. HomeKit consumes in-process Fact changes and
rereads canonical snapshots on gaps. Command history, not Device Facts, is
authoritative for Command lifecycle. Device Facts and SSE exclude secrets and
have only the HTTP trust boundary. See
[Device Fact](../../blood/hearthd/src/core/devices/fact.blood),
[watchers](../../blood/hearthd/src/api/facts.blood),
[automation admission](../../blood/hearthd/src/core/automations/admission.blood)
and [HomeKit watch](../../blood/adapters/homekit/src/watch.blood).

### Canonical read projections

Core stores canonical values and rollups; household units are a read-time
projection and never alter writes, raw audit history or Facts. Detail and
aggregate reads return canonical and display values from the same evidence.
Forecasts are snapshots, not current measurements, and do not enter the scalar
history catalog. See [read units](../reference/units.md),
[history queries](../reference/history-queries.md) and
[State changes](../reference/state-changes.md).

The SQLite schema is marked by `hearth_schema` with version 1 and a fixed
`legacy_receive_order` cutoff. Normal startup opens only an existing
recognized file; only explicit `--create` creates a fresh marked file at an
unused path. Offline `hearthd migrate --from SOURCE --to TARGET` converts a
stopped v0.46.0 Goose 36 original into a new file without mutating the source.
See [schema](../../blood/hearthd/src/storage/schema.blood) and
[migration and rollback](adapter-health-projection.md#migration-and-rollback).

### Health, availability and enablement

Adapter health is one authoritative record in `adapter_instances`, with
evidence in `health_transitions` and runtime rows in `adapter_runtimes`.
Devices computes effective Entity availability in its read snapshot from that
record and eligible reports in `entity_availability_current`. There is no
copied health projection, refresh loop, outbox, broker obligation or
`hearth.awaiting_adapter_projection` result. A report is eligible only for the
active, non-retired generation while health is healthy and at the exact current
health revision; otherwise it fails with `StaleGeneration` or
`StaleRevision`. Reports from an older generation or revision never restore
availability. Approved idempotent availability request IDs retain their
original receipt, and conflicting bytes under one ID fail with `Conflict`.

Health and availability histories merge Entity rows with their owner Adapter's
transitions in `health_transitions.receive_order`. The stored
`hearth_schema.legacy_receive_order` cutoff excludes Adapter transitions
already represented by legacy projected Entity history. Adjacent equal
`(status, reason)` pairs collapse before paging while `since` stays at the
first row of the pair. See
[Adapter health and effective availability](adapter-health-projection.md).

Enablement is a separate, reversible Core decision. New Entities default to
enabled; registration may set only their initial value. Management and the
owning Adapter may set enablement idempotently, with the last committed change
taking effect. A disabled Entity retains its identity, metadata, history and
last State. Core rejects new Commands and ordinary Observations; only a matching
linked Observation for an active pre-disable Command may still update State and
satisfy that Command. Disabled event sources reject Events without such an
exception. Availability reports can still be made while disabled and persist
until re-enablement unless the generation or health revision changed.

An unhealthy owner causes a new Command to fail before dispatch. Unknown health
is attempted only with an active runtime route; an unavailable Entity with a
healthy owner is also attempted. A fresh Adapter rejection may report
`entity_unavailable` without changing availability. Disablement takes
precedence.

### Commands and other effects

Commands are immediate, deadline-bounded attempts, not desired-state queues.
Admission validates the supported Operation, enablement, authoritative health
and active runtime route, then persists `requested` with a `cmd_` identity, a
`cor_` correlation ID, parameters and the Operation policy deadline before
dispatch. A full instance ingress or worker queue refuses admission before
insertion. Core continues an admitted lifecycle even if the HTTP caller
disconnects, dispatches even if current State matches, and allows overlapping
Commands with independent outcomes. Status values are `requested`,
`accepted`, `satisfied`, `dispatched`, `entity_disabled`, `interrupted` and
terminal failures `adapter_unhealthy`, `entity_unavailable`, `rejected`,
`outcome_timeout` and `internal_failure`.

For an observed Operation, acceptance is not satisfaction: a linked
post-dispatch Observation must meet the pinned operation, parameters, runtime,
correlation, timing and deadline policy. Core commits satisfaction with State
projection in the Devices transaction. A dispatched Operation completes on
durable acceptance as `dispatched` without inventing State. State may change
again immediately afterward. Startup marks unfinished Commands `interrupted`
with `core_restarted`; it never replays them. An Adapter's evidence is not proof
of a physical effect. See
[command admission](../../blood/hearthd/src/core/devices/command_admission.blood)
and [completion](../../blood/hearthd/src/core/devices/command_completion.blood).

Function Invocation admission pins the active runtime generation, catalog
revision, validated arguments, descriptor and deadline of 100 to 60000
milliseconds before at most one application request. The catalog is immutable
per runtime generation: repeating registration for the same generation keeps
the revision, while a replacement generation registers a new revision.
Discovery remains visible offline, while calls require an active non-ended
runtime rather than healthy upstream evidence. Core never reroutes, retries or
replays an Invocation. A late or invalid result, a timeout or startup recovery
yields `unknown` (with `core_restarted` on startup); explicit failure stays
retained, and only retained success advances a Function Step. Output is
validated against the pinned result schema. See
[Adapter Functions](../reference/adapter-functions.md),
[catalog](../../blood/hearthd/src/core/adapters/functions.blood) and
[invocations](../../blood/hearthd/src/core/adapters/invocations.blood).

Notification Attempts are immediate durable evidence, not queued sends.
Notifications reserves an `ntf_` Attempt with destination route, local key,
runtime generation, content and a 10-second deadline before dispatch; an
unavailable destination or refused admission finishes as `not_sent` with a
reason such as `destination_unavailable`, `adapter_busy` or
`deadline_expired`. Provider acceptance requires provider-specific evidence:
Discord and WhatsApp require a valid provider receipt, while simulator
acceptance may have no receipt. Acceptance means provider acceptance, not
delivery or readership. A crash or lost reply leaves the Attempt `unknown`
(`core_restarted` on startup) and Core never re-sends it. Notifications owns
admission, persistence and history; an HTTP caller leaving after admission does
not cancel it. An Automation Notification Step reserves one Attempt and advances
only after provider acceptance is retained. See
[notifications](../reference/notifications.md) and
[attempts](../../blood/hearthd/src/core/notifications/attempts.blood).

Persistence failures are operation-scoped. A failed admission write prevents
external work; an uncertain outcome never authorizes replay. Independent future
operations may proceed after their own writes succeed. A past failure must not
permanently close module admission or fail readiness until restart. See
[ADR 0026](../adr/0026-scope-persistence-failures-to-operations.md) and
[persistence error contracts](../reference/persistence-error-contracts.md).

### Automation and Agent

Automations receive Device Facts directly from the Core writer after Devices
commits, not through a broker consumer. Admission advances matching sequences,
evaluates coherent Conditions and records at most one Run or Skip per matching
Automation with retained Fact provenance. An Automation has at most one active
Run; manual and SubAutomation invocation can admit disabled definitions. There
is no execution retry, broker redelivery or crash replay. Startup interrupts
unfinished Runs and step executions with `core_restarted`. Active and overdue
sequence timers discard the old attempt and require a fresh report and full
duration; schedules never catch up missed instants. See
[ADR 0021](../adr/0021-drive-automations-from-device-facts.md),
[timer recovery](../../blood/hearthd/src/core/automations/timer_recovery.blood)
and [schedules](../reference/automation-schedules.md).

Runs execute immutable definition snapshots. Admission Conditions use coherent
current State and three-valued logic. Reached branches evaluate fresh State and
record their decisions before effects; an unknown branch result fails rather
than selecting a fallback. Earlier effects are not undone. Nested Automations
admit separate Runs and the parent waits for durable child success; busy targets
fail rather than queue. Delay waits hold the Run active and restart interrupts
them. Function Steps pin a declared-contract fingerprint, permitting a
replacement Adapter runtime with the same contract while failing changed
contracts without dispatch. Notification and Function Steps advance only on
their retained success evidence. See
[Conditions](../reference/automation-conditions.md),
[branching](../guides/automation-branching.md),
[reusable Automations](../guides/reusable-automations.md),
[delays](../guides/automation-delay-steps.md),
[Function Steps](../guides/automation-function-steps.md) and
[schedules](../reference/automation-schedules.md).

The Agent is required in Core and uses the shared MCP tool catalog in memory
alongside its native dashboard authoring tool. It presents validated view
drafts; saving or replacing a dashboard requires explicit browser action, with
revision checks for replacement. The `views` module owns saved definitions,
while Devices owns field interpretation and history queries. Artifacts remain
in committed tool results; unsupported stored content remains recoverable
without automatic rewriting. The Blood agent loop and
[model stream](../../blood/transport/src/model_stream.blood) own turn execution
and tool-call validation. Provider continuation metadata and native call
identity remain with each conversation's pinned provider; switching provider
requires a new conversation. Core owns each turn: it outlives the request that
started it and ends with its reply, a failure, its own deadline or Drain. For
scheduled starter questions, Core builds a household digest from Devices and
Automations through
[household digest](../../blood/hearthd/src/core/agent/household_digest.blood).
See [dashboards](../reference/dashboards.md) and
[Agent skills and continuation](../reference/agent-skills.md).

### Transport, recovery and shutdown

`hearthd` serves its HTTP API, `/healthz`, `/readyz`, `/docs`, OpenAPI
documents, `/schemas/...`, `/mcp`, Agent SSE and live Device Facts SSE on one
native HTTP listener. Public document and schema routes resolve fixed embedded
assets; unknown API paths preserve problem responses, and `hearthd` does not
serve the dashboard single-page application. The separate `hearth-web`
container serves the React dashboard and proxies API, MCP, schema, docs, probe
and stream paths same-origin to `hearthd`. See
[asset routes](../../blood/hearthd/src/api/asset_routes.blood),
[assets](../../blood/hearthd/src/api/assets.blood) and
[web proxy](../../web/nginx.conf.template).

HTTP and MCP map their own contracts over shared domain services; neither
transport imports the other. `/mcp` is stateless Streamable HTTP on the same
listener, with no separate process, port or authentication. It validates
advertised input schemas before handlers, owns its result and error projections,
and shares its catalog with the Agent. HTTP errors use the Problem Details
representation; the [Command HTTP operation](../../blood/hearthd/src/api/execute_entity_command.blood)
owns its Command error statuses. Protocol boundaries preserve domain error
identities and safe fallbacks rather than sharing a universal transport policy.
See [MCP errors](../reference/mcp-errors.md),
[route names](../../blood/hearthd/src/api/route_names.blood) and the
[operation-local convention](../../CODING_STANDARDS.md#keep-transport-operations-in-operation-local-files)
for transport handlers.

HTTP is unauthenticated and has no CORS headers. Examples bind loopback by
default; non-loopback binding is an explicit trusted-network operator choice.
Any public or remote exposure needs an operator-managed trusted network or
external authentication boundary. Configuration uses explicit Adapter
instances in YAML (`adapters:` with `kind`, `adapter_id` and kind-specific
`settings`). Flags override `HEARTHD_*` environment variables, which override
YAML, which overrides built-in defaults for household settings. Startup rejects
unknown fields, duplicate IDs, inline credentials, unresolved required
references, obsolete broker settings and invalid household, Agent or Adapter
settings before workers start. An explicit `--config` or `HEARTHD_CONFIG` path
must exist. The selected Agent provider requires its startup environment
credential (`HEARTH_OPENAI_API_KEY`, `HEARTH_OPENCODE_GO_API_KEY` or
`HEARTH_FIREWORKS_API_KEY`), read once and never logged, persisted or echoed.
Adapter secrets come from environment names or files and are redacted from
diagnostics and URLs. Simulator instances run only for explicit
`kind: simulator` configuration, require the HTTP listener to bind a numeric
loopback address, and enable simulator control routes only then. See
[config](../../blood/hearthd/src/config.blood),
[Agent settings](../../blood/hearthd/src/agent_settings.blood) and
[provider settings](../../blood/hearthd/src/provider_settings.blood).

`/healthz` reports process liveness. `/readyz` returns 503 during startup
recovery and listener handoff and 200 once the writer and admission serve; it
withdraws during drain or after a startup or dispatch failure. Readiness does
not promise provider health, backlog exhaustion or report progress. A worker
loss marks its own Adapter offline without stopping reads or other workers.

Shutdown closes public admission and cuts between writer turns after the
preceding committed Fact handoff. Core refuses new external work, ordinary
reports, automatic Fact admission, sequence admission and schedule admission.
It closes Agent admission and streams, drains Runs while reserved Function and
Notification paths remain available, completes retained Notifications,
Function Invocations and Commands, honors reserved linked evidence without
admitting new automatic Runs, and joins workers after their routes are fenced.
The supervisor records `stopped` on each runtime and offline `hearth.stopped`
health before join. A timed-out wait is not evidence that a worker exited. If a
writer transaction remains unresolved, Core abandons shutdown writes, fences in
memory and leaves durable rows to startup recovery. After workers join, Core
stops HTTP, closes watchers and closes SQLite. See
[application](../../blood/hearthd/src/application.blood) and
[platform lifecycle](../reference/platform.md).

Process crashes and power loss have different bounds. SQLite uses WAL and
`synchronous=NORMAL`: recovery guarantees cover process crashes, while host
power loss can erase a recent commit even after a real external effect. Startup
fences abandoned Adapter generations with `hearth.core_restarted`, interrupts
unfinished Commands and Runs, marks running Invocations and Notification
Attempts `unknown`, and discards active or overdue sequence timers. Committed
evidence survives; uncommitted input disappears. A crash after a Devices commit
but before Automation admission can lose the trigger. No broker or outbox holds
unprocessed input, and no unfinished effect is replayed. See
[recovery](../../blood/hearthd/src/application_recovery.blood) and
[storage](../../blood/hearthd/src/storage/sqlite.blood).

### External system boundaries

First-party Adapters use the SDK, run in-process, and normally keep no local
durable state. Their external systems and specialist protocol services,
including operator-managed MQTT brokers, remain outside Core. Detailed
capabilities, configuration, evidence rules and limitations belong in their
guides, not in Core's Entity model. The
[HomeKit bridge decision](../adr/0028-allow-a-stateful-homekit-bridge-adapter.md)
allows an exception for bridge-owned configuration and pairing state.

- [Zigbee2MQTT](../guides/zigbee2mqtt.md) uses MQTT on an operator-managed
  broker. Health requires explicit availability, a reconciled inventory and
  proven non-optimistic global behavior. Commands serialize per Device; observed
  outcomes require fresh matching reports. Multi-property State must come from
  complete same-message evidence, not assumed freshness of cached siblings.
  The v1 MQTT boundary is unauthenticated plain TCP on a trusted network.
  The [capability guide](../guides/zigbee2mqtt-capabilities.md) owns the mapping.
- [Ecowitt](../guides/ecowitt.md) uses a private MQTT connection and secret
  PASSKEY for one configured station. Slot identities survive hardware
  replacement. Invalid measurements do not suppress valid siblings or become
  zero; fresh reports are needed to restore availability. Secrets and raw
  reports must not enter diagnostics.
- [Z-Wave JS](../guides/zwavejs.md) uses the operator-managed server and
  controller, not network management in Hearth. Node-slot identity can be
  reused by replacement hardware. Sleeping actuators are excluded because
  upstream could defer writes past the deadline. Fresh correlated polls, not
  potentially optimistic update echoes, provide linked evidence. A timed-out
  write may still have a physical effect and closes its connection generation.
- [ESPHome](../guides/esphome.md) defaults to encrypted Native API connections;
  plaintext requires explicit permission and encryption never falls back to it.
  A socket write permits acceptance, and a matching pushed or same-generation
  cached value can supply evidence. Neither proves a physical effect. Cover
  Stop can miss its deadline while its link write is still pending and is not an
  emergency-stop guarantee. Ratgdo position and remote lockout do not prove
  physical closure or security. Physical multicast enrollment and long-running
  behavior remain unverified. See also
  [thermostats](../guides/esphome-thermostat.md).
- [August](../guides/august.md) is monitoring-only. Control remains blocked;
  separately authorized direct-response and timestamp checks on the intended
  firmware, implementation and a supervised trial are prerequisites. Cached
  State, HTTP success or passive push alone cannot establish availability
  recovery; push cannot invent timestamps or reachability.
- [Levoit](../guides/levoit.md) is an explicit exception to measured outcome
  evidence: after cloud acknowledgement it publishes requested control values
  as linked optimistic Observations, without a confirmation read. They enter
  State, history and Automations and later polls can overwrite them with stale
  snapshots. It does not synthesize sensor readings or retry mutations. This
  exception does not apply to other Adapters.
- [Pirate Weather](../guides/pirateweather.md) uses periodic acquisition for
  health, availability and State; on-demand forecast Functions do not change
  State. Missing measurements do not become zero and forecasts are not current
  readings.
- [AccuWeather](../guides/accuweather.md) also polls periodically; one forecast
  request yields today's allergy levels and the multi-day outlook. A missing
  level stays unavailable rather than becoming zero.
- [Discord](../guides/discord.md) owns its webhook credential and one bounded
  HTTPS POST per invocation without retries; concurrent Notifications and
  Functions use independent transfers. Its health describes local readiness,
  not a provider probe. Refusals are final while redirects and server errors are
  uncertain.
- [WhatsApp](../guides/whatsapp.md) is a personal outbound-only companion for
  one agent and one opaque creator recipient. Availability is limited by country
  and account, chats are not end-to-end encrypted, and health describes local
  readiness rather than a provider probe. It permits one active send, opens a
  fresh HTTP/1.1 connection per attempt, sends one bounded POST per invocation
  without redirects or retries, and never polls at runtime.
- [HomeKit](../guides/homekit.md) registers management Functions but no Devices.
  It uses the in-process bridge port to read Core inventory, submit Commands and
  watch Device Fact changes, coalesces refreshes and rereads canonical snapshots
  on gaps. It stores pairing material, exposures and accessory identifiers in
  private files under its configured data directory, including `bridge.json`
  and HAP epochs.

## Undecided

Production deployment orchestration, physical-device validation of specific
hardware and later roadmap technology choices remain proposals until reviewed.
