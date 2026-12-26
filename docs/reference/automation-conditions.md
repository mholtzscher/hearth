# Automation Conditions

Automations can require current Entity State before they run. A Trigger decides
*when* an Automation is considered; an Admission Condition decides *whether* that
consideration may admit a Run.

Branch Conditions evaluate during execution to select nested Step sequences.
They share the State and Boolean rules below and also support Trigger-ID
matching. See [Automation branching](../guides/automation-branching.md) for authoring,
branch-time snapshots, and Run failure behavior. Unless stated otherwise, this
guide's admission, Skip, and bypass rules refer to Admission Conditions.

Conditions are optional. Without `conditions`, admission requires no Condition
evaluation. When an admission decision reaches Condition evaluation, Hearth
evaluates the root once against a coherent batch of retained current State
evidence inside the admission transaction. This applies to a Device Fact,
completed Sequence Trigger, scheduled occurrence, manual invocation, or child
invocation from a SubAutomation Step. Earlier admission gates, such as the
30-second Fact age and busy checks, may prevent Condition evaluation.
Later State changes never reopen a committed admission decision.

This guide documents the evaluation and admission contract decided in
[ADR 0022](../adr/0022-evaluate-conditions-from-state-snapshots.md). It
assumes a running `hearthd` and at least one registered Adapter; see the
[README](../../README.md) for the simulator, Zigbee2MQTT, and Ecowitt recipes.

## Prerequisites and discovering IDs

Conditions reference canonical Entity IDs by registered identity, so the
Entities must already exist. The Zigbee2MQTT adapter registers an illuminance
Entity as a read-only `hearth.numericsensor/v1` with unit `lx`, and occupancy as
a read-only `hearth.binarysensor/v1` whose boolean State decodes only the
expose's declared `value_on`/`value_off` scalars:

```sh
curl http://127.0.0.1:8080/v1/adapters/zigbee2mqtt
curl http://127.0.0.1:8080/v1/entities
curl http://127.0.0.1:8080/v1/entities/ent_...
```

Copy each `id` you need. The examples below use the illustrative canonical IDs
`ent_01950000-0000-7000-8000-000000000001` (illuminance), `...0002` (occupancy),
`...0003` (the controllable light), and `...0010` (motion). **Substitute your own
registered IDs**; an unknown or stateless Entity is rejected at save time.

Save-time validation requires each referenced Entity to exist and be stateful. It
deliberately accepts an Entity that has never reported State, is currently
unavailable, is disabled, or has an owner that is unhealthy: those become
evaluation results, not definition errors.

## Definition contract

### Observation transitions

An Observation Trigger can compare the accepted value with `comparisons` and the
State immediately preceding acceptance with `previous_comparisons`. Each group
accepts up to eight comparisons and uses the same `value_pointer`, `operator`,
and `operand` fields. All entries in both groups must match the same Observation
Fact. For example, this Trigger matches a temperature crossing above 25:

```json
{
  "id": "temperature-rises",
  "kind": "observation",
  "entity_id": "ent_01950000-0000-7000-8000-000000000001",
  "dispositions": ["applied"],
  "previous_comparisons": [{"value_pointer": "", "operator": "lte", "operand": 25}],
  "comparisons": [{"value_pointer": "", "operator": "gt", "operand": 25}]
}
```

Reverse the operators for a downward crossing. A first accepted Observation
has no preceding State, so it cannot match a nonempty `previous_comparisons`
group. A preceding JSON `null` is a value and can match `eq` with a null
operand. Missing pointers and incompatible types do not match, even with `ne`.
An `unchanged` report can match if the Trigger permits that disposition. The
preceding value comes from the Devices projection transaction, while Conditions
still read current State at admission time. Automatic Run and Skip history
includes `cause.fact.previous_value` when that predecessor exists; a real JSON
null appears as `null`, and absent evidence omits the field.

