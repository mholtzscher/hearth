"""Compare live migration checks against a retained comparison binary."""

import argparse
import os
from pathlib import Path
import sys
import tempfile

sys.dont_write_bytecode = True
TEST_DIR = Path(__file__).resolve().parent
if str(TEST_DIR) not in sys.path:
    sys.path.insert(0, str(TEST_DIR))

import migration
import migration_history
import migration_live
import migration_rows


__all__ = ["main"]

_CASES = (
    ("devices", "history", migration_history.check_history),
    ("functions", "functions", migration_live.check_functions),
    ("records", "records", migration_live.check_records),
)


def _executable(path, label):
    try:
        resolved = Path(path).resolve(strict=True)
    except OSError as error:
        raise SystemExit(f"{label}: {error}") from None
    if not resolved.is_file() or not os.access(resolved, os.X_OK):
        raise SystemExit(f"{label} must be an executable file: {resolved}")
    return resolved


def _prepare(ordinary, fixture, case):
    source = case / "source.sqlite"
    target = case / "target.sqlite"
    migration.seed(source, fixture)
    initial = set(migration_rows.source_state(source))
    expected = {source.name, source.name + "-wal"}
    if initial != expected:
        raise AssertionError(
            f"{fixture}: source must be WAL-only without SHM, got {sorted(initial)}"
        )
    before = migration_rows.source_state(source)
    result = migration.migrate(ordinary, source, target)
    if result.returncode != 0:
        raise AssertionError(
            f"{fixture}: migrate failed with status {result.returncode}: "
            f"{result.stderr.strip()}"
        )
    migration_rows.assert_unchanged(
        f"{fixture} source", before, migration_rows.source_state(source)
    )
    if not target.is_file():
        raise AssertionError(f"{fixture}: migrate did not publish target")
    for suffix in ("-wal", "-shm", "-journal"):
        if Path(str(target) + suffix).exists():
            raise AssertionError(f"{fixture}: migrated target has a {suffix} sidecar")
    return source, before, target


def _run(ordinary, comparison):
    passed = 0
    with tempfile.TemporaryDirectory(prefix="hearth-migration-compare-") as directory:
        root = Path(directory).resolve()
        for fixture, label, check in _CASES:
            case = root / fixture
            case.mkdir()
            source, source_before, target = _prepare(ordinary, fixture, case)
            target_before = migration_rows.source_state(target)
            scratch = case / "scratch"
            scratch.mkdir()
            check(comparison, target, scratch)
            migration_rows.assert_unchanged(
                f"{label} source", source_before, migration_rows.source_state(source)
            )
            migration_rows.assert_unchanged(
                f"{label} migrated target",
                target_before,
                migration_rows.source_state(target),
            )
            passed += 1
            print(f"ok migration comparison: {label} ({fixture})")
    print(f"{passed} passed")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ordinary_release", type=Path)
    parser.add_argument("comparison_binary", type=Path)
    args = parser.parse_args()
    ordinary = _executable(args.ordinary_release, "ordinary release")
    comparison = _executable(args.comparison_binary, "retained comparison binary")
    _run(ordinary, comparison)


if __name__ == "__main__":
    main()
