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
evaluates the root once against a coherent batch of current State evidence read
through the devices module. This applies to a Device Fact, completed Held-State
Trigger, scheduled occurrence, manual invocation, or child invocation from a
SubAutomation Step. Earlier admission gates, such as a busy check, may prevent
Condition evaluation.
State changes do not start an Automation except when an eligible Observation starts or updates a
Held-State Trigger; a later State change never re-opens a decision that already
committed.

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

`previous_value` is an additive optional field in the v1 Observation Fact.
Older queued Facts without it remain valid but cannot match a nonempty
`previous_comparisons` group. Devices captures the predecessor inside the
projection transaction before applying the Observation. Relay retry,
redelivery, and Core restart reuse that evidence rather than rereading history.

Previous pointers receive structural validation at save time: current State is
not necessarily a future Observation's predecessor. A matched outcome writes a
receipt that suppresses redelivery. An unmatched evaluation writes none, so
redelivery can evaluate the same Fact against a replacement definition.

### Held-State Triggers

A `held_state` Trigger uses one to eight comparisons against the accepted State
value, all of which must match, and a `for_seconds` duration from 1 second to 30
days. A matching Observation starts a hold only when its Device Fact is at most
30 seconds old and its Core `emitted_at` is later than both the current
definition's update time and Core's startup time. The hold starts at that
emission time; matching re-reports, including `unchanged`, do not restart it. A
processed accepted nonmatching value ends a pending hold. A held Trigger is not an
immediate Device Fact match: after the deadline, a worker rechecks the current
State and starts one admission decision only if it still matches.

After confirming current State still matches at expiry, Hearth applies the
ordinary busy check. If the Automation is busy, it records an `automation_busy`
Skip without evaluating Conditions. Otherwise Conditions are evaluated once
using the same coherent current-State snapshot semantics described below. A
false or unknown root records the corresponding Condition Skip; a true or absent
root admits the Run. Any such outcome consumes the hold, so a Conditions Skip
does not retry at the next scheduler tick. No `stale_fact` Skip is created for
an expired hold. A consumed hold cannot fire again until a later accepted
nonmatching Observation returns it to idle.

At expiry, the worker re-reads the definition, hold, and held Entity's State in
one transaction. Missing or nonmatching State, a changed revision, a removed
Trigger, or a disabled Automation ends the hold without a Run or Skip.
Admission Conditions use the separately prepared coherent State snapshot.

Each Fact with retained Observation history advances the hold's receive-order
cursor, so duplicate or older Facts cannot rewind or reopen it. A stale
nonmatching Fact still ends a pending hold when it advances the cursor; a stale
matching Fact cannot start one. If the Observation history has already been
pruned, the cursor cannot advance, but ordinary immediate Fact admission still
proceeds.

Holds are intentionally limited. Before Fact producers start, Core restart keeps
every pending hold whose deadline is in the future with its original deadline,
and returns a hold whose deadline passed during downtime to idle. A dropped hold
writes no Run and no Skip; receive-order cursors and consumed holds are
unchanged. Facts emitted before startup cannot start a replacement hold. A
subsequent eligible matching Observation, including `unchanged`, can begin a
full new hold from idle. Definition replacement, including a Step-only edit or
enablement change, clears that Automation's holds. The expiry check verifies
current State, not every Observation since the hold began, so a brief
nonmatching value hidden by Fact-delivery backlog can be missed. A surviving
hold can also admit on stale State when its Adapter does not republish State on
reconnect; only Adapters that publish a fresh snapshot correct it before expiry.
Availability or enablement changes alone neither cancel a State hold nor remove
retained State.

### Held-Availability Triggers

A `held_availability` Trigger starts a hold when an Entity's effective
availability status is one of up to two configured statuses. It uses a
`for_seconds` duration from 1 second to 30 days:

```json
{
  "id": "air-sensor-offline",
  "kind": "held_availability",
  "entity_id": "ent_01950000-0000-7000-8000-000000000001",
  "statuses": ["unavailable", "unknown"],
  "for_seconds": 3600
}
```

A matching Availability Fact starts a hold only when the Fact is at most 30
seconds old and its Core `emitted_at` is later than both the definition's update
time and Core's startup time. Matching Facts do not restart a pending hold. An
effective availability Fact whose status is outside `statuses` ends a pending
hold and returns a consumed hold to idle. A hold starts only at an availability
change: an Entity that was already unavailable when the Automation was saved
starts none until its status next changes.

At expiry the worker reads the current effective availability in the admission
transaction. A status outside `statuses`, or no effective availability, ends
the hold without a Run or a Skip. Otherwise admission proceeds like a Held-State
Trigger, and the Run or Skip records `cause.kind: "held_availability"` with the
status and reason code read at expiry. Availability Facts do not match
Observation or Entity Event Triggers and never change State.

### Baseline Triggers

A `held_baseline` Trigger compares one numeric State field with the Baseline for
its household-local hour. `direction` is `above` or `below`, `deviations`
is from 2 to 10, and `for_seconds` is from 1 second to 30 days:

```json
{
  "id": "co2-unusual",
  "kind": "held_baseline",
  "entity_id": "ent_01950000-0000-7000-8000-000000000002",
  "value_pointer": "",
  "direction": "above",
  "deviations": 3.5,
  "for_seconds": 1800
}
```

