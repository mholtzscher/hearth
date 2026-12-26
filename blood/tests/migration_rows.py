"""Assemble v0.46.0 fixtures and independently derive the migrated target rows."""

from collections import Counter
from contextlib import contextmanager
import os
from pathlib import Path
import re
import shutil
import sqlite3
import stat
import tempfile

FIXTURES = ("devices", "functions", "sequences", "records")
FIXTURE_DIR = Path(__file__).resolve().parent / "migration"
_STORAGE_TIME = re.compile(
    r"\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{9}Z"
)
_DROPPED_TABLES = (
    "adapter_health_heads",
    "adapter_health_outbox",
    "automation_fact_receipts",
    "device_adapter_health_projection",
    "device_facts_outbox",
    "entity_availability_effective",
    "goose_db_version",
)


def _norm_value(value):
    if isinstance(value, (memoryview, bytearray)):
        return bytes(value)
    return value


def _text(value):
    return ("text", value)


def _integer(value):
    return ("integer", value)


def _null():
    return ("null", None)


def _value(row, column):
    return row[column][1]


def _row_dict(columns, typed_row):
    return dict(zip(columns, typed_row))


def _table_columns(conn, table):
    return [row[1] for row in conn.execute(f'PRAGMA table_info("{table}")')]


def _read_typed(conn, table, columns=None):
    if columns is None:
        columns = _table_columns(conn, table)
    columns = list(columns)
    select = []
    for column in columns:
        quoted = '"' + column.replace('"', '""') + '"'
        select.append(f"typeof({quoted})")
        select.append(quoted)
    rows = []
    for raw in conn.execute(f'SELECT {", ".join(select)} FROM "{table}"'):
        rows.append(tuple(
            (raw[index], _norm_value(raw[index + 1]))
            for index in range(0, len(raw), 2)
        ))
    return columns, rows


def source_state(path):
    """Capture bytes, modes and every existing sidecar of one path family."""
    path = Path(path)
    if not path.parent.is_dir():
        return {}
    state = {}
    for candidate in sorted(path.parent.iterdir()):
        if candidate.name != path.name and not candidate.name.startswith(path.name + "-"):
            continue
        if not candidate.is_file() and not candidate.is_symlink():
            continue
        if candidate.is_symlink() and candidate.is_dir():
            continue
        state[candidate.name] = (
            stat.S_IMODE(candidate.stat().st_mode),
            candidate.read_bytes(),
        )
    return state


def assert_unchanged(label, before, after):
    if before == after:
        return
    before_names = set(before)
    after_names = set(after)
    changed = sorted(
        name for name in before_names & after_names
        if before[name] != after[name]
    )
    raise AssertionError(
        f"{label} changed: created={sorted(after_names - before_names)} "
        f"deleted={sorted(before_names - after_names)} changed={changed}"
    )


@contextmanager
def open_copy(path):
    """Read a stop-state database through a private copy without touching it."""
    path = Path(path)
    with tempfile.TemporaryDirectory(prefix="hearth-migration-read-") as directory:
        copy = Path(directory) / "copy.sqlite"
        shutil.copyfile(path, copy)
        for suffix in ("-wal", "-journal"):
            sidecar = Path(str(path) + suffix)
            if sidecar.exists():
                shutil.copyfile(sidecar, Path(str(copy) + suffix))
        connection = sqlite3.connect(copy)
        connection.execute("PRAGMA query_only=ON")
        try:
            yield connection
        finally:
            connection.close()


