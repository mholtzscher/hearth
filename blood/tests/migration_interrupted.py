"""SIGKILL controlled migration cuts at each publication barrier and recover."""

import argparse
import json
import os
from pathlib import Path
import selectors
import signal
import socket
import stat
import subprocess
import tempfile
import time

import lifecycle
import migration
import migration_rows


BARRIERS = ("BEFORE_MARKER", "BEFORE_PUBLISH")
SCRATCH_PREFIX = ".hearth-offline-copy-"
REFUSAL = (
    "hearthd: cannot open database; check path and schema or use --create "
    "for a new database"
).encode("ascii")
_CASES = (
    ("BEFORE_MARKER", "sequences"),
    ("BEFORE_PUBLISH", "records"),
)


def controlled_env(root):
    """Return an ambient-free environment and cwd inside the private root."""
    root = Path(root)
    home = root / "home"
    tmp = root / "tmp"
    cwd = root / "cwd"
    for directory in (home, tmp, cwd):
        directory.mkdir(exist_ok=True)
    env = {
        "HOME": str(home),
        "TMPDIR": str(tmp),
        "PATH": "/usr/bin:/bin",
        "LC_ALL": "C",
        "TZ": "UTC",
    }
    return env, cwd


def target_entries(target):
    """List the target path and every sidecar sharing its exact name family."""
    target = Path(target)
    if not target.parent.is_dir():
        return []
    return sorted(
        entry.name for entry in target.parent.iterdir()
        if entry.name == target.name
        or entry.name.startswith(target.name + "-")
    )


def assert_target_absent(label, target):
    entries = target_entries(target)
    if entries:
        raise AssertionError(f"{label}: target or sidecars exist: {entries!r}")


def scratch_directories(target):
    """Return the private offline-copy scratch directories beside target."""
    target = Path(target)
    return sorted(
        entry for entry in target.parent.iterdir()
        if entry.is_dir() and not entry.is_symlink()
        and entry.name.startswith(SCRATCH_PREFIX)
    )


def tree_state(directory):
    """Capture modes and bytes of every entry in a private scratch tree."""
    directory = Path(directory)
    state = {}
    for path in sorted(directory.rglob("*")):
        relative = path.relative_to(directory).as_posix()
        if path.is_symlink():
            state[relative] = ("symlink", os.readlink(path))
        elif path.is_dir():
            state[relative] = (
                "dir", stat.S_IMODE(path.stat().st_mode)
            )
        elif path.is_file():
            state[relative] = (
                "file", stat.S_IMODE(path.stat().st_mode), path.read_bytes()
            )
        else:
            state[relative] = ("other",)
    return state


def payload_state(path):
    """Capture only the database file and WAL bytes, ignoring SHM sidecars."""
    path = Path(path)
    state = {}
    for candidate in (path, Path(str(path) + "-wal")):
        if candidate.is_file():
            state[candidate.name] = (
                stat.S_IMODE(candidate.stat().st_mode), candidate.read_bytes()
            )
    return state


def wait_for_barrier(child, barrier, timeout):
    """Wait through selectors for exactly one named barrier line."""
    if barrier not in BARRIERS:
        raise ValueError(f"unknown barrier {barrier!r}")
    expected = (barrier + "\n").encode("ascii")
    deadline = time.monotonic() + timeout
    data = bytearray()
    with selectors.DefaultSelector() as selector:
        selector.register(child.stdout, selectors.EVENT_READ)
        while b"\n" not in data:
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not selector.select(remaining):
                raise AssertionError(
                    f"cut did not reach {barrier} within {timeout}s"
                )
            chunk = os.read(child.stdout.fileno(), 256)
            if not chunk:
                status = child.poll()
                raise AssertionError(
                    f"cut exited before {barrier} with status {status}"
                )
            if len(data) + len(chunk) > 256:
                raise AssertionError(
                    f"cut wrote excessive output before {barrier}"
                )
            data.extend(chunk)
    if bytes(data) != expected:
        raise AssertionError(
            f"expected barrier line {barrier!r}, got {bytes(data)!r}"
        )


def _require_alive(child, barrier):
    status = child.poll()
    if status is not None:
        raise AssertionError(
            f"cut exited before SIGKILL at {barrier}: status {status}"
        )


def _release_barrier(child):
    try:
        child.stdin.write(b"1")
        child.stdin.flush()
    except (BrokenPipeError, OSError) as error:
        raise AssertionError(
            f"cut did not accept BEFORE_MARKER release: {error}"
        ) from None


