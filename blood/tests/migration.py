"""Black-box checks for the stopped v0.46.0 -> current hearthd migration."""

import argparse
from pathlib import Path
import signal
import socket
import subprocess
import tempfile

import lifecycle
import migration_failures
import migration_rows


_MIGRATE_TIMEOUT = 30


def seed(source, name):
    """Assemble one stopped v0.46.0 fixture at source with WAL-only data."""
    return migration_rows.write_source(source, name)


def migrate(binary, source, target):
    """Run the real hearthd migrate CLI in an isolated credential-free env."""
    binary = str(Path(binary).resolve(strict=True))
    source_path = str(Path(source).absolute())
    target_path = str(Path(target).absolute())
    with tempfile.TemporaryDirectory(prefix="hearth-migration-env-") as directory:
        root = Path(directory)
        for name in ("home", "tmp", "cwd"):
            (root / name).mkdir()
        env = {
            "HOME": str(root / "home"),
            "TMPDIR": str(root / "tmp"),
            "PATH": "/usr/bin:/bin",
            "LC_ALL": "C",
            "TZ": "UTC",
        }
        try:
            return subprocess.run(
                [binary, "migrate", "--from", source_path, "--to", target_path],
                cwd=root / "cwd",
                env=env,
                stdin=subprocess.DEVNULL,
                stdout=subprocess.PIPE,
                stderr=subprocess.PIPE,
                text=True,
                errors="replace",
                timeout=_MIGRATE_TIMEOUT,
            )
        except subprocess.TimeoutExpired:
            raise AssertionError(
                f"hearthd migrate exceeded {_MIGRATE_TIMEOUT}s"
            ) from None


def _pristine_schema(binary):
    binary = Path(binary).resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="hearth-migration-pristine-") as directory:
        root = Path(directory).resolve()
        database = root / "fresh.sqlite"
        config = root / "hearthd.yaml"
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        config.write_text(
            f"http_addr: 127.0.0.1:{port}\n"
            f"sqlite_path: {database}\n"
            "household_timezone: UTC\n"
            "adapters: []\n"
            "agent:\n"
            "  base_url: https://127.0.0.1:1\n"
            "  starter_questions: {enabled: false}\n"
        )
        lifecycle.run(
            "migration pristine schema",
            binary,
            config,
            "--create",
            stop=signal.SIGTERM,
        )
        if not database.is_file():
            raise AssertionError("fresh --create did not publish its database")
        with migration_rows.open_copy(database) as conn:
            return migration_rows.schema_snapshot(conn)


def _verify_success(binary, pristine, name, *, label, extra_sql=None,
                    mutate=None, inspect=None):
    with tempfile.TemporaryDirectory(prefix="hearth-migration-success-") as directory:
        root = Path(directory).resolve()
        source = root / "source.sqlite"
        target = root / "target.sqlite"
        migration_rows.write_source(
            source, name, extra_sql=extra_sql, mutate=mutate
        )
        initial = set(migration_rows.source_state(source))
        expected_initial = {source.name, source.name + "-wal"}
        if initial != expected_initial:
            raise AssertionError(
                f"{label}: source must be WAL-only without SHM, got {sorted(initial)}"
            )
        legacy = migration_rows.read_legacy(source, pristine["tables"])
        before = migration_rows.source_state(source)
        result = migrate(binary, source, target)
        if result.returncode != 0:
            raise AssertionError(
                f"{label}: migrate failed with status {result.returncode}: "
                f"{result.stderr.strip()}"
            )
        after = migration_rows.source_state(source)
        migration_rows.assert_unchanged(f"{label} source", before, after)
        if not target.is_file():
            raise AssertionError(f"{label}: migrate did not publish target")
        plan = migration_rows.assert_migrated_target(target, legacy, pristine)
        if inspect is not None:
            inspect(target)
        return plan


def _test_empty_store(binary, pristine):
    def inspect(target):
        with migration_rows.open_copy(target) as conn:
            count = conn.execute("SELECT count(*) FROM sqlite_sequence").fetchone()[0]
            if count != 0:
                raise AssertionError(f"empty migration left high-water rows: {count}")
    _verify_success(binary, pristine, None, label="empty", inspect=inspect)