def write_source(source, name, extra_sql=None, mutate=None):
    """Create a stopped v0.46.0 source with committed data only in its WAL."""
    if name not in (None, *FIXTURES):
        raise ValueError(f"unknown migration fixture {name!r}")
    source = Path(source)
    if source_state(source):
        raise FileExistsError(f"source path already exists: {source}")
    source.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix="hearth-migration-source-") as directory:
        work = Path(directory) / "work.sqlite"
        connection = sqlite3.connect(work)
        try:
            connection.execute("PRAGMA journal_mode=WAL")
            connection.execute("PRAGMA wal_autocheckpoint=0")
            connection.executescript((FIXTURE_DIR / "goose36.sql").read_text())
            if name is not None:
                connection.executescript((FIXTURE_DIR / f"{name}.sql").read_text())
            if extra_sql is not None:
                connection.executescript(extra_sql)
            connection.commit()
            if mutate is not None:
                mutate(connection)
                connection.commit()
            wal = Path(str(work) + "-wal")
            if not work.exists() or not wal.exists():
                raise AssertionError("fixture did not write a WAL source")
            shutil.copyfile(work, source)
            shutil.copyfile(wal, Path(str(source) + "-wal"))
        finally:
            connection.close()
    mode = stat.S_IRUSR | stat.S_IRGRP | stat.S_IROTH
    os.chmod(source, mode)
    os.chmod(Path(str(source) + "-wal"), mode)
    return source


def _sql_tokens(sql):
    """Canonical SQL tokens: ignore whitespace, comments and identifier quoting."""
    if sql is None:
        return None
    tokens = []
    index = 0
    size = len(sql)
    while index < size:
        char = sql[index]
        if char.isspace():
            index += 1
            continue
        if sql.startswith("--", index):
            end = sql.find("\n", index)
            index = size if end < 0 else end + 1
            continue
        if sql.startswith("/*", index):
            end = sql.find("*/", index + 2)
            index = size if end < 0 else end + 2
            continue
        if char == "'":
            end = index + 1
            while end < size:
                if sql[end] == "'":
                    if end + 1 < size and sql[end + 1] == "'":
                        end += 2
                        continue
                    end += 1
                    break
                end += 1
            tokens.append(("s", sql[index:end]))
            index = end
            continue
        if char in ('"', "`"):
            quote = char
            end = index + 1
            value = []
            while end < size:
                if sql[end] == quote:
                    if end + 1 < size and sql[end + 1] == quote:
                        value.append(quote)
                        end += 2
                        continue
                    end += 1
                    break
                value.append(sql[end])
                end += 1
            tokens.append(("w", "".join(value).lower()))
            index = end
            continue
        if char == "[":
            end = sql.find("]", index + 1)
            value = sql[index + 1:] if end < 0 else sql[index + 1:end]
            tokens.append(("w", value.lower()))
            index = size if end < 0 else end + 1
            continue
        if char.isalnum() or char == "_":
            end = index + 1
            while end < size and (sql[end].isalnum() or sql[end] == "_"):
                end += 1
            tokens.append(("w", sql[index:end].lower()))
            index = end
            continue
        tokens.append(("p", char))
        index += 1
    while tokens and tokens[-1] == ("p", ";"):
        tokens.pop()
    return tuple(tokens)


def schema_objects(conn):
    objects = {}
    for kind, name, table, sql in conn.execute(
        "SELECT type, name, tbl_name, sql FROM sqlite_master"
    ):
        objects[(kind, name)] = (table, _sql_tokens(sql))
    return objects


def schema_snapshot(conn):
    objects = schema_objects(conn)
    tables = {}
    auto_tables = set()
    for kind, name in sorted(objects):
        if kind != "table" or name.startswith("sqlite_"):
            continue
        columns = _table_columns(conn, name)
        tables[name] = columns
        sql = conn.execute(
            "SELECT sql FROM sqlite_master WHERE type='table' AND name=?", (name,)
        ).fetchone()[0]
        if any(token == ("w", "autoincrement") for token in _sql_tokens(sql)):
            auto_tables.add(name)
    return {"objects": objects, "tables": tables, "auto_tables": auto_tables}


class _Legacy:
    pass


