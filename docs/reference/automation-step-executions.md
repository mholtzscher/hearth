# Automation Step execution storage

Each Run retains one sparse `automation_step_executions` trace. A row identifies
one durably recorded reach by `(run_id, step_id)`; its sequence is allocated in
the insertion transaction. Unreached and unselected instructions have no rows.
Missing evidence does not prove an instruction was never visited and cannot
establish successful progress.

Definition/history v1 extends this same trace with `read_state`, `set_variables`,
actual resolved effect inputs, copied Function outputs and safe value failures.
Initialization is Run-level evidence. A reached pre-reservation value failure has
no fabricated external identity; provider success followed by unusable output
retains that success while failing Step/Run progress. There is no parallel Step
journal. See [Automation expressions](automation-expressions.md).

A `sub_automation` row links a parent Step to the child Run it admitted, or
records why no child Run started. The child keeps its own trace; the parent row
holds only the link and outcome. See
[Reusable Automations](../guides/reusable-automations.md).

The immutable definition revision owns configuration. Native columns own kind,
phase, sequence, and lifecycle timestamps. Strict typed JSON owns only execution
evidence: reserved identities, verified links, provider/Invocation outcomes, and
branch evaluations/selections. Branch selection is instantaneous, not a span
over its children. A successful selection, including no match, uses the common
`succeeded` phase; it does not establish that any child succeeded. Neither
wall-clock order nor timestamp monotonicity defines execution order. Storage is
the [Blood automation schema](../../blood/hearthd/src/storage/automations_schema.blood);
transitions are recorded by
[step_store.blood](../../blood/hearthd/src/core/automations/step_store.blood)
and [execution_guard.blood](../../blood/hearthd/src/core/automations/execution_guard.blood).

## Transition boundaries

### Internal lifecycle model

Every reached Step uses a closed kind-specific execution state. Command,
Notification, and Function states distinguish running, succeeded, failed, and
interrupted; Delay distinguishes running, succeeded, and interrupted.
SubAutomation distinguishes running, succeeded, rejected (`automation_not_found`,
`automation_busy`, or a Condition Skip), child failed, and interrupted; rejected
and child-failed rows both use the `failed` phase. Branch decisions, `read_state`,
`set_variables`, and value-resolution failures are instantaneous: each inserts
one `succeeded` or `failed` row whose completion time equals its start time.

Only terminal variants carry a completion timestamp. Command reservations and
verified success evidence remain distinct; Notification failures distinguish
pre-admission rejection from authoritative provider failure; Function failures
retain their catalog and invocation evidence. Phase, completion time, and Run
failure derive from these variants. They are not independently mutable fields.

Runtime helpers pass reserved identities and typed terminal states directly to
the common recording inputs. Terminal-state interfaces exclude running values
from completion evidence; independent repository and codec validation still
reject malformed identities, times, reasons, and contradictory links. There is
no generic executor or callback registry.

### Persistence checks

All recording operations independently validate their input. They read the
transaction's running parent and retained definition, not the current head.
They never hold the transaction during external execution or a Delay.