def kill_at_barrier(binary, source, target, barrier, root, *,
                    timeout=lifecycle.WATCHDOG):
    """Run the same migrate CLI and SIGKILL only at the named barrier."""
    if barrier not in BARRIERS:
        raise ValueError(f"unknown barrier {barrier!r}")
    binary = str(Path(binary).resolve(strict=True))
    source = Path(source).absolute()
    target = Path(target).absolute()
    root = Path(root)
    env, cwd = controlled_env(root)
    stderr_path = root / f"{barrier.lower()}.stderr"
    deadline = time.monotonic() + timeout

    def remaining():
        left = deadline - time.monotonic()
        if left <= 0:
            raise AssertionError(
                f"cut barrier sequence exceeded {timeout}s at {barrier}"
            )
        return left

    status = None
    with stderr_path.open("wb") as error:
        child = subprocess.Popen(
            [binary, "migrate", "--from", str(source), "--to", str(target)],
            cwd=cwd,
            env=env,
            start_new_session=True,
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=error,
        )
        # Keep stdin open: EOF must never release a barrier.
        with child.stdin, child.stdout:
            try:
                if barrier == "BEFORE_PUBLISH":
                    wait_for_barrier(child, "BEFORE_MARKER", remaining())
                    _require_alive(child, "BEFORE_MARKER")
                    _release_barrier(child)
                    _require_alive(child, "before BEFORE_PUBLISH")
                wait_for_barrier(child, barrier, remaining())
                _require_alive(child, barrier)
                child.kill()
                status = child.wait(timeout=timeout)
                if status != -signal.SIGKILL:
                    raise AssertionError(
                        f"cut did not die from SIGKILL at {barrier}: "
                        f"status {status}"
                    )
                os.set_blocking(child.stdout.fileno(), False)
                if os.read(child.stdout.fileno(), 1):
                    raise AssertionError(
                        f"unexpected cut output after {barrier}"
                    )
            finally:
                if child.poll() is None:
                    child.kill()
                    child.wait(timeout=timeout)
    return status, stderr_path.read_text(encoding="utf-8", errors="replace")


def _legacy_boundary(source):
    with migration_rows.open_copy(source) as conn:
        row = conn.execute(
            "SELECT coalesce(max(receive_order), 0) FROM health_transitions"
        ).fetchone()
    if row is None or not isinstance(row[0], int) or row[0] < 0:
        raise AssertionError(f"unexpected legacy receive boundary {row!r}")
    return row[0]


def _read_state(path, label):
    with migration_rows.open_copy(path) as conn:
        integrity = conn.execute("PRAGMA integrity_check").fetchall()
        if integrity != [("ok",)]:
            raise AssertionError(
                f"{label}: integrity_check failed: {integrity!r}"
            )
        foreign = conn.execute("PRAGMA foreign_key_check").fetchall()
        if foreign:
            raise AssertionError(
                f"{label}: foreign_key_check failed: {foreign[:4]!r}"
            )
        tables = {
            row[0] for row in conn.execute(
                "SELECT name FROM sqlite_schema WHERE type='table'"
            )
        }
        if "hearth_schema" in tables:
            marker = conn.execute(
                "SELECT version, legacy_receive_order FROM hearth_schema"
            ).fetchall()
        else:
            marker = None
    return tables, marker


def _inspect_staging(staging, barrier, boundary):
    tables, marker = _read_state(staging, f"{barrier} staging")
    if barrier == "BEFORE_MARKER":
        if marker:
            raise AssertionError(
                f"pre-marker staging already has marker rows: {marker!r}"
            )
        if "observations" not in tables or "adapter_runtimes" not in tables:
            raise AssertionError("pre-marker staging lacks converted schema")
    elif barrier == "BEFORE_PUBLISH":
        if marker != [(1, boundary)]:
            raise AssertionError(
                f"committed staging marker {marker!r} != [(1, {boundary})]"
            )
        if "goose_db_version" in tables:
            raise AssertionError(
                "committed staging retained Goose version table"
            )
    else:
        raise ValueError(f"unknown barrier {barrier!r}")


def _assert_marked_target(target, boundary, label):
    tables, marker = _read_state(target, label)
    if marker != [(1, boundary)]:
        raise AssertionError(
            f"{label}: marker {marker!r} != [(1, {boundary})]"
        )
    if "goose_db_version" in tables:
        raise AssertionError(f"{label}: retained Goose version table")


def _boot_refused(ordinary, database, root, label):
    control = Path(root) / "control"
    control.mkdir(exist_ok=True)
    name = label.replace(" ", "-") + ".yaml"
    config = control / name
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    config.write_text(
        f"http_addr: 127.0.0.1:{port}\n"
        f"sqlite_path: {json.dumps(str(Path(database).absolute()))}\n"
        "household_timezone: UTC\n"
        "adapters: []\n"
        "agent:\n"
        "  base_url: https://127.0.0.1:1\n"
        "  starter_questions: {enabled: false}\n",
        encoding="utf-8",
    )
    # lifecycle.run supplies only its inert synthetic test key, so startup
    # reaches storage recognition instead of failing config validation.
    lifecycle.run(
        label,
        str(Path(ordinary).resolve(strict=True)),
        config,
        key=True,
        reason=REFUSAL,
    )