def read_legacy(source, fresh_tables):
    legacy = _Legacy()
    legacy.columns = {}
    legacy.rows = {}
    with open_copy(source) as conn:
        for table in fresh_tables:
            if table == "hearth_schema" or table.startswith("sqlite_"):
                continue
            columns = _table_columns(conn, table)
            legacy.columns[table] = columns
            _, typed = _read_typed(conn, table, columns)
            legacy.rows[table] = [
                _row_dict(columns, row) for row in typed
            ]
        sequence = {}
        has_sequence = conn.execute(
            "SELECT 1 FROM sqlite_master WHERE type='table' AND name='sqlite_sequence'"
        ).fetchone()
        if has_sequence:
            for name, seq in conn.execute("SELECT name, seq FROM sqlite_sequence"):
                if not isinstance(name, str) or not isinstance(seq, int):
                    raise AssertionError("fixture sqlite_sequence has invalid storage types")
                sequence[name] = seq
        legacy.sequence = sequence
        heads_columns = _table_columns(conn, "adapter_health_heads")
        _, head_rows = _read_typed(conn, "adapter_health_heads", heads_columns)
        legacy.heads = {}
        for typed in head_rows:
            row = _row_dict(heads_columns, typed)
            adapter_id = _value(row, "adapter_id")
            revision = _value(row, "revision")
            if not isinstance(adapter_id, str) or not isinstance(revision, int):
                raise AssertionError("fixture health head has invalid storage types")
            legacy.heads[adapter_id] = {
                "revision": revision,
                "snapshot": _value(row, "snapshot_json"),
            }
        orders = [
            _value(row, "receive_order")
            for row in legacy.rows["health_transitions"]
        ]
        legacy.boundary = max(orders) if orders else 0
    return legacy


class _Plan:
    pass


def _entity_pair_from_adapter_status(status, reason):
    if status == "unhealthy":
        return ("unavailable", reason)
    if status == "unknown":
        return ("unknown", reason)
    return ("unknown", "hearth.awaiting_entity_report")