| Operation/input | Transaction-local checks and reads |
| --- | --- |
| Command start reach | Valid Run/Step/time and Command/correlation reservation; retained Command instruction is next on the selected path; no duplicate reach or running sibling; allocate sequence and insert before dispatch |
| Delay start reach | Valid identity/time; retained Delay is next; no duplicate reach or active sibling; duration remains in the definition |
| Notification start reach | Valid identity/time and Attempt reservation; retained Notification is next; no duplicate reach or active sibling; preserve globally unique Attempt reservation |
| Function start reach | Valid identity/time and Invocation reservation; retained Function is next; no duplicate reach or active sibling; preserve globally unique Invocation reservation |
| Branch decision reach | Valid typed decision against retained branch configuration and Run matches; branch is next, insert-once; selection commits before child traversal; unknown/error also fails parent atomically |
| Command interruption | Fixed interruption reason and valid time; retained Command is next; preserve the reserved identity on terminal evidence without fabricating a Command outcome and interrupt parent atomically |
| Set Variables assignment | Retained `set_variables` Step is next; assigned values agree with the Step's literal assignments; insert-once terminal row |
| Read State capture | Retained `read_state` Step is next; read output, Observation evidence, or unusable reason; insert-once terminal row |
| Value-resolution failure | Retained Step of the named kind is next; insert a failed row with a safe value failure and no fabricated reservation; fail parent atomically |
| SubAutomation admission | Retained SubAutomation is next; in one transaction, either reject (`automation_not_found`, `automation_busy`, or a Condition Skip with its `skip_id`) and fail parent, or persist the child Run and a running row linking `child_run_id` |
| Command completion | Running target and parent; retained instruction kind; exact Command/correlation reservation and any verified link; typed result; failure/interruption terminalizes parent in the same transaction |
| Delay completion | Running Delay and parent; retained instruction kind; terminal time and optional fixed interruption reason; interruption terminalizes parent atomically |
| Notification completion | Running target and parent; retained instruction kind; exact Attempt reservation; provider evidence or established pre-admission/interruption reason; non-success terminalizes parent atomically |
| Function completion | Running target and parent; retained instruction kind; exact Invocation reservation; typed terminal state and matching completion time; non-success terminalizes parent atomically |
| SubAutomation child completion | Running SubAutomation and parent; linked child is terminal and names this parent Run, Step, and target Automation; copy child failure code on failure or interruption; non-success fails parent atomically |
| SubAutomation stop | Running SubAutomation; local `core_stopping` only; interrupt the row and parent atomically |
| Run completion | Valid terminal outcome and running parent; success requires every selected instruction to have succeeded on the validated Run path; a terminal failure or interruption records its code and completion atomically |
| Scoped cleanup/startup | Update running trace rows before running parents in one transaction; preserve terminal evidence and uncertain reservations; scoped cleanup leaves unrelated Runs untouched |

Run reach replay validates the retained trace prefix, including branch
decisions and data-Step evidence, before appending the next row; it never
re-evaluates Conditions against current State or re-executes external effects.
Completion checks its target reservation and outcome proof. The single-running
partial unique index and the unique Attempt, Invocation, and child Run
expression indexes remain final database guards.
There is no process-global definition or progress cache.

Unrelated pre-existing evidence corruption is detected on detail reconstruction
or final trace validation, not by decoding all historical outcomes for an
otherwise local transition. Every interpreted target, configuration, and control
value still receives its operation's checks. Summary history queries do not load
the revision document or trace.

## Execution and public history

Executors retain ownership of external reconciliation. Only successful durable
completion permits the next effect. An ambiguous persistence result stops the
Run and makes one scoped cleanup attempt; it never retries the external effect.
Startup classifies unresolved work as interrupted, without adoption or replay.
Function reservations remain single-owner through invocation completion, and application shutdown ordering is unchanged.

HTTP and MCP expose the same sparse `executions` array directly from the retained
trace. Each entry has `step_id`, global zero-based `sequence`, `kind`, `phase`,
`started_at`, optional `completed_at`, and strictly typed `evidence`. Only reached
instructions appear; unreached Commands have no synthesized `not_attempted`
entry. Delay configuration remains in the immutable snapshot. Branch success
records selection only, while Notification success means acceptance and preserves
the provider outcome. Successful detail reads enforce the selected-path
completeness rule as completion. There is no execution UUID, attempt counter,
replay, or schema revision.

This intentionally uses the sparse `executions` contract instead of the former
five-array history shape. HTTP, MCP, and the dashboard consumers use this
contract; no compatibility projection remains. Reserved Command and correlation
IDs are public evidence of a reservation, not proof of admission or dispatch.
Only `verified_command_id` provides a verified Command detail link. The browser
renders one cross-kind timeline per Run.

## Upgrade and rollback

Current storage is the Blood automation schema
(see [automations_schema.blood](../../blood/hearthd/src/storage/automations_schema.blood)),
created fresh only by explicit `--create`. Normal startup rejects legacy
Goose36, unmarked, and incomplete files. Convert a stopped synthetic Goose36
original offline with `hearthd migrate --from SOURCE --to TARGET` into a new
path; migration validates retained definitions and copies retained Step
executions with their phases, timestamps, evidence, and `data_evidence` labels.
Existing `legacy_unavailable` runs remain labeled rather than reconstructing
input/output values. There are no numbered Blood migrations, resets, or Down
steps.

Keep the stopped source or a matching pre-upgrade backup for rollback with its
older binary; an older binary must not open the migrated target. See
[definition storage revisions](automation-definition-revisions.md).