`previous_value` is an optional Observation Fact field retained in history. A
Fact without predecessor evidence cannot match a nonempty
`previous_comparisons` group. Devices captures the predecessor inside the
projection transaction before applying the Observation and hands the first-seen
accepted Fact directly to Automations after commit. There is no broker relay,
redelivery, trigger replay, or queued Fact; Core restart does not re-deliver the
Fact. Each matching Run or Skip records the Fact ID, and the unique retained
`(fact_id, automation_id)` index permits at most one outcome for that Fact and
Automation while the row is retained. An unmatched evaluation writes no outcome
and no receipt. History pruning never causes an old Fact to be re-evaluated; a
genuinely new accepted Observation is a new Fact with a new ID.

Previous pointers receive structural validation at save time: current State is
not necessarily a future Observation's predecessor.

### Sequence Triggers

A `sequence` Trigger requires one to eight stages in order. A single stage checks
how long one Entity matches its comparisons. This two-stage example
requires a dryer to run for 15 seconds and then stay idle for 60 seconds.
A three-second pulse leaves the Trigger at stage 1.

```json
{
  "id": "dryer-finished",
  "kind": "sequence",
  "within_seconds": 14400,
  "stages": [
    {
      "entity_id": "ent_01950000-0000-7000-8000-000000000011",
      "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}],
      "for_seconds": 15
    },
    {
      "entity_id": "ent_01950000-0000-7000-8000-000000000011",
      "comparisons": [{"value_pointer": "", "operator": "eq", "operand": false}],
      "for_seconds": 60
    }
  ]
}
```

The sequence counts as one Trigger. Only the outer Trigger has an `id`.
Each stage accepts exactly the three fields shown. Entities and stages may
repeat. Each stage requires one to eight comparisons, all of which must match.
Both `for_seconds` and `within_seconds` take whole seconds from 1 to 2,592,000.
Only sequences with at least two stages accept `within_seconds`. Omitting it
leaves the sequence open indefinitely. `null` is invalid.

Each Trigger tracks one active stage independently. A matching `applied` or
`unchanged` Observation starts the timer at Core's `emitted_at` if the Fact
is at most 30 seconds old. Emission must be strictly after the definition
update, Core startup, and stage activation. Repeated matches leave the due
time unchanged. Hearth ignores repeated and older reports by receive order;
missing or pruned Observation history cannot reconstruct a report or claim a
stage. A newer accepted nonmatch cancels only the active timer, even if the
Fact is stale.

When the timer is due, Hearth checks current State. Missing or nonmatching
State clears only the timer. A brief nonmatch hidden by delivery delays can
go undetected. Changes in Entity availability or enablement alone do not
cancel a timer or remove retained State.

Each intermediate confirmation activates the next stage. Even identical
stages need fresh reports. Hearth never reuses the confirming State or queues reports
for later stages. In the example, the four-hour window starts when Hearth
confirms stage 1. Hearth must confirm the last stage strictly before the
deadline. A check at or after the deadline resets progress without history,
even if the timer was due earlier.

Only final confirmation starts admission. A busy Automation records an
`automation_busy` Skip without evaluating Conditions. Otherwise Hearth
evaluates Conditions once. A false or unknown root records `conditions_false`
or `conditions_unknown`; a true or absent root admits a Run.

After either outcome, status returns to stage 1 with `rearming: true`.
Hearth waits for a later accepted report from the final Entity that no longer
matches the final stage. It ignores reports from a different first Entity
until then. If the first and final stages use the same Entity, that report can also start
stage 1 when fresh and matching. For the dryer, repeated idle reports have
no effect. The next fresh running report rearms the Trigger and starts the
15-second timer.

Core restart discards in-flight timers without admission. It preserves
rearming, receive order, unexpired confirmations, and their deadline. A
sequence whose deadline has passed at startup resets to stage 1 without
history. An interrupted stage needs a fresh report and its full duration again.
Replacing the definition (even a Step-only edit), disabling the Automation,
or deleting it clears progress.

`GET /v1/automations/{automation_id}` and `get_automation` return read-only
`sequence_statuses` beside the definition, one per enabled sequence in
definition order. Hearth omits the field when there are none. Each entry
shows `trigger_id`, the one-based `stage`, `rearming: true` while waiting for
release, `due_at` while timing, and `deadline` while a window is active.

For a completed sequence, HTTP Run and Skip history detail sets `cause.kind`
to `"sequence"`. The `cause.evidence` object records the Trigger ID, optional
deadline, and each stage's `started_at`, `due_at`, and `confirmed_at`. In HTTP
history list summaries, the sequence cause contains only `kind`. The MCP
history list identifies these entries with `source: "sequence"`.

