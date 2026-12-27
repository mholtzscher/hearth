# SQLite mapping standards

These rules apply to handwritten conversions between SQLite values and domain
values in the native Blood service.
[`storage/sqlite.blood`](../../blood/hearthd/src/storage/sqlite.blood) defines
`Database`, `Value`, and `StorageError`; each module owns its SQL and
conversions.

Apply the error rules in [the coding standards](../../CODING_STANDARDS.md) and
[persistence error contracts](persistence-error-contracts.md). Choose verification
boundaries from [the testing guide](../guides/testing.md).

## Make the stored-row validation contract explicit

Identify the invariants SQL guarantees and validate the remaining domain invariants
required to construct the returned result.

**Why:** A SQL-valid row can still contain unusable domain evidence.
**Applies to:** New and changed handwritten SQLite persistence mappings. Existing
differences are scoped migration candidates, not permission for unrelated cleanup.
**Source:** stated

Reuse SDK parsers and validators where appropriate. Keep summaries limited to
their selected evidence; do not fetch detail-only data for symmetry. Establish the
SQL guarantees from the selected projection and its constraints, including nullable
columns introduced by joins, rather than assuming write validation proves retained
data is usable.

Validate retained representation and the evidence needed by the consuming
operation. Do not automatically reapply current admission, normalization, size,
or timeout policy to historical values. Trust applicable SQL constraints for
base-table shape, accounting for joins. Add further corruption checks only for
a concrete failure with a proportionate consequence; keep dispatch safety,
transactional eligibility, and outcome-evidence checks at their owning boundaries.

`core/devices/command_mapping.blood` relies on SQL for terminal time, observation
presence, and failure code per status. Its decoder checks the operation outcome
kind, runtime requirement, and combination of status and evidence. The notification
attempt decoder in `core/notifications/attempt_mapping.blood` relies on SQL for
completion and receipt nullability; it validates retained outcome and reason codes
without imposing current provider input limits on historical receipts. Availability
decoding relies on SQL for status and reason shape, preserves historical reason
namespaces, and lets the decoder reject unusable pairs. Function catalog decoding
relies on SQL for unique revisions and JSON syntax, then checks identity, UTC time,
and the complete descriptor set before discovery or retry.

Bad:

```text
Cast a retained Notification reason code into the domain without establishing
that the outcome permits it.
```

Good:

```text
SQL establishes lifecycle column shape. The decoder validates the retained
outcome/reason combination using the domain's evidence rules.
```

## Give persistence conversions resource-specific files

Place handwritten persistence conversions in `<resource>_mapping.blood`, including
operation-only mappings. Primitive timestamp and SQL NULL helpers stay with the
owning module or its resource mapping.

**Why:** Predictable file roles make conversions discoverable across modules.
**Applies to:** New and changed handwritten SQLite persistence mappings. Existing
differences are scoped migration candidates, not permission for unrelated cleanup.
**Source:** stated

Keep related domain reconstruction together. Operation files retain SQL execution,
transaction orchestration, and checks against current transactional state. The file
convention creates no new module or interface boundary. Add no empty files or
per-operation modules for symmetry.

Bad:

```text
attempt_completion.blood contains transaction orchestration and a buried
Notification attempt row decoder.
```

Good:

```text
attempt_completion.blood # terminal write transactions
attempts.blood           # admission, reads, and recovery SQL
attempt_mapping.blood    # attempt and destination row decoding and column encoding
availability_mapping.blood # availability row decoding, digest, and request time
```

## Name the row conversion consistently

Name row-to-domain functions `<resource>_from_row`, whether shared or
operation-only, using descriptive alternatives for projections and multi-input
reconstruction.

**Why:** Readers can identify input and result without learning a different verb
in every module.
**Applies to:** New and changed handwritten SQLite row-to-domain conversions.
Existing differences are scoped migration candidates, not permission for unrelated
cleanup. Column encoders and primitive helpers retain names that describe their
actual inputs and results rather than acquiring a `_from_row` suffix.
**Source:** stated

Bad:

```text
mapAttempt, automationRecord, and decodeInvocation all decode one stored resource
with different naming conventions.
```

Good:

```text
attempt_from_row
command_from_row
invocation_from_row
instance_from_row           # Adapter instance row projection
owned_mapping_row           # Owned mapping projection
history_from_row            # History projection with support input
```

## Make timestamp compatibility explicit

Preserve each column's stored timestamp encoding and accepted legacy
representations, using canonical fixed-width UTC for new or changed timestamp
contracts that rely on lexical TEXT ordering.