def _verify_cut(ordinary, cut, barrier, fixture):
    with tempfile.TemporaryDirectory(
        prefix=f"hearth-migration-cut-{barrier.lower()}-"
    ) as directory:
        root = Path(directory).resolve()
        source = root / "source.sqlite"
        target = root / "target.sqlite"
        migration.seed(source, fixture)
        initial = set(migration_rows.source_state(source))
        if initial != {source.name, source.name + "-wal"}:
            raise AssertionError(
                f"{barrier}: source must be WAL-only without SHM, "
                f"got {sorted(initial)}"
            )
        assert_target_absent(f"{barrier} initial", target)
        boundary = _legacy_boundary(source)
        source_before = migration_rows.source_state(source)
        source_payload = payload_state(source)

        status, stderr = kill_at_barrier(
            cut, source, target, barrier, root
        )
        if status != -signal.SIGKILL:
            raise AssertionError(
                f"{barrier}: cut status {status} was not SIGKILL: {stderr.strip()}"
            )
        migration_rows.assert_unchanged(
            f"{barrier} source after kill",
            source_before,
            migration_rows.source_state(source),
        )
        assert_target_absent(f"{barrier} target after kill", target)
        scratches = scratch_directories(target)
        if len(scratches) != 1:
            raise AssertionError(
                f"{barrier}: expected one interrupted scratch, "
                f"got {scratches!r}"
            )
        scratch = scratches[0]
        staging = scratch / "staging.db"
        legacy = scratch / "legacy.db"
        for path in (staging, legacy):
            if not path.is_file():
                raise AssertionError(
                    f"{barrier}: interrupted scratch lacks {path.name}"
                )
        tree_before = tree_state(scratch)
        _inspect_staging(staging, barrier, boundary)
        if tree_state(scratch) != tree_before:
            raise AssertionError(f"{barrier}: staging readback changed scratch")
        assert_target_absent(
            f"{barrier} target after staging readback", target
        )

        if barrier == "BEFORE_MARKER":
            staging_payload = payload_state(staging)
            _boot_refused(
                ordinary, staging, root, f"{barrier} pre-marker staging"
            )
            if payload_state(staging) != staging_payload:
                raise AssertionError(
                    f"{barrier}: staging boot refusal changed staging/WAL"
                )
            assert_target_absent(
                f"{barrier} target after staging boot refusal", target
            )

        _boot_refused(ordinary, source, root, f"{barrier} source")
        if payload_state(source) != source_payload:
            raise AssertionError(
                f"{barrier}: source boot refusal changed source/WAL"
            )
        legacy_before = migration_rows.source_state(legacy)
        _boot_refused(ordinary, legacy, root, f"{barrier} legacy backup")
        migration_rows.assert_unchanged(
            f"{barrier} legacy backup after boot refusal",
            legacy_before,
            migration_rows.source_state(legacy),
        )
        _boot_refused(ordinary, target, root, f"{barrier} missing target")
        assert_target_absent(f"{barrier} target after missing boot", target)
        if scratch_directories(target) != [scratch]:
            raise AssertionError(
                f"{barrier}: boot refusals changed interrupted scratch dirs"
            )
        tree_before_retry = tree_state(scratch)

        result = migration.migrate(ordinary, source, target)
        if result.returncode != 0:
            raise AssertionError(
                f"{barrier}: ordinary retry failed with status "
                f"{result.returncode}: {result.stderr.strip()}"
            )
        if payload_state(source) != source_payload:
            raise AssertionError(
                f"{barrier}: ordinary retry changed source/WAL"
            )
        if not target.is_file():
            raise AssertionError(
                f"{barrier}: ordinary retry did not publish target"
            )
        if scratch_directories(target) != [scratch]:
            raise AssertionError(
                f"{barrier}: ordinary retry left new scratch or reused old"
            )
        if tree_state(scratch) != tree_before_retry:
            raise AssertionError(
                f"{barrier}: ordinary retry modified interrupted scratch"
            )
        if target.stat().st_ino == staging.stat().st_ino:
            raise AssertionError(
                f"{barrier}: ordinary retry published from interrupted staging"
            )
        sidecars = [
            name for name in target_entries(target) if name != target.name
        ]
        if sidecars:
            raise AssertionError(
                f"{barrier}: published target has sidecars {sidecars!r}"
            )
        _assert_marked_target(target, boundary, f"{barrier} retried target")


def run(ordinary, cut):
    """Verify both cut barriers and return the passed case names."""
    ordinary = Path(ordinary).resolve(strict=True)
    cut = Path(cut).resolve(strict=True)
    passed = []
    for barrier, fixture in _CASES:
        _verify_cut(ordinary, cut, barrier, fixture)
        passed.append(barrier)
        print(f"ok migration cut: {barrier}")
    print(f"{len(passed)} passed")
    return passed


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("ordinary", type=Path)
    parser.add_argument("cut", type=Path)
    args = parser.parse_args()
    run(args.ordinary, args.cut)


if __name__ == "__main__":
    main()