### Admission Condition definitions

Top-level `conditions` is one optional admission root node, not an array. Every
node has an author-supplied `id` that is unique across the whole tree, uses the
same subject-safe slug grammar as Trigger and Step IDs (1–63 bytes,
`^[a-z0-9][a-z0-9_-]{0,62}$`), and is independent from the Trigger and Step ID
namespaces. Child order is retained in the recorded evidence.

| Kind | Required fields | Meaning |
| --- | --- | --- |
| `entity_state` | `entity_id`, `value_pointer`, `operator`, `operand`; optional `max_age_seconds` | Compare one selected current-State value with a static operand |
| `all` | nonempty `children` | Every child must be true |
| `any` | nonempty `children` | At least one child must be true |
| `not` | exactly one `child` | Negate true/false, preserve unknown |

`value_pointer` is an RFC 6901 JSON Pointer into the selected State value (`""`
selects the whole value). `operator` is one of `eq`, `ne`, `lt`, `lte`, `gt`,
`gte`. `operand` is exactly one static JSON value. Comparisons reuse the same
exact numerical and JSON equality semantics as Observation Trigger comparisons.
`max_age_seconds`, when present, is an integer from `1` to `2592000`.
Only `value_pointer` is accepted. The former `pointer` alias is invalid.

`conditions` is optional and is preserved as omitted on an encoded round trip.
Explicit JSON `null` is invalid, as are unknown fields, contradictory family
fields, empty groups, duplicate IDs within a root, more than 64 nodes per root,
more than 8 levels of depth, and more than 256 Condition nodes across admission and
all branch roots. Create and replace limit both raw and normalized definitions to
131,072 bytes; stored definitions are accepted up to 131,424 bytes. Trigger
leaves are invalid anywhere inside admission Conditions. Each `entity_state`
node is compared independently; there is no shared intermediate value.

## A complete create request

This definition turns on a light when motion is reported, but only when the room
is dark and the adjacent room is not occupied. The `not` node deliberately makes
missing occupancy State block the action, because absence is not permission:

```sh
curl -X POST http://127.0.0.1:8080/v1/automations \
  -H 'content-type: application/json' \
  -d '{
    "name": "Office light on motion when dark and unoccupied",
    "enabled": true,
    "triggers": [
      {
        "id": "motion",
        "kind": "observation",
        "entity_id": "ent_01950000-0000-7000-8000-000000000010",
        "dispositions": ["applied", "unchanged"],
        "comparisons": [{"value_pointer": "", "operator": "eq", "operand": true}]
      }
    ],
    "conditions": {
      "id": "dark-and-free",
      "kind": "all",
      "children": [
        {
          "id": "room-dark",
          "kind": "entity_state",
          "entity_id": "ent_01950000-0000-7000-8000-000000000001",
          "value_pointer": "",
          "operator": "lt",
          "operand": 30,
          "max_age_seconds": 300
        },
        {
          "id": "other-room-unoccupied",
          "kind": "not",
          "child": {
            "id": "other-room-occupied",
            "kind": "entity_state",
            "entity_id": "ent_01950000-0000-7000-8000-000000000002",
            "value_pointer": "",
            "operator": "eq",
            "operand": true,
            "max_age_seconds": 120
          }
        }
      ]
    },
    "steps": [
      {
        "id": "turn_on",
        "kind": "command",
        "entity_id": "ent_01950000-0000-7000-8000-000000000003",
        "operation": "set",
        "parameters": {"value": true}
      }
    ]
  }'
```

A `201` response echoes the created definition, its `revision`, and the `aut_`
identity used by every later request (elided fields are marked `...`):

```json
{
  "id": "aut_01950000-0000-7000-8000-000000000004",
  "revision": 1,
  "created_at": "2026-09-15T12:00:00Z",
  "updated_at": "2026-09-15T12:00:00Z",
  "definition": {
    "name": "Office light on motion when dark and unoccupied",
    "enabled": true,
    "triggers": [ ... ],
    "conditions": { "id": "dark-and-free", "kind": "all", "children": [ ... ] },
    "steps": [ ... ]
  }
}
```