**Why:** TEXT ordering, cursors, and historical reads depend on stored
representations.
**Applies to:** New and changed handwritten SQLite timestamp mappings. Existing
differences are scoped migration candidates, not permission for unrelated cleanup.
An edit to an existing helper does not itself authorize changing its storage
contract.
**Source:** stated

Treat storage-byte or decoder-compatibility changes as explicit migration
decisions. Review affected columns, ordering and cursor behavior, retained rows,
and migration compatibility before changing the contract. A shared helper or
consistent filename does not require a single encoding across existing columns.

`hearthd.core.storage_time` formats a `std.time.Timestamp` as fixed-width UTC:
`2006-01-02T15:04:05.000000000Z`. Lexical ordering and equality then agree with
represented instants. Conversion stays with each owning module. Nullable helpers
retain their existing none/zero semantics, and decoders using
`std.time.parse_rfc3339` continue to accept existing RFC3339Nano rows.

Accepting an old representation does not normalize stored bytes or make mixed-width
TEXT ordering safe. Reusing a pre-cutover database with mixed timestamp widths is
unsupported. New databases receive the marked schema only from explicit
`hearthd --create` on a missing path; `Database.boot(path, .Create)` uses exclusive
creation. Normal startup recognizes the complete marked schema (`hearth_schema`
singleton with version 1 and all required objects) and refuses missing, invalid,
empty, legacy, unmarked, incomplete, and unsupported-version files without changing
bytes ([storage/schema.blood](../../blood/hearthd/src/storage/schema.blood),
[schema_tests.blood](../../blood/hearthd/src/storage/schema_tests.blood)). Stop
every writer before selecting a fresh database or archiving a database with its
WAL and SHM files; never delete retained data implicitly. Discard cursors from
a replaced database.

JSON evidence, fingerprints and public HTTP/MCP timestamps retain their own
serialization contracts. For example, availability request fingerprints trim
trailing fractional zeros, while HTTP and JSON responses use
`std.time.format_rfc3339`. Do not rewrite them merely to match SQLite scalar TEXT.
Receive order and retained lifecycle evidence, not diagnostic wall-clock order,
govern State advancement and execution progress.

## Compare the target schema and publish the marker last

Offline conversion runs `hearthd migrate --from SOURCE --to TARGET` on one stopped
synthetic v0.46.0 database. It copies the source and its committed WAL into a
private scratch directory beside the target; the original is never opened by
SQLite or modified. Preparation rejects invalid paths, hot journals, non-regular
files, an existing target, and any target WAL, SHM, or journal file, then removes
only its own scratch on failure ([storage/offline_copy.blood](../../blood/hearthd/src/storage/offline_copy.blood),
[offline_copy_tests.blood](../../blood/hearthd/src/storage/offline_copy_tests.blood)).
The SQLite Backup API creates a private legacy copy; conversion transforms only
that copy.

[upgrade/legacy_schema.blood](../../blood/hearthd/src/upgrade/legacy_schema.blood)
recognizes the exact Goose 36 schema and ledger and fixes
`legacy_receive_order` at the last legacy health transition before conversion
writes. [upgrade/retained_rows.blood](../../blood/hearthd/src/upgrade/retained_rows.blood)
copies retained rows and sequence high-waters. Conversion builds the fresh
unmarked schema and copies only retained rows, so obsolete transport tables,
`automation_fact_receipts`, obsolete runtime columns and indexes, and superseded
health projection objects are absent. It validates retained Function
catalogs and invocations and Automation definitions, then reconciles abandoned
generations at the supplied timestamp and seeds Entity baselines only where the
final pair differs from preserved history
([upgrade/migrate.blood](../../blood/hearthd/src/upgrade/migrate.blood),
[upgrade/reconcile.blood](../../blood/hearthd/src/upgrade/reconcile.blood)).
Retained timestamps are copied without backfill.

Before publication,
[upgrade/target_schema.blood](../../blood/hearthd/src/upgrade/target_schema.blood)
compares every object in `main.sqlite_schema` — type, name, table, and SQL —
against a fresh unmarked schema built by `Database.create_unmarked` on an
independent in-memory connection, excluding the attached legacy database. Missing,
extra, or changed tables, indexes, triggers, and constraints fail conversion
([target_schema_tests.blood](../../blood/hearthd/src/upgrade/target_schema_tests.blood)).
Only after copies, reconciliation, integrity, foreign-key, and schema checks pass
does conversion publish `hearth_schema` last in its own transaction. `migrate`
then checkpoints and closes staging and publishes the target without replacing
an existing path. A
failed or interrupted partial copy remains unmarked and unbootable; the original
source remains untouched.
