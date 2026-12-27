# Reusable Automations

Define a household sequence once and call it manually or from another Automation.
A SubAutomation Step starts a separate child Run and waits for it to succeed
before the parent continues. The dashboard labels this Step **Sub-automation**;
its target remains an ordinary, independently runnable Automation.

## Create a reusable sequence

Use `POST /v1/automations` or the `create_automation` MCP tool. An explicit empty
Trigger array means the definition has no automatic triggers. The `triggers`
member remains required; omission and `null` are invalid.

Find an Entity with `GET /v1/entities` or MCP `list_entities`, then inspect it
with `GET /v1/entities/{entity_id}` or `get_entity`. Check its `support.operations`
for `set` and confirm that the Operation accepts the example's boolean `value`.
Replace the example's Entity ID with the discovered ID. See the
[README](../../README.md) for setup and the
[operation parameter contracts](../../contracts/operation-parameters/v1/operation-parameters.json)
for operation parameter schemas.

```json
{
  "name": "Movie night",
  "enabled": true,
  "triggers": [],
  "steps": [
    {
      "id": "ceiling-off",
      "kind": "command",
      "entity_id": "ent_019a1b2c-3d4e-7000-8000-000000000001",
      "operation": "set",
      "parameters": {"value": false}
    }
  ]
}
```

Run it with the dashboard's **Run now** button,
`POST /v1/automations/{automation_id}/runs`, or `start_automation_run`.
The HTTP operation returns `202 Accepted` after admission; read history for the
outcome. A disabled definition remains explicitly callable. Enablement controls
automatic admission.

## Run it from another Automation

Add a SubAutomation Step using the target's returned Automation ID:

```json
{
  "id": "movie-night",
  "kind": "sub_automation",
  "automation_id": "aut_019a1b2c-3d4e-7000-8000-000000000002"
}
```

The target must exist when the caller is saved. It can have its own Triggers or
an empty Trigger list. SubAutomation Steps work inside selected branches as well
as at the top level. Targets are static IDs; a SubAutomation Step accepts no
expressions, arguments, return values, or Condition bypass.

The child's current definition is selected when invocation reaches admission.
Later edits, disablement, or deletion do not change that Run's snapshot. The
child evaluates its own admission Conditions and initializes its own values.
Parent variables, Step outputs, and Trigger matches are not inherited. See
[expression context](../reference/automation-expressions.md).

The next parent Step runs only after both child success and the parent's
SubAutomation completion have been committed. Earlier effects are not undone if
a later Step fails. Command success retains the Operation's existing outcome
semantics; it does not add physical-device confirmation.

## Failures and interruption

| Situation | Parent SubAutomation outcome |
| --- | --- |
| Target deleted before admission | Failed: `automation_not_found` |
| Target already has an active Run | Failed: `automation_busy` |
| Child Conditions false or unknown | Failed: `conditions_false` or `conditions_unknown`, with a linked child Skip |
| Child Run fails | Failed: `automation_run_failed`, retaining the child's failure code |
| Child Run is interrupted outside shutdown | Failed: `automation_run_interrupted`, retaining the child's failure code |
| Core stops during an active wait | Interrupted: `core_stopping` |
| Startup finds unfinished execution | Interrupted: `core_restarted` |

Busy invocation never joins an existing Run, queues, or retries. The same rule
breaks recursive calls: A → B → A fails when B tries to admit the already-running
A. Two sequential calls can each start a new child after the preceding child
finishes.

Shutdown joins nested execution before closing its resources. Restart never
resumes the parent, even if the child succeeded just before shutdown. A
persistence or admission fault stops downstream work through the Run-scoped
interruption path; child Conditions and the child Run or Skip are evaluated
inside the child admission transaction, so a failed admission writes neither
outcome and does not advance the parent. If cleanup cannot establish
interruption, the affected Run may stay busy until startup recovery while
independent Runs proceed.

## Read the history

List the parent's history with `GET /v1/automations/{automation_id}/history` or
MCP `list_automation_history` with `automation_id`. For Activity summaries,
append `?filter=all` to the HTTP list URL. The first page includes counts
for the parent Automation only.

Read an entry with
`GET /v1/automations/{automation_id}/history/{entry_id}` or MCP
`get_automation_history_entry` with `automation_id` and `entry_id`. Use the
target Automation ID and linked child Run or Skip ID to read the child's detail
the same way.

The parent retains `kind: "sub_automation"` execution evidence with `child_run_id` on
admission, or `skip_id` when child Conditions block admission. The child Run or
Skip has `cause.kind: "invocation"` and records `parent_automation_id`,
`parent_run_id`, and `parent_step_id`. Invoked Runs have no matched Triggers.

The dashboard links target definitions, child history, and the parent Run.
Related histories have independent retention: an expired child link does not
invalidate the parent's retained outcome.

While a Run is active, **History** beside that Automation's flow refreshes
every five seconds, even if the filter hides the Run. To check completion
through HTTP or MCP, read the Run detail again.

## Upgrade and rollback

SubAutomation definitions, Runs, Skips, and invocation links use the current
Blood automation schema. Fresh storage is created only by explicit `--create`;
a stopped synthetic Goose36 original converts offline with
`hearthd migrate --from SOURCE --to TARGET` into a new path, preserving
definitions, history, and execution evidence. Older binaries cannot open the
migrated target; keep the stopped source or a matching backup for rollback.
There are no numbered in-place migrations or lossy Down conversions.