### `any` admits despite an unknown sibling

A true `any` child admits even when a sibling is unknown, because the decision
only needs one satisfied requirement. This definition turns on a fan when either
the room is dark or the adjacent room is unoccupied:

```json
{
  "conditions": {
    "id": "any-permission",
    "kind": "any",
    "children": [
      {
        "id": "room-dark-any",
        "kind": "entity_state",
        "entity_id": "ent_01950000-0000-7000-8000-000000000001",
        "value_pointer": "",
        "operator": "lt",
        "operand": 30,
        "max_age_seconds": 300
      },
      {
        "id": "other-room-unoccupied-any",
        "kind": "not",
        "child": {
          "id": "other-room-occupied-any",
          "kind": "entity_state",
          "entity_id": "ent_01950000-0000-7000-8000-000000000002",
          "value_pointer": "",
          "operator": "eq",
          "operand": true,
          "max_age_seconds": 120
        }
      }
    ]
  }
}
```

With a dark reading and no occupancy State at all, `room-dark-any` is `true` and
`other-room-occupied-any` is `unknown`, so `any(true, unknown)` is `true` and the
Run is admitted. The unknown sibling's evidence is still recorded, so history
explains exactly which requirement was unknown. Add this object beside a valid
definition's other fields, not inside the `all` example above.

## Three-valued logic

Values are `true`, `false`, or `unknown`. Only a true root admits a Run.

| Children | `all` | `any` |
| --- | --- | --- |
| all true | true | true |
| all false | false | false |
| true and false | false | true |
| true and unknown | unknown | true |
| false and unknown | false | unknown |
| all unknown | unknown | unknown |

`not(true)` is `false`, `not(false)` is `true`, and `not(unknown)` remains
`unknown`. Hearth evaluates every leaf inside an evaluated tree, including
children that cannot change the root. Choose alternatives follow a separate
ordered rule and stop at the first true or unknown root. That is why
`not(other-room-occupied)` is unknown and blocks the `all` example when the
adjacent occupancy Entity has no State. Absence is not permission to turn on
the light.

## What "unknown" means

A leaf is unknown only for one of these reasons, in this precedence order:

| Reason | Meaning |
| --- | --- |
| `entity_missing` | The explicitly requested canonical Entity does not exist at the snapshot read |
| `state_missing` | The Entity exists but has no accepted State |
| `evidence_in_future` | An age bound is present and the Observation time is after the decision time |
| `evidence_expired` | An age bound is present and the evidence is older than the bound |
| `pointer_missing` | The valid pointer cannot select a value, including a noncanonical runtime array index |
| `type_mismatch` | `eq`/`ne` saw different top-level JSON kinds, or an ordering operator saw a non-number |

A comparison of two valid same-kind values is `true` or `false`. JSON `null` is a
real selected value, not missing evidence. `ne` on incompatible types is
`unknown`, not `true`. Composite nodes have no invented reason of their own;
their children explain them.

Corrupt stored State, corrupt definitions, impossible evidence identities, and
storage failures are *errors*, never `unknown`. An evaluation error rolls back
admission and writes no Run or Skip. For an automatic Device Fact, Devices keeps
its committed report and State, and Automations neither records an outcome nor
re-delivers or replays that Fact; Core logs an admission gap for the writer
turn. Manual invocation returns a safe HTTP 500 `internal_error`.

## Freshness, availability, and disabled State

`max_age_seconds` bounds how old the *evidence* may be. Age is
`decision time - observed_at`, where `observed_at` is the time Core's writer
accepted the Observation into retained State, not the Adapter's
`adapter_received_at`, an upstream change time, or the Fact's `emitted_at`.
An age equal to the bound is allowed; one nanosecond past it is expired.
Omitting the bound compares retained State regardless of age, and future
evidence is unknown only when a bound is applied.

A new accepted Observation refreshes both the Observation identity and the
evidence clock even when the value is unchanged: the State takes the new
Observation identity and `observed_at` while keeping an equivalent retained
value. The bound does not promise recent sampling, and it does not mean
"the value held for N seconds" — a new report may describe an older physical
measurement.