def _prepare_plan(legacy, pristine):
    plan = _Plan()
    plan.boundary = legacy.boundary
    plan.revisions = {}
    plan.recovered = {}
    plan.ended_runtimes = set()
    plan.adapter_transitions = []

    instances = sorted(
        legacy.rows["adapter_instances"],
        key=lambda row: _value(row, "adapter_id"),
    )
    runtime_by_id = {
        _value(row, "runtime_id"): row
        for row in legacy.rows["adapter_runtimes"]
    }
    for runtime_id, row in runtime_by_id.items():
        if _value(row, "ended_at") is None:
            plan.ended_runtimes.add(runtime_id)

    states = {}
    for row in instances:
        adapter_id = _value(row, "adapter_id")
        head = legacy.heads.get(adapter_id)
        revision = head["revision"] if head is not None else 1
        plan.revisions[adapter_id] = revision
        active = _value(row, "active_runtime_id")
        runtime = runtime_by_id.get(active) if active is not None else None
        recovered = runtime is not None and _value(runtime, "ended_at") is None
        state = {
            "health_status": _value(row, "health_status"),
            "health_reason_code": _value(row, "health_reason_code"),
            "active_runtime_id": active,
            "health_runtime_id": _value(row, "health_runtime_id"),
            "health_revision": revision,
        }
        if recovered:
            old_status = state["health_status"]
            old_reason = state["health_reason_code"]
            change = old_status == "unknown" or old_reason != "hearth.core_restarted"
            new_revision = revision + (1 if change else 0)
            preserve_since = old_status != "unknown" and old_reason == "hearth.core_restarted"
            plan.recovered[adapter_id] = {
                "revision": new_revision,
                "preserve_since": preserve_since,
                "runtime_id": state["health_runtime_id"],
                "transition": change,
            }
            state.update(
                health_status="unhealthy",
                health_reason_code="hearth.core_restarted",
                active_runtime_id=None,
                health_revision=new_revision,
            )
            if change:
                plan.adapter_transitions.append({
                    "adapter_id": adapter_id,
                    "runtime_id": state["health_runtime_id"],
                    "revision": new_revision,
                })
        states[adapter_id] = state

    currents = {
        _value(row, "entity_id"): row
        for row in legacy.rows["entity_availability_current"]
    }
    entity_history = {}
    for row in legacy.rows["health_transitions"]:
        if _value(row, "resource_kind") != "entity":
            continue
        entity_id = _value(row, "entity_id")
        order = _value(row, "receive_order")
        pair = (_value(row, "status"), _value(row, "reason_code"))
        previous = entity_history.get(entity_id)
        if previous is None or order > previous[0]:
            entity_history[entity_id] = (order, pair)

    transitions_by_adapter = {
        item["adapter_id"]: item for item in plan.adapter_transitions
    }
    plan.entity_seeds = []
    mappings = sorted(
        legacy.rows["adapter_entity_mappings"],
        key=lambda row: _value(row, "entity_id"),
    )
    for row in mappings:
        adapter_id = _value(row, "adapter_id")
        entity_id = _value(row, "entity_id")
        state = states[adapter_id]
        status = state["health_status"]
        reason = state["health_reason_code"]
        if status == "healthy":
            current = currents.get(entity_id)
            active = state["active_runtime_id"]
            health_runtime = state["health_runtime_id"]
            if (
                current is not None
                and _value(current, "adapter_id") == adapter_id
                and active is not None
                and active == health_runtime
                and _value(current, "runtime_id") == active
                and _value(current, "health_revision") == state["health_revision"]
            ):
                final_pair = (
                    _value(current, "status"),
                    _value(current, "reason_code"),
                )
            else:
                final_pair = ("unknown", "hearth.awaiting_entity_report")
        else:
            final_pair = _entity_pair_from_adapter_status(status, reason)

        if adapter_id in transitions_by_adapter:
            latest_pair = _entity_pair_from_adapter_status(
                "unhealthy", "hearth.core_restarted"
            )
        else:
            previous = entity_history.get(entity_id)
            latest_pair = previous[1] if previous is not None else None
        if latest_pair != final_pair:
            plan.entity_seeds.append({
                "adapter_id": adapter_id,
                "entity_id": entity_id,
                "runtime_id": state["health_runtime_id"],
                "status": final_pair[0],
                "reason_code": final_pair[1],
                "revision": state["health_revision"],
            })

    auto_tables = pristine["auto_tables"]
    health_sequence = legacy.sequence.get("health_transitions")
    existing_max = max(
        [_value(row, "receive_order") for row in legacy.rows["health_transitions"]]
        or [0]
    )
    high = max(health_sequence if health_sequence is not None else 0, existing_max)
    next_order = high + 1
    for item in plan.adapter_transitions:
        item["receive_order"] = next_order
        next_order += 1
    for item in plan.entity_seeds:
        item["receive_order"] = next_order
        next_order += 1
    new_count = len(plan.adapter_transitions) + len(plan.entity_seeds)
    plan.expected_sequence = {}
    for name in sorted(auto_tables):
        if name == "health_transitions":
            if new_count:
                plan.expected_sequence[name] = high + new_count
            elif name in legacy.sequence:
                plan.expected_sequence[name] = legacy.sequence[name]
        elif name in legacy.sequence:
            plan.expected_sequence[name] = legacy.sequence[name]
    return plan


def _typed_row(columns, row):
    return tuple(row[column] for column in columns)


def _copy_row(row, columns):
    return {column: row[column] for column in columns}


