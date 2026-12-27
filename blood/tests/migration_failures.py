"""Reject invalid stopped legacy sources and occupied targets without changes."""

import os
from pathlib import Path
import tempfile

import migration_rows


def _build(root, name, *, extra_sql=None, mutate=None):
    source = root / "source.sqlite"
    migration_rows.write_source(
        source, name, extra_sql=extra_sql, mutate=mutate
    )
    return source


def _refused(binary, migrate_fn, source, target, label):
    before = migration_rows.source_state(source)
    target_before = migration_rows.source_state(target)
    result = migrate_fn(binary, source, target)
    if result.returncode <= 0:
        raise AssertionError(
            f"rejection {label}: expected clean nonzero refusal, "
            f"got status {result.returncode}: {result.stderr.strip()}"
        )
    migration_rows.assert_unchanged(
        f"rejection {label} source", before, migration_rows.source_state(source)
    )
    migration_rows.assert_unchanged(
        f"rejection {label} target",
        target_before,
        migration_rows.source_state(target),
    )
    return result


def _wrong_version(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(
            root,
            None,
            extra_sql="UPDATE goose_db_version SET version_id=37 WHERE id=37;",
        )
        _refused(binary, migrate_fn, source, root / "target.sqlite", "wrong version")


def _schema_drift_trigger(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(
            root,
            None,
            extra_sql="""
DROP TRIGGER automation_definition_revision_immutable;
CREATE TRIGGER automation_definition_revision_immutable
BEFORE UPDATE ON automation_definition_revisions
BEGIN SELECT 1; END;
""",
        )
        _refused(
            binary, migrate_fn, source, root / "target.sqlite", "trigger drift"
        )


def _schema_drift_index(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(
            root,
            None,
            extra_sql="""
DROP INDEX entities_device_id_idx;
CREATE INDEX entities_device_id_idx ON entities(id);
""",
        )
        _refused(binary, migrate_fn, source, root / "target.sqlite", "index drift")


def _inconsistent_head(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(
            root,
            "functions",
            extra_sql=(
                "UPDATE adapter_health_heads SET snapshot_json="
                "replace(snapshot_json, '\"revision\":3', '\"revision\":4');"
            ),
        )
        _refused(
            binary, migrate_fn, source, root / "target.sqlite", "inconsistent head"
        )


def _invalid_unseeded(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(
            root,
            "functions",
            extra_sql="""
DELETE FROM adapter_health_heads;
UPDATE adapter_instances SET health_since='not-a-timestamp'
WHERE adapter_id='sim-functions';
""",
        )
        _refused(binary, migrate_fn, source, root / "target.sqlite", "invalid unseeded")


def _malformed_pin_mutation(conn):
    row = conn.execute(
        "SELECT automation_id, revision, definition_json "
        "FROM automation_definition_revisions"
    ).fetchone()
    if row is None or "sha256-v1:" not in row[2]:
        raise AssertionError("functions fixture has no function pin")
    definition = row[2].replace("sha256-v1:", "sha256-v1:BAD", 1)
    conn.execute("PRAGMA foreign_keys=OFF")
    conn.execute(
        "DELETE FROM automation_definition_revisions "
        "WHERE automation_id=? AND revision=?",
        (row[0], row[1]),
    )
    conn.execute(
        "INSERT INTO automation_definition_revisions(automation_id, revision, definition_json) "
        "VALUES(?, ?, ?)",
        (row[0], row[1], definition),
    )
    conn.commit()
    conn.execute("PRAGMA foreign_keys=ON")


def _malformed_pin(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(root, "functions", mutate=_malformed_pin_mutation)
        _refused(binary, migrate_fn, source, root / "target.sqlite", "malformed pin")


def _input_output_collision(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(root, None)
        _refused(binary, migrate_fn, source, source, "same path")
        alias = root / "alias"
        alias.symlink_to(root, target_is_directory=True)
        _refused(binary, migrate_fn, source, alias / source.name, "alias path")
        _refused(
            binary, migrate_fn, source, Path(str(source) + "-wal"),
            "source sidecar path",
        )


def _existing_target(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(root, None)
        target = root / "target.sqlite"
        target.write_bytes(b"pre-existing target bytes")
        os.chmod(target, 0o600)
        _refused(binary, migrate_fn, source, target, "existing target")


def _existing_target_sidecars(binary, migrate_fn):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-reject-") as directory:
        root = Path(directory).resolve()
        source = _build(root, None)
        target = root / "target.sqlite"
        for suffix, data in (
            ("-wal", b"pre-existing wal"),
            ("-shm", b"pre-existing shm"),
            ("-journal", b"pre-existing journal"),
        ):
            sidecar = Path(str(target) + suffix)
            sidecar.write_bytes(data)
            os.chmod(sidecar, 0o600)
        _refused(binary, migrate_fn, source, target, "existing target sidecars")


_CASES = (
    ("wrong version", _wrong_version),
    ("schema drift trigger", _schema_drift_trigger),
    ("schema drift index", _schema_drift_index),
    ("hidden inconsistent head", _inconsistent_head),
    ("invalid unseeded", _invalid_unseeded),
    ("malformed pin", _malformed_pin),
    ("input/output collision", _input_output_collision),
    ("existing target", _existing_target),
    ("existing target sidecars", _existing_target_sidecars),
)


def run(binary, migrate_fn):
    passed = []
    for name, case in _CASES:
        case(binary, migrate_fn)
        passed.append(name)
    return passed