Availability, enablement, and freshness are separate concepts:

- An unavailable, unknown-availability, or disabled Entity may still supply
  retained State to a Condition. State is not erased when an Entity reports
  unavailable, and disablement does not reinterpret the last accepted State.
- Reporting availability does not change comparison results. Only an absent or
  age-bounded State does.
- Save-time validation accepts a stateful Entity that has never reported State,
  is unavailable, or is disabled.
- A Condition never weakens command-time rules: a Step's Command is still
  validated and satisfied under its own current enablement, availability, and
  freshness gates. A Condition reading retained State does not promise the
  Command will succeed.

## Automatic outcomes and history

Devices hands each first-seen accepted Device Fact directly to Automations once
after its projection transaction commits. For an immediate Device Fact match,
Hearth checks the 30-second Fact age, then busy status, before evaluating
admission Conditions. At most one retained Run or Skip carries that
`(fact_id, automation_id)` pair. A Fact older than 30 seconds records a
`stale_fact` Skip; an already-running Run records an `automation_busy` Skip.
Only then are Conditions considered. A true root admits a Run; a false root
records a `conditions_false` Skip; an unknown root records a
`conditions_unknown` Skip. Skips create no Steps and reserve no Command
identities. Each Run or Skip for a Device Fact records its `fact_id` in the
same transaction as its outcome. There is no matched-Fact receipt, broker
redelivery, or replay; terminal pruning never re-runs the old Fact against
later State.

History summaries expose the decision mode, the root result when evaluated, and
the bypass flag. History detail exposes the full tree and every predicate:

```sh
curl http://127.0.0.1:8080/v1/automations/aut_01950000-0000-7000-8000-000000000004/history
curl http://127.0.0.1:8080/v1/automations/aut_01950000-0000-7000-8000-000000000004/history/ask_01950000-0000-7000-8000-000000000005
```

A `conditions_unknown` Skip's detail explains itself, including the missing State
and the retained value that did resolve (elided fields are marked `...`):

```json
{
  "kind": "skip",
  "skip": {
    "id": "ask_01950000-0000-7000-8000-000000000005",
    "cause": {"kind": "device_fact", "fact": {
      "fact_id": "fct_...", "family": "observation", "entity_id": "ent_...0010",
      "emitted_at": "2026-09-15T12:34:56Z", "observation_id": "obs_...",
      "disposition": "applied", "value": true
    }},
    "reason": "conditions_unknown",
    "matched_triggers": [ {"id": "motion", "kind": "observation", "entity_id": "ent_...0010", "dispositions": ["applied"]} ],
    "condition_decision": {
      "mode": "evaluated",
      "bypass_requested": false,
      "snapshot": {"id": "dark-and-free", "kind": "all", "children": [ ... ]},
      "evaluation": {
        "evaluated_at": "2026-09-15T12:34:56Z",
        "result": "unknown",
        "nodes": [
          {"id": "room-dark", "kind": "entity_state", "result": "true", "selected_value": 12,
           "observation_id": "obs_...", "observed_at": "2026-09-15T12:34:50Z"},
          {"id": "other-room-occupied", "kind": "entity_state", "result": "unknown", "unknown_reason": "state_missing"}
        ]
      }
    },
    "skipped_at": "2026-09-15T12:34:56Z"
  }
}
```

Leaves appear once each in definition pre-order; the group and `not` results are
derivable from the recorded children and are not duplicated. A leaf stores its
selected value when the pointer resolves, its Observation identity and observed
time when State exists, and any unknown reason. A selected JSON `null` is encoded
as `null`; missing evidence omits the value entirely. History detail includes the
Condition tree, so a Skip stays
explainable after the definition is replaced or deleted; all of this evidence is
pruned with the Row under the existing automation retention policy.

Evidence values are visible here because State values are already visible through
the trusted API. For condition evidence, Hearth never writes selected values,
operands, whole trees, or raw JSON into logs or HTTP error detail. Manual-run
HTTP validation errors may include `errors[].value` for submitted strings,
numbers, booleans, and arrays of these, but never objects or `null`.

## Manual invocation