def _expected_rows(legacy, pristine, plan, at_recovery, at_seed):
    tables = pristine["tables"]
    expected = {}
    for table, columns in tables.items():
        if table == "hearth_schema":
            continue
        if table == "adapter_instances":
            rows = []
            for source_row in legacy.rows[table]:
                adapter_id = _value(source_row, "adapter_id")
                row = _copy_row(source_row, legacy.columns[table])
                row["health_revision"] = _integer(plan.revisions[adapter_id])
                recovered = plan.recovered.get(adapter_id)
                if recovered is not None:
                    old_since = source_row["health_since"]
                    row.update(
                        active_runtime_id=_null(),
                        health_status=_text("unhealthy"),
                        health_reason_code=_text("hearth.core_restarted"),
                        health_source=_text("core"),
                        health_source_observed_at=_null(),
                        health_evidence_at=_text(at_recovery),
                        health_since=(
                            old_since if recovered["preserve_since"]
                            else _text(at_recovery)
                        ),
                        health_revision=_integer(recovered["revision"]),
                    )
                rows.append(_typed_row(columns, row))
            expected[table] = Counter(rows)
        elif table == "adapter_runtimes":
            rows = []
            for source_row in legacy.rows[table]:
                runtime_id = _value(source_row, "runtime_id")
                row = _copy_row(source_row, columns)
                if runtime_id in plan.ended_runtimes:
                    row["ended_at"] = _text(at_recovery)
                    row["end_reason"] = _text("hearth.core_restarted")
                rows.append(_typed_row(columns, row))
            expected[table] = Counter(rows)
        elif table == "health_transitions":
            rows = [
                _typed_row(columns, _copy_row(source_row, legacy.columns[table]))
                for source_row in legacy.rows[table]
            ]
            for item in plan.adapter_transitions:
                row = {
                    "receive_order": _integer(item["receive_order"]),
                    "resource_kind": _text("adapter"),
                    "adapter_id": _text(item["adapter_id"]),
                    "entity_id": _null(),
                    "runtime_id": (
                        _null() if item["runtime_id"] is None
                        else _text(item["runtime_id"])
                    ),
                    "status": _text("unhealthy"),
                    "source": _text("core"),
                    "reason_code": _text("hearth.core_restarted"),
                    "source_observed_at": _null(),
                    "observed_at": _text(at_recovery),
                    "source_health_revision": _integer(item["revision"]),
                    "source_health_update_id": _null(),
                }
                rows.append(_typed_row(columns, row))
            for item in plan.entity_seeds:
                row = {
                    "receive_order": _integer(item["receive_order"]),
                    "resource_kind": _text("entity"),
                    "adapter_id": _text(item["adapter_id"]),
                    "entity_id": _text(item["entity_id"]),
                    "runtime_id": (
                        _null() if item["runtime_id"] is None
                        else _text(item["runtime_id"])
                    ),
                    "status": _text(item["status"]),
                    "source": _text("core"),
                    "reason_code": (
                        _null() if item["reason_code"] is None
                        else _text(item["reason_code"])
                    ),
                    "source_observed_at": _null(),
                    "observed_at": _text(at_seed),
                    "source_health_revision": _integer(item["revision"]),
                    "source_health_update_id": _null(),
                }
                rows.append(_typed_row(columns, row))
            expected[table] = Counter(rows)
        else:
            rows = [
                _typed_row(columns, _copy_row(source_row, legacy.columns[table]))
                for source_row in legacy.rows[table]
            ]
            expected[table] = Counter(rows)
    return expected


def _describe_counter_diff(actual, expected):
    missing = expected - actual
    extra = actual - expected
    def preview(counter):
        items = list(counter.items())[:2]
        return items
    return f"missing={preview(missing)} extra={preview(extra)}"


