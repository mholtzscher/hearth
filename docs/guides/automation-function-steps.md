# Automation Function Steps

Use a `function` Step to invoke an Adapter-defined capability from an Automation.
Unlike a Command Step, it targets an Adapter Function rather than an Entity
Operation. Functions can appear in the top-level sequence or any If/Choose arm.

## Author a Function Step

1. List Adapter IDs with `GET /v1/adapters`, then list one Adapter's Functions
   with `GET /v1/adapters/{adapter_id}/functions`.
2. Read the Function with `GET /v1/adapters/{adapter_id}/functions/{function_key}`
   or MCP `get_adapter_function`. Copy its `contract_fingerprint` into the Step
   and build `arguments` from its input schema.
3. Create the Automation by sending the definition to `POST /v1/automations`.
   To replace an Automation, send
   `{"expected_revision": <current revision>, "definition": <definition>}` to
   `PUT /v1/automations/{automation_id}`.
4. Start a manual Run with `POST /v1/automations/{automation_id}/runs`. The 202
   response's `Location` header names the Run's history entry, which lists the
   Function Step in `executions`.

This definition requests a refresh of one supported Zigbee2MQTT Entity when run
manually. A successful invocation confirms publication, not fresh State. Replace
the Adapter ID, fingerprint, and Entity ID with values from your discovery reads:

```json
{
  "name": "Refresh office sensor",
  "enabled": true,
  "triggers": [],
  "steps": [
    {
      "id": "refresh-sensor",
      "kind": "function",
      "adapter_id": "zigbee2mqtt",
      "function_key": "refresh_entity",
      "contract_fingerprint": "<copy from Function discovery>",
      "arguments": {"entity_id": "<canonical Entity ID>"}
    }
  ]
}
```

Supply literal `arguments` or mutually exclusive `arguments_expr` source that
resolves to an object. The
Adapter, Function key and fingerprint remain static. Saving validates references
in all branches and validates literal arguments; reached expression arguments
are validated before reservation. A retained offline catalog can validate a save;
executing requires an active Adapter runtime. See
[Automation expressions](../reference/automation-expressions.md) for values and bounds.

### Save-time failures

Save-time validation in
[function_references.blood](../../blood/hearthd/src/core/automations/function_references.blood)
reads retained Adapter discovery without requiring an active runtime. A missing
Adapter or Function, a changed declared contract fingerprint, or literal
`arguments` that are not an object accepted by the retained Function
descriptor's input schema fails the save. HTTP returns 422 problem
`invalid_function_reference` with `diagnostics` and an `errors` entry carrying
a safe message and `location`. Real MCP `create_automation` and
`replace_automation` return `invalid_automation` with a `diagnostics` entry,
flat `step_id` and `reason_code`, and no flat `path`; `present_automation` and
the Agent-native `propose_automation_changes` draft check use the same
definition failure. The fixed reason codes are `adapter_not_found`,
`function_not_found`, `function_contract_changed`, and
`invalid_function_arguments`. Submitted argument values and fingerprints are
never echoed. See
[Automation definition diagnostics](../reference/automation-definition-diagnostics.md).

Expression `arguments_expr` are not evaluated at save time and require no dummy
object: saving compiles the expression and validates the static reference and
fingerprint. A retained catalog can validate a save even while its Adapter
runtime is offline; executing requires an active runtime.

Corrupt retained discovery, storage failures, and other operational failures map
to safe HTTP 500 `internal_error` or MCP `internal_error`; causes, fingerprints,
and argument values are not echoed as response diagnostics. Expected request
cancellation keeps the existing cancellation policy. Runtime invocation
classifications are unchanged.

Function Steps share the effect/data leaf bound with Commands, Notifications, and
data Steps. See the [authoring bounds](automation-branching.md#authoring-bounds)
for the current definition limits. On the Automation page, use the
definition JSON editor to add a discovered Function. Its Step panel shows
the Adapter and Function key and edits the arguments object or expression.
Use **Edit as JSON** to change the reference and its fingerprint.

## Adapter restarts and contract changes

The fingerprint binds the Function key, normalized input/output schemas, and
deadline. It does not bind the Function catalog revision. An ordinary Adapter
restart with the same contract therefore needs no Automation update. Changed
schema/deadline contracts fail without dispatch until you inspect the new
descriptor and explicitly replace the fingerprint with the normal Automation
revision check. A catalog change during admission can fail that Run even when a
later catalog is equivalent; there is no automatic rediscovery/retry.

Object-key order and whitespace do not change the fingerprint. Array order,
numeric spelling, and schema annotations do. The outer description does not.
The fingerprint does not prove unchanged vendor behavior or authenticate an Adapter.
One-off Function invocations still require the current `catalog_revision`.

## Outcomes and history

A reached Function Step resolves and validates arguments before reserving an
invocation identity and asking the Adapter service to execute. A rejection at
that first gate records a value failure without an invocation ID. Only retained
`succeeded` invocation evidence with a usable copied output allows the
next Step. `failed`, `not_executed`, and `unknown` all fail the Run. Known
pre-admission failures, such as a missing Function or changed contract, fail with
no fabricated invocation outcome. Unverifiable progress or persistence failure
interrupts only the affected Run. No automatic retry, fallback, replay, or undo
of preceding effects occurs.

Run detail includes Function rows in its single `executions` timeline. Unselected
or unreached Function leaves have no execution row. An `invocation_id` is a
reserved link, not proof that the Adapter received a request. Use the existing
Function invocation detail API for independent invocation evidence. Resolved
arguments and verified copied outputs remain in the Automation execution after
that invocation is pruned. Only a successfully copied output becomes
`steps.<id>.output`. If copying fails, the provider outcome remains succeeded but
the Step and Run fail; the provider is never retried. Arguments also remain in
definitions and retained revisions: keep secrets in Adapter-held credentials,
not Function arguments. Diagnostics do not log raw arguments/results.

Shutdown lets a reserved call settle before withdrawing its dependencies, but
does not execute the following Step. Restart interrupts unfinished Runs and never
continues their sequences or invokes their Functions again. `unknown` means an
effect might have occurred; repeating the call can repeat that effect.

Start and completion times are diagnostic UTC timestamps, not lifecycle ordering
guards. A backward clock correction between Run start, Step reservation,
Invocation admission, or completion does not invalidate Function evidence or
prevent startup recovery. Reached positions, reserved identities, and retained
outcomes establish progress; Core never clamps timestamps or rewrites terminal
evidence on repeated recovery. Execution deadlines remain enforced.

## Upgrade and rollback

Current definition/history schemas are v1. Fresh Blood storage is created only by
explicit `--create`; stopped synthetic Goose36 originals convert offline with
`hearthd migrate --from SOURCE --to TARGET` into a new path. Migration validates
retained functions and definitions and copies retained definitions, history, and
execution evidence without inventing historical outputs. Existing stored literal
arguments and `legacy_unavailable` labels remain as stored. There is no numbered
in-place migration, Down conversion, or automatic rediscovery.

Keep the stopped original or a matching pre-upgrade backup with its older binary
for rollback; an older binary must not open the migrated target. See
[upgrade and rollback](../reference/automation-expressions.md#unified-history-and-upgrade).

See [Adapter Functions](../reference/adapter-functions.md) for invocation guarantees.
Storage and completion are in the
[automations storage schema](../../blood/hearthd/src/storage/automations_schema.blood),
[function references](../../blood/hearthd/src/core/automations/function_references.blood),
[Function effect start](../../blood/hearthd/src/effect_start.blood), and
[Function effect history](../../blood/hearthd/src/core/automations/effect_history.blood).
