# Hearth glossary

Hearth is a home automation system intended to operate independently of Home
Assistant while remaining compatible with specialist protocol services.

## Language

**View artifact**: An immutable, validated interface definition retained in a
committed agent tool result. It is not a saved dashboard.

**Dashboard draft**: The browser's working view definition. Manual edits and
generated revisions remain drafts until explicitly saved.

**Starter question**: A suggested prompt offered in an empty conversation.
Tapping one sends its prompt immediately. Core generates them from a household
digest on a schedule, and the browser falls back to fixed questions. A starter
question must not request a Command. Core drops any that starts with a command
verb. See [starter questions](docs/reference/agent-skills.md#starter-questions).

**Question**: A choice the agent asks the person to make, with two to six
answers to pick from. Asking ends the agent's turn. The person's pick, or a reply
in their own words, starts the next turn. See
[Questions](docs/reference/agent-skills.md#questions).

**Saved dashboard**: An independently persisted view definition with resource
references and a revision checked on replacement or deletion. It renders current
data without its source conversation or a model request.

**Read binding**: A declarative resource identity and bounded read requirement
in a view card. It cannot execute effects and is distinct from an Adapter Binding.
See [dashboards](docs/reference/dashboards.md).

**State field**: A scalar projection of Entity State at a JSON Pointer, derived
from its schema. The empty pointer selects the root.

**Quantity field**: A numeric State field with a canonical unit and optional
quantity kind. Schema annotations may fix these or reference Entity support.
See [units](docs/reference/units.md).

**Household unit system**: The household-wide `metric` or `us` display choice.
The backend projects ordinary numeric reads; stored State, Commands and
Automation operands remain canonical. See [read units](docs/reference/units.md).

**Functional replacement**: A Hearth installation providing required household
behavior without Home Assistant in operation. Specialist protocol services may
remain.

**Adapter**: A worker inside `hearthd` translating between one configured
external system and Hearth's typed SDK contracts. An **Adapter instance** is one
configured occurrence identified by a stable household-scoped slug.

**Adapter health**: The authoritative assessment of whether an Adapter instance
and its configured external system can be used: `unknown` before the active
worker reports health, `healthy` after healthy provider evidence, and
`unhealthy` after an unhealthy report or worker loss with a reason in the
`hearth.` or `adapter.` namespace. Health has no lease or expiry.

**Adapter retirement**: Hiding an offline Adapter instance that owns no Devices
by setting its `retired_at`. A retirement requires no active runtime, no Device
mappings and no running Function Invocation. It deletes no runtime, health,
Function catalog or invocation evidence, and a later activation of the same
Adapter ID clears it. See [Adapters](docs/reference/adapters.md).

**Binding**: The durable association between an Adapter's external object and
its canonical Hearth Device and Entities. An Adapter-scoped stable key preserves
the association across external ID changes; ambiguous conflicts require explicit
reconciliation.

**Adapter Function**: An Adapter-defined capability outside the canonical Entity
Operation model. The Adapter defines its arguments, results and behavior; Core
owns discovery, validation, routing and durable Invocation evidence.

**Function catalog**: The immutable set of Functions registered by one Adapter
runtime generation, identified by a revision. Each replacement generation
registers its own catalog revision.

**Function Invocation**: A recorded attempt to execute an Adapter Function
against a selected runtime generation and catalog revision. It is evidence, not
queued or replayable work; an unfinished Invocation becomes `unknown` on startup.
See [Adapter Functions](docs/reference/adapter-functions.md).

**Migration adapter**: A disposable Adapter for moving a household from Home
Assistant to native ownership without introducing Home Assistant dependencies
into Core. Hearth's migration adapter has been removed.

**Household**: The single home automation environment administered by one
Hearth installation.

**Device**: A physical or virtual thing represented in Hearth that groups
related Entities.

**Entity**: An independently addressable State or control point belonging to a
Device. An event-source Entity instead has no State or Operations and reports
named Entity Events.

**Display name**: The human-readable name of a Device or Entity, supplied by
its Adapter unless a Hearth name override takes precedence. It is not identity.

**Name override**: A household-chosen display name that survives Adapter name
updates. Removing it restores the latest Adapter-supplied name without renaming
the external object or changing canonical identity.

**Label**: A household-owned grouping fact for Devices and Entities, with a
canonical ID and a display name that is unique across kinds. Its kind, Area or
tag, is fixed when it is created. Assignments are household metadata: they
emit no Device Facts and never come from an Adapter.

**Area**: A single-valued Label, such as a room. A Device or Entity has at most
one Area. An Entity's own Area overrides its Device's; otherwise it inherits
the Device's Area.

**Tag**: A multi-valued Label, such as `bedtime`. An Entity's effective tags
are its own tags plus its Device's.

**Label selector**: An Entity list filter by effective Labels and Entity types.
An Entity matches when it has every listed Label and, when types are listed,
one of them. A Label in the selector that does not exist is an error, not an
empty result.

**Entity availability**: The effective reachability of an Entity through its
owning Adapter, derived in the same Devices read snapshot from the authoritative
Adapter health record and an eligible report for the current runtime and health
revision. It is `unknown` without a matching eligible report, `available` with a
matching available report from a healthy owner, and `unavailable` from
unhealthy Adapter health or an unavailable report. It is distinct from
enablement and State freshness.

**Entity enablement**: Core's reversible choice of whether an Entity participates
in normal control and State projection. New Entities default to enabled;
registration may set only their initial value. Management and the owning Adapter
may change it idempotently, with the last committed change taking effect.
Disablement retains identity, history and
last State, rejects new Commands and ordinary Observations, and rejects Events.
Only a linked Observation for an active pre-disable Command can still project
State and satisfy that Command. See [architecture](docs/architecture/architecture.md#health-availability-and-enablement).

**Entity support**: A type-specific statement of supported State and Operations.
An Operation is supported when present in support. Event-source support instead
lists the names it may report. Support changes do not change Entity identity or
the meaning of active Commands.

**Entity Event**: A named occurrence identified by its event ID. Repeating one ID
is the same event; a new ID is a new occurrence even when the name repeats.
Acceptance means Core's processing-time rules passed, not
that physical truth or causation is proven. It has no State, Command link,
arbitrary payload or claimed source time and does not change State or availability.
It is not the outbound `enumaction.trigger` Operation.

**Operation**: A named Entity-type command capability with a support shape,
parameters, deadline and observed or dispatched outcome policy. Invoking a
supported Operation creates a Command.

**Observation**: An Adapter's value report, identified once despite duplicate
reports. Accepted history contains a normalized value; rejected history contains
a code without the value. Neither the report nor acceptance proves physical
truth or causation. Levoit explicitly reports acknowledged control requests optimistically,
not as measurements.

**State**: The current value accepted for an Entity, determined by Core receive
order of first-seen valid Observations. A same-value report advances its evidence
and timestamps. State is not a desired-state queue. Levoit's explicitly
optimistic control State also enters history and Automations until later reports
replace it.

**Forecast**: A State snapshot predicting conditions for future periods. It
records what the source predicted, not the conditions themselves; a later
Observation replaces the snapshot.

**Outlook**: A daily Forecast of banded series. Each series declares a scale,
and each day gives predicted values for any of them. It records predictions, not
conditions; a later Observation replaces the snapshot.

**Command**: A deadline-bounded request for an Entity Operation. An observed
Operation is satisfied only by its own matching linked Observation; acceptance
alone is not satisfaction. A dispatched Operation completes on durable
acceptance without an Observation or State. Commands can overlap, and Core
records outcomes but never replays unfinished Commands after restart. An
unhealthy owner prevents dispatch; an unavailable Entity with a healthy owner is
still attempted.

**Device Fact**: A Core statement committed atomically inside the Devices
transaction with each first-seen accepted Observation or Entity Event and handed
directly to Automations once in the same writer turn. It records committed
evidence, not physical truth. A Fact is not queued, published, stored for replay
or replayed after restart; a crash after the Devices commit can lose its
Automation trigger. Command lifecycle has no Fact and remains authoritative in
durable Command history. See
[Device Fact delivery and recovery](docs/architecture/architecture.md#device-fact-delivery-and-recovery).

**Automation**: A named definition with zero or more alternative Triggers,
optional Conditions and an ordered Step sequence. An empty Trigger list permits
explicit invocation only. Disablement prevents automatic execution, not manual
or Step invocation.

**Automation Change Proposal**: A suggestion to edit an open Automation draft.
It records ordered changes, the draft identity and hash, and the resulting
definition. The dashboard applies the changes together as one undoable edit to
the current matching draft. Only the person's explicit Save persists the definition.

**Trigger**: An identified reason for automatic Automation admission: a matching
Device Fact, a completed sequence or a scheduled occurrence.
Manual invocation does not have a Trigger. The Entity Operation named `trigger`
is separate.

**Condition**: A composable requirement over Entity State or a Run's matched
Triggers. Its result is true, false or unknown; it does not initiate execution.
See [Conditions](docs/reference/automation-conditions.md).

**Admission Condition**: A State Condition that must be true before a Run starts,
unless an operator explicitly bypasses it for manual invocation.

**Branch Condition**: A Condition evaluated at a reached branching Step. An
unknown root result fails the Run instead of choosing a fallback.

**Branch decision**: Recorded evidence of a reached branch evaluation and its
selection, no-match outcome or failure. Selection does not prove that Commands
executed or succeeded.

**Entity Event Trigger**: A Trigger matching an accepted Entity Event Fact by
Entity and event name.

**Observation Trigger**: A Trigger matching an accepted Observation Fact by
Entity, disposition and configured value comparisons, optionally including
preceding State. An `unchanged` Observation can match.

**Sequence Trigger**: A Trigger requesting one admission decision after Hearth
confirms one to eight timed State predicates in order. After a Run or Skip,
a later accepted report must stop matching the final stage before the Trigger
can start again. See [Sequence Triggers](docs/reference/automation-conditions.md#sequence-triggers).

**Scheduled Trigger**: A Trigger requesting automatic admission for an eligible
household-local clock occurrence. A **Cron Trigger** matches minute, hour and
weekday rather than measuring elapsed time.

**Scheduled occurrence**: One distinct due instant of a Scheduled Trigger,
whether or not it results in a Run. An occurrence missed while Core is offline
is not replayed. See [Automation schedules](docs/reference/automation-schedules.md).

**Step**: An instruction in an Automation's ordered sequence. A branching Step
selects a nested sequence, then execution continues after the branch unless the
Run fails or is interrupted.

**Command Step**: An instruction requesting one Entity Operation. It is distinct
from the Command attempt and its outcome.

**Delay Step**: An unconditional elapsed wait beginning when the Run reaches
it. The Run remains active; shutdown or restart interrupts it.

**Notification Step**: An instruction requesting one immediate notification at
a destination. Success means provider acceptance, not delivery or readership.

**SubAutomation Step**: An instruction admitting a separate Run of a statically
referenced Automation and waiting for durable child success. It passes no values,
produces no output and fails immediately if the target is busy.

**Function Step**: An instruction invoking an Adapter Function with fixed
arguments and an expected contract fingerprint. It advances only on retained
success; matching contracts can survive an Adapter runtime replacement.

**Function execution**: A reached Function Step's reserved Invocation link and
retained evidence. Reservation alone does not establish dispatch or success.

**Notification execution**: A reached Notification Step's reserved Attempt link
and acceptance, failure or interruption evidence. It is not a delivery receipt
or permission to replay.

**Delay execution**: Evidence of a reached Delay Step's start, expected finish
and completion or interruption. It is not permission to resume after restart.
See [Step executions](docs/reference/automation-step-executions.md).

**Run**: One recorded Automation execution using a definition snapshot, started
automatically, manually or by a SubAutomation Step. Success means its selected
sequence and child Runs completed with required Command outcomes and provider
acceptances, not that physical effects or notification delivery were verified.

**Automation Skip**: A recorded admission decision that starts no Run, for
example because of Conditions, freshness or concurrency. A missed scheduled
occurrence is not a Skip, and a Skip does not queue execution.

**Canonical ID**: An immutable Hearth-assigned Device or Entity identity that
survives changes to names, external identifiers or owning Adapters.
