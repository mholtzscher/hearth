# Automation delay Steps

Delay Steps use the v1 Automation contract and remain literal-only.

A Delay Step pauses an admitted Run for a fixed elapsed duration. Use it for
Command-delay-Command sequences or inside selected If/Choose arms. It differs
from a [Sequence Trigger](../reference/automation-conditions.md#sequence-triggers),
which checks how long State matches before admission, and a Cron Trigger,
which considers admission at a household-local clock time.

## Definition contract and bounds

```json
{"id":"wait-five-minutes","kind":"delay","duration_ms":300000}
```

`duration_ms` is a required positive integer in milliseconds from 1 to
86,400,000 (one day), parsed by
[Delay step validation](../../blood/hearthd/src/core/automations/step_mapping.blood).
Omitted, null, zero, negative, fractional, and out-of-range values, wrappers, and
expression fields are invalid. A Delay accepts no Command or branch fields. Its
Step ID must be unique throughout the definition. Commands require `kind: "command"`.

Millisecond precision describes the input, not a scheduling-latency guarantee.
The wait starts when execution reaches the Step after preceding Steps succeed.
Time spent recording its start counts toward the duration. Later Steps require
both elapsed time and committed completion evidence. Unselected or unreached
delays create neither timers nor delay evidence. A selected nested sequence
returns to ordinary sequential execution after it completes.

Every delay counts as one Step node, never as a Command position or Entity
reference. The required Trigger array may be empty, including for delay-only
definitions. Optional branch arms may be omitted, but present arms must be
nonempty. The [branching guide](automation-branching.md#authoring-bounds) links
the current definition and tree bounds.

## A complete HTTP example without device operations

This example needs a running Core, `curl`, and `jq`. The disabled Cron
definition still has a valid Trigger, but only explicit manual invocation runs
it. It has no Entity references and sends no device Commands. For the local
simulator stack, start with `mise run simulator-start` and obtain the Core port
with `mise env --json | jq -r .SIM_CORE_PORT`. Configure the simulator's selected
provider as described in the [README](../../README.md). Use the loopback API address,
not a production endpoint.

```sh
base=http://127.0.0.1:8080
# For the worktree simulator instead:
# base="http://127.0.0.1:$(mise env --json | jq -r .SIM_CORE_PORT)"

definition='{
  "name": "Manual two-second wait",
  "enabled": false,
  "triggers": [
    {"id": "daily", "kind": "cron", "expression": "0 12 * * *"}
  ],
  "steps": [
    {"id": "wait-two-seconds", "kind": "delay", "duration_ms": 2000}
  ]
}'

created=$(curl --fail-with-body -sS -X POST "$base/v1/automations" \
  -H 'content-type: application/json' -d "$definition")
automation_id=$(printf '%s' "$created" | jq -er .id)
curl --fail-with-body -sS "$base/v1/automations/$automation_id"

admitted=$(curl --fail-with-body -sS -X POST \
  "$base/v1/automations/$automation_id/runs" \
  -H 'content-type: application/json' -d '{}')
run_id=$(printf '%s' "$admitted" | jq -er .id)
printf '%s\n' "$admitted" | jq .

# Read history again after the wait; admission is not completion.
curl --fail-with-body -sS "$base/v1/automations/$automation_id/history"
curl --fail-with-body -sS \
  "$base/v1/automations/$automation_id/history/$run_id" | jq .
```

Repeat the history detail GET manually until the Run is terminal. Successful
completion has `status: "succeeded"` and one succeeded Delay in `executions`.
Admission does not wait for execution; unreached Steps have no execution row.

To replace the definition, read its current `revision`, then send a full
replacement with the same definition document, including all nested delays:

```sh
revision=$(curl --fail-with-body -sS "$base/v1/automations/$automation_id" | jq -er .revision)
replacement=$(jq -n --argjson revision "$revision" --argjson definition "$definition" \
  '{expected_revision: $revision, definition: $definition}')
curl --fail-with-body -sS -X PUT "$base/v1/automations/$automation_id" \
  -H 'content-type: application/json' -d "$replacement"
```

For a Command-delay-Command sequence, discover a simulator power Entity with
`GET /v1/entities`, confirm boolean `set` support, and replace `steps` with:

```json
[
    {"id":"on","kind":"command","entity_id":"ent_01950000-0000-7000-8000-000000000001","operation":"set","parameters":{"value":true}},
    {"id":"wait","kind":"delay","duration_ms":2000},
    {"id":"off","kind":"command","entity_id":"ent_01950000-0000-7000-8000-000000000001","operation":"set","parameters":{"value":false}}
]
```

Replace both illustrative IDs with the discovered simulator ID before saving.
Keep the definition disabled for manual testing. This variant sends Commands;
it is not authorization to operate household hardware. An unsuccessful first
Command prevents the delay and final Command. Interruption during the delay
does not turn the light off or undo the earlier Command.

## MCP authoring and evidence

The existing `/mcp` tools use the same canonical definition schema and service
behavior. There is no dedicated delay tool, endpoint, or configuration.

| HTTP operation | Existing MCP tool and arguments |
| --- | --- |
| Create definition | `create_automation` with `{"definition": <the complete definition>}` |
| Read definition | `get_automation` with `automation_id` |
| Full replacement | `replace_automation` with `automation_id`, `expected_revision`, and `definition` |
| Manual admission | `start_automation_run` with `automation_id` |
| List history | `list_automation_history` with `automation_id` and optional `limit`/`cursor` |
| Read Run detail | `get_automation_history_entry` with `automation_id` and `entry_id` |

HTTP and MCP Run detail return one `executions` array, empty before any Step is
reached. Manual `bypass_conditions` affects
only admission Conditions, never busy checks, branch evaluation, or execution
gates.

MCP create/replace and manual admission return compact results rather than
complete HTTP bodies. Follow `run_id` as `entry_id` with
`get_automation_history_entry` for direct Run detail and canonical Delay
evidence. MCP publishes input schemas only.

MCP history lists and HTTP history lists without `filter` return plain
summaries. Adding `?filter=all` (or another filter) to the HTTP history URL
includes Run start/completion timing when available and `context` on an
interrupted Run (its failure code), plus first-page counts for every filter
across the Automation's saved history. It does not report a waiting context.
Follow Run detail or MCP `get_automation_history_entry` for current Step phase
and Delay evidence.

## Active Runs and interruption

A waiting Run remains `running` and occupies the Automation's single-active-Run
slot. Eligible automatic invocations record `automation_busy` Skips; manual
invocations return HTTP 409 with `automation_busy` and create no busy Skip.
Existing admission precedence remains intact, including stale-Fact checks before
busy classification. There is no queue or retrigger-reset behavior.

There is no total Run-duration limit or new process-wide Run cap. Consecutive
delays can keep a Run active for days, retaining its worker and a timer while
waiting. Fact freshness applies at admission, not after each wait.

Editing, disabling, or deleting a definition does not cancel an active Run or
change its immutable snapshot, duration, or remaining sequence. Admission
Conditions are not rechecked after waiting. A later reached branch reads current
coherent State. Caller disconnection does not cancel an admitted Run, and there
is no user-facing Run cancellation API.

| Interruption code | Meaning |
| --- | --- |
| `core_stopping` | Graceful shutdown woke the pending wait and stopped remaining Steps |
| `core_restarted` | Startup atomically interrupted active delays, Command attempts, and Runs |
| `executor_fault` | Progress could not be established; only the affected Run stopped |

Shutdown wakes pending waits promptly. Commands already in flight retain their
existing shutdown policy. Restart never resumes a wait, executes an overdue
Step, or replays a Command. A new manual invocation is new work, not recovery.
Completed delays remain completed even if shutdown interrupts the Run before
its following Step.

Start and completion writes are required gates. A persistence fault prevents
later Steps and starts one Run-scoped cleanup under the same five-second write
budget; SQLite busy may be retried within that budget, but no external effect or
interruption intent is re-executed. Terminal evidence remains unchanged and Core
never invents a Command attempt. Module admission, readiness, and other waits
remain unaffected. If cleanup cannot establish interruption, only the affected
Automation may remain busy until startup recovery; independent Automations can
proceed after their own admission writes succeed. Core logs
`automation run cleanup failed` or `automation run outcome uncertain`. Check
storage health and logs; a missing completion is not permission to continue
manually without checking earlier effects.

## Reading history and the browser

Each reached Delay has a global zero-based `sequence`, `step_id`, `kind`, `phase`
and `started_at`. Terminal records add `completed_at`; interruption evidence adds
`reason_code`. Phases are `running`, `succeeded`, and `interrupted`. Duration
comes from the retained definition rather than duplicated history. A succeeded Delay proves
elapsed waiting and committed evidence, not execution of its following Step.
Run success means the selected sequence completed and can include zero Commands.

Core uses monotonic elapsed time for the wait. `started_at`, `completed_at`, and
derived due time are diagnostic UTC wall-clock timestamps. History derives duration from
the immutable Run snapshot and due time by adding that duration to the recorded
start. Due time is neither timer authority nor a restart instruction. Wall-clock
correction can make completion appear earlier than start or due without changing
the elapsed wait. Global sequence establishes reached order. Corrupt retained identity
or snapshots cause read errors, not invented durations or completion.

The browser shows delay IDs and exact durations in definitions and snapshots,
with the unified execution timeline. An exact 300000 ms displays as 5 minutes;
1001 ms remains 1001 milliseconds. Delay-only definitions show zero Commands
and no fake Entity links. Empty evidence means no delay was reached, not that
the definition contained none.

The dashboard editor can author Delay Steps and display their history. Disabling
an Automation still does not stop an active Run. While a Run is active,
**History** beside the flow refreshes every five seconds. The row shows
elapsed Run time when available, not a countdown to the end of the Delay.

## Compatibility and rollback

Definition and history schemas are v1, stored Delay durations remain plain
integers in the immutable definition revision, and public provenance uses a
required `cause` object. Fresh Blood storage is created only by explicit
`--create`; stopped synthetic Goose36 originals convert offline with
`hearthd migrate --from SOURCE --to TARGET` into a new path, preserving retained
definitions, history, and Delay evidence. There are no numbered in-place
migrations or Down conversions. Keep the stopped source or a matching
pre-upgrade backup with its older binary for rollback; an older binary must not
open the migrated target. See
[expression upgrade guidance](../reference/automation-expressions.md#unified-history-and-upgrade).
Terminal history pruning cascades Delay evidence deletion; running Runs retain
their existing protection.

State waits, calculated durations, resumable suspended Runs, loops, parallel
Steps, retries, compensation, and durable continuation scheduling remain out of
scope. See the [automation storage schema](../../blood/hearthd/src/storage/automations_schema.blood)
and [Delay history](../../blood/hearthd/src/core/automations/delay_history.blood)
for implementation boundaries.