def _test_devices_recovery(binary, pristine):
    plan = _verify_success(binary, pristine, "devices", label="devices")
    if len(plan.adapter_transitions) != 1 or plan.entity_seeds:
        raise AssertionError("devices recovery allowances changed")


def _test_functions_retained(binary, pristine):
    plan = _verify_success(binary, pristine, "functions", label="functions")
    if plan.adapter_transitions or plan.entity_seeds:
        raise AssertionError("functions has unexpected recovery writes")


def _test_sequences_history(binary, pristine):
    plan = _verify_success(binary, pristine, "sequences", label="sequences")
    if plan.adapter_transitions or plan.entity_seeds:
        raise AssertionError("sequences has unexpected recovery writes")


def _test_records_active_runtime(binary, pristine):
    plan = _verify_success(binary, pristine, "records", label="records")
    if len(plan.adapter_transitions) != 1 or plan.entity_seeds:
        raise AssertionError("records recovery allowances changed")


def _test_valid_unseeded(binary, pristine):
    def inspect(target):
        with migration_rows.open_copy(target) as conn:
            rows = conn.execute(
                "SELECT health_revision, health_status, health_reason_code "
                "FROM adapter_instances WHERE adapter_id='sim-functions'"
            ).fetchall()
            if rows != [(1, "unhealthy", "hearth.stopped")]:
                raise AssertionError(f"valid unseeded row changed: {rows!r}")
    _verify_success(
        binary,
        pristine,
        "functions",
        label="valid unseeded",
        extra_sql="DELETE FROM adapter_health_heads;",
        inspect=inspect,
    )


_PRESEED_ENTITY_HISTORY = """
INSERT INTO devices (id, kind, name, created_at, updated_at, name_override, area_id) VALUES
  ('dev_01a2b07e-61f9-7ed0-8d1f-1ea407db3c85', 'light', 'Office light',
   '2026-11-25T12:00:04.123456789Z', '2026-11-25T12:00:04.123456789Z', NULL, NULL);
INSERT INTO entities (id, device_id, name, type_id, support_json, created_at, updated_at, enabled, name_override, area_id) VALUES
  ('ent_01a2b07e-61f9-7ed4-bd55-865b9084ae60', 'dev_01a2b07e-61f9-7ed0-8d1f-1ea407db3c85',
   'Power', 'hearth.power/v1', '{"state":{},"operations":{"set":{}}}',
   '2026-11-25T12:00:04.123456789Z', '2026-11-25T12:00:04.123456789Z', 1, NULL, NULL);
INSERT INTO adapter_bindings (adapter_id, binding_key, device_id, external_device_id, created_at, updated_at) VALUES
  ('sim-functions', 'preseed-device', 'dev_01a2b07e-61f9-7ed0-8d1f-1ea407db3c85', NULL,
   '2026-11-25T12:00:04.123456789Z', '2026-11-25T12:00:04.123456789Z');
INSERT INTO adapter_entity_mappings (adapter_id, binding_key, entity_key, entity_id, external_entity_id, created_at, updated_at) VALUES
  ('sim-functions', 'preseed-device', 'power', 'ent_01a2b07e-61f9-7ed4-bd55-865b9084ae60',
   'sim-functions.power', '2026-11-25T12:00:04.123456789Z', '2026-11-25T12:00:04.123456789Z');
"""


def _test_valid_preseed_no_entity_history(binary, pristine):
    def inspect(target):
        with migration_rows.open_copy(target) as conn:
            rows = conn.execute(
                "SELECT receive_order, resource_kind, entity_id, status, reason_code, "
                "source, source_observed_at, source_health_revision "
                "FROM health_transitions WHERE receive_order > 3"
            ).fetchall()
            if len(rows) != 1:
                raise AssertionError(f"expected one Entity baseline seed: {rows!r}")
            order, kind, entity, status, reason, source, observed, revision = rows[0]
            if (kind, entity, status, reason, source, observed, revision) != (
                "entity", "ent_01a2b07e-61f9-7ed4-bd55-865b9084ae60",
                "unavailable", "hearth.stopped", "core", None, 3,
            ) or not isinstance(order, int):
                raise AssertionError(f"unexpected Entity baseline seed: {rows!r}")
    plan = _verify_success(
        binary,
        pristine,
        "functions",
        label="valid preseed/no Entity history",
        extra_sql=_PRESEED_ENTITY_HISTORY,
        inspect=inspect,
    )
    if len(plan.entity_seeds) != 1 or plan.adapter_transitions:
        raise AssertionError("preseed Entity seed allowances changed")