`POST /v1/automations/{automation_id}/runs` keeps its existing endpoint and
no-body behavior. Manual invocation has no Trigger and no Fact, continues to
ignore definition enablement, and still applies the existing gates and busy
checks before Conditions. The body is optional; when present, it must be a JSON
object whose only allowed property is `bypass_conditions`:

```sh
# Omitted body, an empty object, or an explicit false all apply Conditions.
curl -X POST http://127.0.0.1:8080/v1/automations/aut_01950000-0000-7000-8000-000000000004/runs

curl -X POST http://127.0.0.1:8080/v1/automations/aut_01950000-0000-7000-8000-000000000004/runs \
  -H 'content-type: application/json' -d '{}'

curl -X POST http://127.0.0.1:8080/v1/automations/aut_01950000-0000-7000-8000-000000000004/runs \
  -H 'content-type: application/json' -d '{"bypass_conditions":false}'
```

If Conditions are false or unknown, the request commits a manual Skip and then
returns HTTP `409` with that Skip's history reference:

```json
{
  "type": "about:blank",
  "title": "Conflict",
  "status": 409,
  "detail": "automation conditions prevented manual admission",
  "code": "conditions_false",
  "history_id": "ask_01950000-0000-7000-8000-000000000006",
  "history_url": "/v1/automations/aut_01950000-0000-7000-8000-000000000004/history/ask_01950000-0000-7000-8000-000000000006"
}
```

Fetching `history_url` returns the committed Skip with `cause: {"kind":"manual"}`
and an empty `matched_triggers` list. `code` is `conditions_false` or
`conditions_unknown`. A manual Skip never creates a Run, Step, or Command
identity, and every completed blocked request creates a distinct Skip. The
endpoint has no manual idempotency key, so reconcile an ambiguous manual POST
through history and never repeat it automatically.

### Explicit bypass

An explicit bypass records operator intent and reads no State for admission
Condition evaluation:

```sh
curl -i -X POST http://127.0.0.1:8080/v1/automations/aut_01950000-0000-7000-8000-000000000004/runs \
  -H 'content-type: application/json' -d '{"bypass_conditions":true}'
```

A successful admission returns the usual `202` with a Run-history `Location`.
Run history detail records `"mode": "bypassed"`, `"bypass_requested": true`,
and the admission Condition snapshot, with no admission evaluation; the
admission response itself reports the bypassed mode.
Bypass affects only Admission Conditions. Branch Conditions still evaluate
normally, may read State, and may fail the Run. Admission gates, the busy check,
save-time definition integrity, and execution-time Command validation all still
apply. Commands must still reach their required successful outcome. When a
definition has no Admission Conditions, the decision is `not_configured`.
There is nothing to bypass, and `bypass_requested` is derived from the mode.

Bodies with unknown members, a JSON `null`, a non-boolean `bypass_conditions`, a
non-object value, or trailing JSON are rejected before admission with no writes.
A duplicate object member produces HTTP `400` with `errors[].message`
`duplicate object key`. The body is limited to 1 KiB (1024 bytes); query
parameters are ignored.

## Timing and limits

Admission reads the batch State inside the same write transaction that commits
its Run or Skip. The read is coherent across every requested Entity, and no
other committed State change can interleave between that read and admission.
Conditions are checked once for the committed admission. State may change after
admission and before a Command, and no lock or physical-state guarantee extends
into execution. History records what was evaluated, not State at the Fact's
time and not a promise that Conditions still hold while Steps run.

Storage or corruption failures roll admission back without writing an outcome.
There is no separate pre-read or snapshot-coverage retry, no
`condition_snapshot_unavailable` response, and no broker redelivery of the Fact.

## Related documentation

- [Automation branching guide](../guides/automation-branching.md)
- [Scheduled Triggers](automation-schedules.md)
- [ADR 0022: Evaluate Conditions from coherent State snapshots](../adr/0022-evaluate-conditions-from-state-snapshots.md)
- [Automation storage schema](../../blood/hearthd/src/storage/automations_schema.blood)
- [Condition evaluation](../../blood/hearthd/src/core/automations/condition_evaluation.blood)
- [Automation admission](../../blood/hearthd/src/core/automations/admission.blood)
- [Canonical project language](../../GLOSSARY.md)
- [README](../../README.md)