def assert_migrated_target(target, legacy, pristine):
    plan = _prepare_plan(legacy, pristine)
    with open_copy(target) as conn:
        actual_objects = schema_objects(conn)
        expected_objects = pristine["objects"]
        if actual_objects != expected_objects:
            missing = sorted(set(expected_objects) - set(actual_objects))
            extra = sorted(set(actual_objects) - set(expected_objects))
            changed = sorted(
                key for key in set(actual_objects) & set(expected_objects)
                if actual_objects[key] != expected_objects[key]
            )
            raise AssertionError(
                f"schema differs from fresh --create: missing={missing} "
                f"extra={extra} changed={changed}"
            )

        integrity = conn.execute("PRAGMA integrity_check").fetchall()
        if integrity != [("ok",)]:
            raise AssertionError(f"target integrity_check failed: {integrity!r}")
        foreign_keys = conn.execute("PRAGMA foreign_key_check").fetchall()
        if foreign_keys:
            raise AssertionError(
                f"target foreign_key_check failed: {foreign_keys[:4]!r}"
            )

        for dropped in _DROPPED_TABLES:
            if ("table", dropped) in actual_objects:
                raise AssertionError(f"target retained dropped table {dropped}")
        if ("index", "adapter_runtimes_lease_expiry_idx") in actual_objects:
            raise AssertionError("target retained lease index")
        runtime_columns = _table_columns(conn, "adapter_runtimes")
        for column in ("last_heartbeat_at", "lease_expires_at"):
            if column in runtime_columns:
                raise AssertionError(f"target retained lease column {column}")

        marker_columns, marker_rows = _read_typed(
            conn, "hearth_schema", pristine["tables"]["hearth_schema"]
        )
        expected_marker = Counter([
            _typed_row(marker_columns, {
                "version": _integer(1),
                "legacy_receive_order": _integer(legacy.boundary),
            })
        ])
        actual_marker = Counter(marker_rows)
        if actual_marker != expected_marker:
            raise AssertionError(
                f"schema marker mismatch: actual={list(actual_marker)} "
                f"expected={list(expected_marker)}"
            )

        ht_columns, ht_rows = _read_typed(
            conn, "health_transitions", pristine["tables"]["health_transitions"]
        )
        ht_dicts = [_row_dict(ht_columns, row) for row in ht_rows]
        new_rows = [
            row for row in ht_dicts
            if _value(row, "receive_order") > legacy.boundary
        ]
        new_adapter = sorted(
            (row for row in new_rows
             if _value(row, "resource_kind") == "adapter"),
            key=lambda row: _value(row, "receive_order"),
        )
        new_entity = sorted(
            (row for row in new_rows
             if _value(row, "resource_kind") == "entity"),
            key=lambda row: _value(row, "receive_order"),
        )
        if len(new_adapter) != len(plan.adapter_transitions):
            raise AssertionError(
                f"expected {len(plan.adapter_transitions)} recovery Adapter "
                f"transitions, found {len(new_adapter)}"
            )
        if len(new_entity) != len(plan.entity_seeds):
            raise AssertionError(
                f"expected {len(plan.entity_seeds)} Entity baseline "
                f"transitions, found {len(new_entity)}"
            )
        at_recovery = (
            _value(new_adapter[0], "observed_at") if new_adapter else None
        )
        at_seed = _value(new_entity[0], "observed_at") if new_entity else None
        if plan.ended_runtimes and at_recovery is None:
            raise AssertionError("missing recovery timestamp")
        if plan.entity_seeds and at_seed is None:
            raise AssertionError("missing Entity baseline timestamp")
        for label, value in (("recovery", at_recovery), ("Entity baseline", at_seed)):
            if value is not None and (
                not isinstance(value, str) or not _STORAGE_TIME.fullmatch(value)
            ):
                raise AssertionError(f"{label} timestamp is not canonical UTC: {value!r}")

        expected = _expected_rows(legacy, pristine, plan, at_recovery, at_seed)
        for table, columns in pristine["tables"].items():
            if table == "hearth_schema":
                continue
            _, target_rows = _read_typed(conn, table, columns)
            actual = Counter(target_rows)
            if actual != expected[table]:
                raise AssertionError(
                    f"table {table} differs from exact migrated rows: "
                    + _describe_counter_diff(actual, expected[table])
                )

        _, sequence_rows = _read_typed(conn, "sqlite_sequence", ["name", "seq"])
        actual_sequence = Counter(sequence_rows)
        expected_sequence = Counter(
            ((_text(name), _integer(seq)) for name, seq in plan.expected_sequence.items())
        )
        if actual_sequence != expected_sequence:
            raise AssertionError(
                "sqlite_sequence mismatch: "
                + _describe_counter_diff(actual_sequence, expected_sequence)
            )
    return plan
