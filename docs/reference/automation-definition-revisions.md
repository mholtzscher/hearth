# Automation definition storage and upgrades

Automation history keeps its revision numbering. Blood stores each
`(automation_id, revision)` full definition once in the immutable
`automation_definition_revisions` table; the
`automation_definition_revision_immutable` trigger rejects updates. The current
`automations` head references its current revision, and a Run's
`definition_revision` references that same immutable artifact. Each Run retains
its own cause, matched Trigger IDs, admission evaluation, and Step evidence.
Reads assemble the full snapshot from the referenced revision, never from the
current head or live source history. HTTP and MCP Run detail also restore the
pinned admission Condition snapshot from that revision.

Skips store no definition revision. They retain only their matched Trigger
snapshots and admission Condition decision, including the Condition snapshot
for an evaluated false or unknown root. A revision used only by Skips therefore
does not pin an unrelated Step tree after replacement or deletion. This trades
repeated compact configuration for avoiding full-definition retention on
Skip-only revisions.

Deleting an Automation removes its head and cascades its sequence progress;
it does not remove historical artifacts, Runs, or Skips. History maintenance
removes terminal history rows in bounded batches after their retention cutoff;
running Runs are protected. After pruning terminal history, maintenance removes
definition revisions that no current head and no retained history references,
also in bounded batches. `automation_step_executions` rows cascade with their
removed Run. There is no new timer, cache, replay, or cross-module retention
dependency.

## Upgrade and rollback

Fresh Blood storage is created only by an explicit `--create` on a new path.
Normal startup recognizes only the complete schema marked in `hearth_schema`
with the current version; legacy Goose36, unmarked, unknown, and incomplete
SQLite files are rejected before mutation.

Existing synthetic Goose36 originals migrate only offline from a stopped copy
with `hearthd migrate --from SOURCE --to TARGET`. The original source is never
mutated and an existing target is rejected. The migration:

- verifies the frozen Goose36 schema and Goose ledger and copies committed
  source plus WAL bytes into private scratch storage;
- copies Automation definition revisions, heads, sequence progress, schedule
  watermark, history, and Step execution evidence, and validates every retained
  definition before publishing;
- omits removed transport outbox tables and `automation_fact_receipts`;
- publishes the target only after validation, integrity, and adapter
  reconciliation; failed or interrupted copies leave no usable target.

Retained definition JSON is copied byte-for-byte, including historical revisions
referenced only by Runs. Existing `data_evidence` and value evidence labels are
preserved; old values remain `legacy_unavailable`, not reconstructed. See
[expression upgrade guidance](automation-expressions.md#unified-history-and-upgrade).

Blood has no numbered in-place migrations or automatic reset/adoption of old
development databases. Keep the stopped original or a pre-upgrade backup with
its matching older binary for rollback; an older binary cannot open the new
target. The source storage schema is
[automations_schema.blood](../../blood/hearthd/src/storage/automations_schema.blood).