_PRESEED_ENTITY_TRANSITION = """
INSERT INTO health_transitions (receive_order, resource_kind, adapter_id, entity_id,
  runtime_id, status, source, reason_code, source_observed_at, observed_at,
  source_health_revision, source_health_update_id) VALUES
  (4, 'entity', 'sim-functions', 'ent_01a2b07e-61f9-7ed4-bd55-865b9084ae60',
   'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'available', 'entity_report',
   NULL, '2026-12-26T03:57:04.000000000Z', '2026-12-26T03:57:04.000000000Z',
   3, NULL);
"""


def _test_changed_pair_seed_with_history(binary, pristine):
    def inspect(target):
        with migration_rows.open_copy(target) as conn:
            rows = conn.execute(
                "SELECT receive_order, status, reason_code, source, source_health_revision "
                "FROM health_transitions WHERE resource_kind='entity' "
                "ORDER BY receive_order"
            ).fetchall()
            if rows != [
                (4, "available", None, "entity_report", 3),
                (5, "unavailable", "hearth.stopped", "core", 3),
            ]:
                raise AssertionError(f"unexpected changed-pair Entity seed: {rows!r}")
            marker = conn.execute(
                "SELECT legacy_receive_order FROM hearth_schema"
            ).fetchone()[0]
            if marker != 4:
                raise AssertionError(f"marker did not use legacy cutoff: {marker}")
    plan = _verify_success(
        binary,
        pristine,
        "functions",
        label="changed-pair Entity seed",
        extra_sql=_PRESEED_ENTITY_HISTORY + _PRESEED_ENTITY_TRANSITION,
        inspect=inspect,
    )
    if len(plan.entity_seeds) != 1 or plan.adapter_transitions:
        raise AssertionError("changed-pair seed allowances changed")


def _test_high_water(binary, pristine):
    def inspect(target):
        with migration_rows.open_copy(target) as conn:
            rows = dict(conn.execute("SELECT name, seq FROM sqlite_sequence"))
            marker = conn.execute(
                "SELECT legacy_receive_order FROM hearth_schema"
            ).fetchone()[0]
            if rows.get("health_transitions") != 51 or rows.get("agent_messages") != 40:
                raise AssertionError(f"high-water changed: {rows!r}")
            if marker != 1:
                raise AssertionError(f"marker used high-water instead of legacy order: {marker}")
    _verify_success(
        binary,
        pristine,
        "records",
        label="high water",
        extra_sql=(
            "UPDATE sqlite_sequence SET seq=50 WHERE name='health_transitions';"
            "UPDATE sqlite_sequence SET seq=40 WHERE name='agent_messages';"
        ),
        inspect=inspect,
    )


def _run(binary):
    binary = binary.resolve(strict=True)
    pristine = _pristine_schema(binary)
    tests = [
        ("empty store", lambda: _test_empty_store(binary, pristine)),
        ("devices recovery", lambda: _test_devices_recovery(binary, pristine)),
        ("functions retained", lambda: _test_functions_retained(binary, pristine)),
        ("sequences history", lambda: _test_sequences_history(binary, pristine)),
        ("records active runtime", lambda: _test_records_active_runtime(binary, pristine)),
        ("valid unseeded", lambda: _test_valid_unseeded(binary, pristine)),
        ("valid preseed/no Entity history",
         lambda: _test_valid_preseed_no_entity_history(binary, pristine)),
        ("changed-pair Entity seed",
         lambda: _test_changed_pair_seed_with_history(binary, pristine)),
        ("high water", lambda: _test_high_water(binary, pristine)),
    ]
    passed = []
    for name, test in tests:
        test()
        passed.append(name)
        print(f"ok migration: {name}")
    for name in migration_failures.run(binary, migrate):
        passed.append(f"reject {name}")
        print(f"ok migration rejection: {name}")
    print(f"{len(passed)} passed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    args = parser.parse_args()
    _run(args.binary)


if __name__ == "__main__":
    main()