`value_pointer` is an empty string for a scalar value or a catalogued numeric
field path such as `/temperature`. The threshold is
`Center + Deviations * Spread` for `above` and
`Center - Deviations * Spread` for `below`. A Baseline needs at least ten
earlier local days at that hour and a nonzero spread; a missing Baseline does
not match.

A fresh matching Observation starts a hold under the Held-State freshness,
definition-update and startup rules. A value inside the threshold, or a missing
Baseline, ends a pending hold. At expiry the worker reads current State in the
admission transaction and compares it with the Baseline of the expiry hour. A
Run or Skip records `cause.kind: "held_baseline"` with the reading, threshold and
Baseline used at expiry. `run_source` and `skip_source` remain `held_state`
for every hold kind. Use [Trigger previews](automation-trigger-previews.md) to
estimate any hold before saving it, or to choose its threshold by match count.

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
more than 8 levels of depth, more than 256 Condition nodes across admission and
all branch roots, and normalized definitions over 131,072 bytes. Trigger leaves are
invalid anywhere inside admission Conditions. Each `entity_state` node is
compared independently; there is no shared intermediate value.

### Rollback

A database written with a new Trigger kind cannot be read by an older binary.
Take a backup before saving the first `held_availability` or `held_baseline`
definition, as for Cron Triggers. Definition replacement, history, holds and
Baselines are otherwise retained across an upgrade.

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
storage failures are *errors*, never `unknown`. A corrupt State read rolls back
admission, writes no outcome, leaves the Fact pending for negative
acknowledgement, and logs `automation.condition_state_corrupt`. The pending Fact
blocks until repair or until it is stale; after 30 seconds the ordinary stale
classification records its usual Skip without reading State. Manual corruption
returns a safe HTTP 500.

## Freshness, availability, and disabled State

`max_age_seconds` bounds how old the *evidence* may be. Age is
`decision time - State.ObservedAt`, where `ObservedAt` is Core's broker-assigned
Observation time, not the Adapter acquisition time or an upstream change time. An
age equal to the bound is allowed; one nanosecond past it is expired. Omitting
the bound compares retained State regardless of age, and future evidence is
unknown only when a bound is applied.

A new accepted Observation refreshes both the Observation identity and the
evidence clock even when the value is unchanged: the State takes the new
Observation identity and `ObservedAt` while keeping an equivalent retained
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

For each current matching Automation, Hearth applies precedence before admission
Conditions are evaluated. A duplicate `(fact_id, automation_id)` receipt is
ignored; a Fact older than 30 seconds records a `stale_fact` Skip; an
already-running Run records an `automation_busy` Skip. Only then are Conditions considered. A true root admits a
Run; a false root records a `conditions_false` Skip; an unknown root records a
`conditions_unknown` Skip. Skips create no Steps and reserve no Command
identities. The Service may already have pre-read State for matching configured
admission Conditions before the transaction applies this precedence. Every
automatic Condition Skip commits a matched-Fact receipt in
the same transaction, so redelivery never re-evaluates it against later State.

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
the trusted API. Hearth never writes selected values, operands, whole trees, or
raw JSON into logs or HTTP error detail.

## Manual invocation

`POST /v1/automations/{automation_id}/runs` keeps its existing endpoint and
no-body behavior. Manual invocation has no Trigger and no Fact, continues to
ignore definition enablement, and still applies the existing gates and busy
checks before Conditions. A present body must be one strict JSON object:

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

A successful admission returns the usual `202` with a Run-history `Location`. The
Run's `condition_decision` records `"mode": "bypassed"`, `"bypass_requested":
true`, and the admission Condition snapshot, with no admission evaluation.
Bypass affects only Admission Conditions. Branch Conditions still evaluate
normally, may read State, and may fail the Run. Admission gates, the busy check,
save-time definition integrity, and execution-time Command validation all still
apply. Commands must still reach their required successful outcome. When a
definition has no Admission Conditions, the decision is `not_configured`.
There is nothing to bypass, and `bypass_requested` is derived from the mode.

Bodies with unknown members, a JSON `null`, a non-boolean `bypass_conditions`, a
non-object value, or trailing JSON are rejected before admission with no writes.
The body is limited to 1 KiB.

## Timing and limits

The batch State read is coherent across every requested Entity, but it precedes
the admission transaction. Conditions were checked once for the committed
admission; State may change between that read, admission, and any Command, and no
lock or physical-state guarantee extends into execution. History records what was
evaluated, not State at the Fact's time and not a promise that Conditions still
hold while Steps run.

To keep module ownership and avoid nested reads, Hearth reads the batch outside
the automation transaction once, before it opens that transaction, and requires
complete coverage before writing. If a definition edit makes a newly eligible
requirement unavailable from that pre-read, admission writes nothing and returns a
safe HTTP `503` with code `condition_snapshot_unavailable`; NATS redelivers the
Fact. Ordinary snapshot acquisition and storage failures keep the existing safe
`500` mapping.

## Related documentation

- [Automation branching guide](../guides/automation-branching.md)
- [Scheduled Triggers](automation-schedules.md)
- [ADR 0022: Evaluate Conditions from coherent State snapshots](../adr/0022-evaluate-conditions-from-state-snapshots.md)
- [Automation module ownership](../../internal/modules/automations/README.md)
- [Canonical project language](../../GLOSSARY.md)
- [README](../../README.md)
