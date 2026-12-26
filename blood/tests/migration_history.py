"""Compare public history after v0.46 cutover on one stopped migrated database."""

import base64
import calendar
from contextlib import closing
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import signal
import socket
import sqlite3
import time
from urllib.parse import quote

import lifecycle


__all__ = ["check_history"]

FIXTURE = Path(__file__).with_name("migration")
ORACLE_PATH = FIXTURE / "devices.json"
TIME_KEYS = frozenset({
    "since", "observed_at", "source_observed_at", "evidence_at",
    "adapter_received_at", "source_updated_at", "requested_at", "deadline_at",
    "accepted_at", "completed_at", "emitted_at", "received_at", "recorded_at",
    "created_at", "updated_at", "claimed_at", "retired_at",
})
TIME_RE = re.compile(
    r"^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(?:\.(\d{1,9}))?Z$"
)
WATERMARK_TABLE = "automation_schedule_watermarks"
WATERMARK_TIME_RE = re.compile(
    r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.000000000Z$"
)
MINUTE_NS = 60_000_000_000
PRESERVED = {
    "labels": "id,name,name_key,kind,created_at,updated_at",
    "devices": "id,kind,name,created_at,updated_at,name_override,area_id",
    "entities": "id,device_id,name,type_id,support_json,created_at,updated_at,enabled,name_override,area_id",
    "adapter_bindings": "adapter_id,binding_key,device_id,external_device_id,created_at,updated_at",
    "adapter_entity_mappings": "adapter_id,binding_key,entity_key,entity_id,external_entity_id,created_at,updated_at",
    "commands": "id,entity_id,adapter_id,runtime_id,operation,parameters_json,correlation_id,status,requested_at,deadline_at,accepted_at,completed_at,outcome_observation_id,failure_code",
    "observations": "receive_order,observation_id,adapter_id,runtime_id,entity_id,disposition,rejection_code,state_value_json,adapter_received_at,source_updated_at,observed_at",
    "entity_states": "entity_id,observation_id,value_json,adapter_received_at,source_updated_at,observed_at,receive_order",
    "state_changes": "entity_id,field_path,observed_at,receive_order,value_json",
    "entity_events": "receive_order,event_id,adapter_id,runtime_id,entity_id,correlation_id,name,fingerprint,disposition,rejection_code,emitted_at,received_at,recorded_at",
    "health_transitions": "receive_order,resource_kind,adapter_id,entity_id,runtime_id,status,source,reason_code,source_observed_at,observed_at,source_health_revision,source_health_update_id",
}


def _time_ns(text):
    match = TIME_RE.fullmatch(text)
    if not match:
        raise AssertionError(f"invalid RFC3339 timestamp {text!r}")
    year, month, day, hour, minute, second, fraction = match.groups()
    seconds = calendar.timegm((
        int(year), int(month), int(day), int(hour), int(minute), int(second), 0, 0, 0,
    ))
    nanos = int((fraction or "").ljust(9, "0"))
    return seconds * 1_000_000_000 + nanos


def _normalize(value):
    if isinstance(value, dict):
        return {
            key: (_time_ns(item) if key in TIME_KEYS and isinstance(item, str)
                  else _normalize(item))
            for key, item in value.items()
        }
    if isinstance(value, list):
        return [_normalize(item) for item in value]
    return value


def _same(label, actual, expected):
    left = _normalize(actual)
    right = _normalize(expected)
    if left != right:
        raise AssertionError(f"{label}: expected {right!r}, got {left!r}")


def _b64_json(text):
    return json.loads(base64.b64decode(text).decode("utf-8"))


def _rows(db, sql, params=()):
    return [dict(row) for row in db.execute(sql, params)]


def _sorted_rows(rows):
    return sorted(
        (tuple(row) for row in rows),
        key=lambda row: tuple((type(item).__name__, repr(item)) for item in row),
    )


def _fixture_db():
    db = sqlite3.connect(":memory:")
    db.row_factory = sqlite3.Row
    try:
        db.executescript((FIXTURE / "goose36.sql").read_text(encoding="utf-8"))
        db.executescript((FIXTURE / "devices.sql").read_text(encoding="utf-8"))
    except BaseException:
        db.close()
        raise
    return db


def _db_snapshot(path):
    tables = {}
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        names = [row[0] for row in db.execute(
            "SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_stat%' ORDER BY name"
        )]
        for name in names:
            quoted = '"' + name.replace('"', '""') + '"'
            try:
                rows = db.execute(f"SELECT rowid, * FROM {quoted} ORDER BY rowid").fetchall()
            except sqlite3.OperationalError:
                rows = db.execute(f"SELECT * FROM {quoted}").fetchall()
            tables[name] = _sorted_rows(rows)
    return tables


def _minute_floor(ns):
    return ns - ns % MINUTE_NS


def _without_watermarks(snapshot):
    return {
        name: rows for name, rows in snapshot.items()
        if name != WATERMARK_TABLE
    }


def _watermark_ns(label, snapshot, expected_rows):
    if WATERMARK_TABLE not in snapshot:
        raise AssertionError(f"{label}: missing {WATERMARK_TABLE} table")
    rows = snapshot[WATERMARK_TABLE]
    if len(rows) != expected_rows:
        raise AssertionError(
            f"{label}: expected {expected_rows} {WATERMARK_TABLE} rows, got {rows!r}"
        )
    if expected_rows == 0:
        return None
    row = rows[0]
    if len(row) != 3:
        raise AssertionError(f"{label}: unexpected watermark row {row!r}")
    rowid, ident, text = row
    if not isinstance(rowid, int) or rowid < 1 or ident != "global":
        raise AssertionError(f"{label}: unexpected watermark row {row!r}")
    if not isinstance(text, str) or not WATERMARK_TIME_RE.fullmatch(text):
        raise AssertionError(f"{label}: invalid watermark timestamp {text!r}")
    value = _time_ns(text)
    if value % MINUTE_NS != 0:
        raise AssertionError(f"{label}: watermark is not a whole minute {text!r}")
    return value


def _check_first_boot(label, before, after, started_ns, finished_ns):
    if _without_watermarks(before) != _without_watermarks(after):
        raise AssertionError(f"{label} changed or replayed migrated history")
    _watermark_ns(label, before, 0)
    value = _watermark_ns(label, after, 1)
    low = _minute_floor(started_ns)
    high = _minute_floor(finished_ns)
    if not low <= value <= high:
        raise AssertionError(f"{label}: watermark {value} outside [{low}, {high}]")
    return value


def _check_second_boot(label, before, after, previous_ns, started_ns, finished_ns):
    if _without_watermarks(before) != _without_watermarks(after):
        raise AssertionError(f"{label} changed storage or replayed work")
    if _watermark_ns(label, before, 1) != previous_ns:
        raise AssertionError(f"{label}: previous watermark changed")
    value = _watermark_ns(label, after, 1)
    if value < previous_ns:
        raise AssertionError(f"{label}: watermark moved backwards")
    low = _minute_floor(started_ns)
    high = _minute_floor(finished_ns)
    if value == previous_ns:
        if low > previous_ns:
            raise AssertionError(
                f"{label}: watermark did not advance after minute rollover"
            )
    elif not low <= value <= high:
        raise AssertionError(f"{label}: watermark {value} outside [{low}, {high}]")
    return value


def _inspect_migrated(copy_path, legacy, oracle):
    boundary = oracle["boundary"]
    with closing(sqlite3.connect(copy_path.as_uri() + "?mode=ro", uri=True)) as db:
        db.row_factory = sqlite3.Row
        marker = _rows(db, "SELECT version, legacy_receive_order FROM hearth_schema")
        if marker != [{"version": 1, "legacy_receive_order": boundary}]:
            raise AssertionError(f"unexpected hearth_schema marker {marker!r}")
        for table, columns in PRESERVED.items():
            expected = legacy.execute(f"SELECT {columns} FROM {table}").fetchall()
            if table == "health_transitions":
                actual = db.execute(
                    f"SELECT {columns} FROM {table} WHERE receive_order <= ?", (boundary,),
                ).fetchall()
            else:
                actual = db.execute(f"SELECT {columns} FROM {table}").fetchall()
            if _sorted_rows(expected) != _sorted_rows(actual):
                raise AssertionError(f"{table}: legacy rows changed during migration")
        tail = _rows(db, """
            SELECT receive_order, resource_kind, adapter_id, entity_id, runtime_id,
                   status, source, reason_code, source_observed_at, observed_at
            FROM health_transitions WHERE receive_order > ? ORDER BY receive_order
        """, (boundary,))
        if len(tail) != 1:
            raise AssertionError(
                f"cutover must add one Adapter transition without a duplicate baseline, got {len(tail)} rows"
            )
        cutover = tail[0]
        if (cutover["resource_kind"] != "adapter"
                or cutover["adapter_id"] != oracle["adapter"]
                or cutover["entity_id"] is not None
                or cutover["runtime_id"] != oracle["runtime"]
                or cutover["status"] != "unhealthy"
                or cutover["source"] != "core"
                or cutover["reason_code"] != "hearth.core_restarted"
                or cutover["source_observed_at"] is not None
                or not isinstance(cutover["observed_at"], str)):
            raise AssertionError(f"unexpected post-cutover health transition {cutover!r}")
        _time_ns(cutover["observed_at"])
        return cutover


def _oracle_transition(row):
    item = {
        "status": row["Status"],
        "source": row["Source"],
        "observed_at": row["ObservedAt"],
    }
    if row["Reason"] is not None:
        item["reason"] = {"code": row["Reason"]["Code"]}
    if row["SourceObservedAt"] is not None:
        item["source_observed_at"] = row["SourceObservedAt"]
    return item


def _entity_overlay(cutover):
    status = {"unhealthy": "unavailable", "healthy": "unknown", "unknown": "unknown"}[
        cutover["status"]
    ]
    reason = ("hearth.awaiting_entity_report" if cutover["status"] == "healthy"
              else cutover["reason_code"])
    item = {"status": status, "source": "adapter_health", "observed_at": cutover["observed_at"]}
    if reason is not None:
        item["reason"] = {"code": reason}
    if cutover["source_observed_at"] is not None:
        item["source_observed_at"] = cutover["source_observed_at"]
    return item


def _adapter_overlay(cutover):
    item = {
        "status": cutover["status"],
        "source": cutover["source"],
        "observed_at": cutover["observed_at"],
    }
    if cutover["reason_code"] is not None:
        item["reason"] = {"code": cutover["reason_code"]}
    if cutover["source_observed_at"] is not None:
        item["source_observed_at"] = cutover["source_observed_at"]
    return item


def _pair(item):
    reason = item.get("reason")
    return (item["status"], reason["code"] if reason is not None else None)


def _effective(history, label):
    for older, newer in zip(history, history[1:]):
        if _pair(older) == _pair(newer):
            raise AssertionError(f"{label}: duplicate adjacent availability pair in oracle")
    return history


def _state_item(row):
    item = {
        "observation_id": row["ObservationID"],
        "disposition": row["Disposition"],
        "adapter_received_at": row["AdapterReceivedAt"],
        "observed_at": row["ObservedAt"],
    }
    if row["SourceUpdatedAt"] is not None:
        item["source_updated_at"] = row["SourceUpdatedAt"]
    if row["Disposition"] == "rejected":
        item["rejection_code"] = row["Rejection"]
    else:
        item["value"] = _b64_json(row["Value"])
    return item


def _expected_public(oracle, legacy, cutover):
    boundary = oracle["boundary"]
    adapter_id = oracle["adapter"]
    label_rows = _rows(
        legacy,
        "SELECT id, name, name_key, kind, created_at, updated_at FROM labels ORDER BY kind, name_key, id",
    )
    labels = [
        {key: row[key] for key in ("id", "name", "kind", "created_at", "updated_at")}
        for row in label_rows
    ]
    label_names = {row["id"]: row["name"] for row in label_rows}
    device_tags = {}
    for row in _rows(legacy, """
        SELECT t.device_id, l.id, l.name FROM device_tags t
        JOIN labels l ON l.id=t.label_id ORDER BY t.device_id, l.name_key, l.id
    """):
        device_tags.setdefault(row["device_id"], []).append({"id": row["id"], "name": row["name"]})
    devices = []
    for row in _rows(legacy, "SELECT id, kind, name, name_override, area_id FROM devices ORDER BY id"):
        area = (None if row["area_id"] is None
                else {"id": row["area_id"], "name": label_names[row["area_id"]]})
        devices.append({
            "adapter_name": row["name"],
            "name_override": row["name_override"],
            "id": row["id"],
            "kind": row["kind"],
            "name": row["name_override"] if row["name_override"] is not None else row["name"],
            "area": area,
            "tags": device_tags.get(row["id"], []),
        })
    device_entities = {}
    bound_entities = set()
    for binding in oracle["bindings"]:
        target = device_entities.setdefault(binding["DeviceID"], [])
        for entry in binding["Entities"]:
            entity_id = entry["EntityID"]
            if entity_id not in oracle["entities"]:
                raise AssertionError(f"binding references unknown oracle Entity {entity_id}")
            target.append(entity_id)
            bound_entities.add(entity_id)
    if bound_entities != set(oracle["entities"]):
        raise AssertionError("oracle bindings do not cover every Entity")
    for entity_ids in device_entities.values():
        entity_ids.sort()
    if set(device_entities) != {device["id"] for device in devices}:
        raise AssertionError("oracle bindings and legacy Devices disagree")

    runtime_rows = _rows(legacy, """
        SELECT runtime_id, software_name, software_version, claimed_at
        FROM adapter_runtimes WHERE runtime_id=?
    """, (oracle["runtime"],))
    if len(runtime_rows) != 1:
        raise AssertionError("oracle runtime missing from legacy fixture")
    runtime = runtime_rows[0]
    instances = _rows(legacy, """
        SELECT active_runtime_id, health_runtime_id FROM adapter_instances WHERE adapter_id=?
    """, (adapter_id,))
    if (len(instances) != 1 or instances[0]["active_runtime_id"] != oracle["runtime"]
            or instances[0]["health_runtime_id"] != oracle["runtime"]):
        raise AssertionError("oracle active runtime does not match legacy fixture")
    adapter = {
        "id": adapter_id,
        "health": {
            "status": "unhealthy",
            "source": "core",
            "since": cutover["observed_at"],
            "evidence_at": cutover["observed_at"],
            "reason": {"code": "hearth.core_restarted"},
            "runtime": {
                "id": runtime["runtime_id"],
                "status": "offline",
                "software_name": runtime["software_name"],
                "software_version": runtime["software_version"],
                "claimed_at": runtime["claimed_at"],
            },
        },
    }
    health_history = _effective(
        [_adapter_overlay(cutover)] + [_oracle_transition(row) for row in oracle["health"]],
        "Adapter history",
    )

    entity_overlay = _entity_overlay(cutover)
    expected_entities = {}
    for entity_id, entry in oracle["entities"].items():
        view = entry["view"]
        entity = view["Entity"]
        labels_view = view["Labels"]
        area = None
        if labels_view["Area"] is not None:
            label = labels_view["Area"]["Label"]
            area = {
                "id": label["ID"],
                "name": label["Name"],
                "source": labels_view["Area"]["Source"],
            }
        tags = [{"id": tag["ID"], "name": tag["Name"]} for tag in labels_view["Tags"]]
        availability_history = _effective(
            [entity_overlay] + [_oracle_transition(row) for row in entry["availability"]],
            f"{entity_id} availability",
        )
        final = availability_history[0]
        detail_availability = {
            "status": final["status"],
            "source": final["source"],
            "since": final["observed_at"],
            "evidence_at": cutover["observed_at"],
        }
        if "reason" in final:
            detail_availability["reason"] = final["reason"]
        if "source_observed_at" in final:
            detail_availability["source_observed_at"] = final["source_observed_at"]
        state_history = [_state_item(row) for row in entry["state"]]
        state_view = view["State"]
        if state_view is None:
            if state_history:
                raise AssertionError(f"{entity_id}: retained State rows without an anchor")
            state_anchor = None
            state_value = None
        else:
            matches = [row for row in entry["state"]
                       if row["ObservationID"] == state_view["ObservationID"]]
            if len(matches) != 1:
                raise AssertionError(f"{entity_id}: State anchor missing from retained history")
            if (matches[0]["AdapterReceivedAt"] != state_view["AdapterReceivedAt"]
                    or matches[0]["ObservedAt"] != state_view["ObservedAt"]
                    or matches[0]["SourceUpdatedAt"] != state_view["SourceUpdatedAt"]
                    or matches[0]["Value"] != state_view["Value"]):
                raise AssertionError(f"{entity_id}: State anchor disagrees with history")
            state_value = _b64_json(state_view["Value"])
            state_anchor = {
                "observation_id": state_view["ObservationID"],
                "adapter_received_at": state_view["AdapterReceivedAt"],
                "observed_at": state_view["ObservedAt"],
            }
            if state_view["SourceUpdatedAt"] is not None:
                state_anchor["source_updated_at"] = state_view["SourceUpdatedAt"]
            if (not state_history
                    or state_history[0]["observation_id"] != state_anchor["observation_id"]
                    or state_history[0].get("value") != state_value):
                raise AssertionError(f"{entity_id}: State anchor is not the newest State history")
        expected_entities[entity_id] = {
            "fields": {
                "id": entity["ID"],
                "device_id": entity["DeviceID"],
                "adapter_id": entity["AdapterID"],
                "name": (entity["NameOverride"] if entity["NameOverride"] is not None
                         else entity["AdapterName"]),
                "adapter_name": entity["AdapterName"],
                "name_override": entity["NameOverride"],
                "type": entity["TypeID"],
                "support": _b64_json(entity["Support"]),
                "enabled": entity["Enabled"],
                "area": area,
                "tags": tags,
            },
            "state_anchor": state_anchor,
            "state_value": state_value,
            "state_history": state_history,
            "availability": detail_availability,
            "availability_history": availability_history,
        }

    events = {entity_id: [] for entity_id in oracle["entities"]}
    event_rows = _rows(legacy, """
        SELECT receive_order, event_id, entity_id, name, disposition, rejection_code,
               emitted_at, received_at, recorded_at
        FROM entity_events ORDER BY receive_order
    """)
    for row in event_rows:
        entity_id = row["entity_id"]
        if entity_id not in events:
            raise AssertionError(f"legacy Event belongs to unknown Entity {entity_id}")
        item = {
            "event_id": row["event_id"],
            "entity_id": entity_id,
            "name": row["name"],
            "disposition": row["disposition"],
            "emitted_at": row["emitted_at"],
            "received_at": row["received_at"],
            "recorded_at": row["recorded_at"],
        }
        if row["rejection_code"] is not None:
            item["rejection_code"] = row["rejection_code"]
        events[entity_id].append(item)
        facts = _rows(legacy, """
            SELECT fact_id, family FROM device_facts_outbox WHERE source_id=?
        """, (row["event_id"],))
        if len(facts) != 1 or facts[0]["family"] != "entity-event":
            raise AssertionError(f"legacy Event {row['event_id']} has no retained fact link")
        if row["event_id"] == event_rows[-1]["event_id"] and oracle.get("event") is not None:
            expected_event = oracle["event"]
            if (expected_event["Outcome"] != row["disposition"]
                    or expected_event["Rejection"] != row["rejection_code"]
                    or expected_event["RecordedAt"] != row["recorded_at"]
                    or expected_event["PendingFactID"] != facts[0]["fact_id"]):
                raise AssertionError("legacy Event oracle disagrees with fixture SQL")
    for entity_id in events:
        events[entity_id].reverse()

    command = oracle["command"]
    expected_command = {
        "id": command["ID"],
        "entity_id": command["EntityID"],
        "operation": command["OperationName"],
        "parameters": _b64_json(command["Parameters"]),
        "status": command["Status"],
        "requested_at": command["RequestedAt"],
        "deadline_at": command["DeadlineAt"],
    }
    for key, name in (
        ("accepted_at", "AcceptedAt"), ("completed_at", "CompletedAt"),
        ("outcome_observation_id", "OutcomeObservationID"), ("failure_code", "FailureCode"),
    ):
        if command[name] is not None:
            expected_command[key] = command[name]
    entity_commands = {
        entity_id: ([expected_command] if entity_id == command["EntityID"] else [])
        for entity_id in oracle["entities"]
    }
    outcome = [row for row in oracle["entities"][command["EntityID"]]["state"]
               if row["ObservationID"] == command["OutcomeObservationID"]]
    if len(outcome) != 1 or outcome[0]["Disposition"] not in ("applied", "unchanged"):
        raise AssertionError("Command outcome Observation missing from legacy State history")

    return {
        "labels": labels,
        "devices": devices,
        "devices_by_id": {device["id"]: device for device in devices},
        "device_order": [device["id"] for device in devices],
        "device_entities": device_entities,
        "entity_order": sorted(oracle["entities"]),
        "entities": expected_entities,
        "events": events,
        "adapter": adapter,
        "health_history": health_history,
        "commands": [expected_command],
        "command": expected_command,
        "entity_commands": entity_commands,
        "boundary": boundary,
    }


def _paged(port, path, deadline, limit):
    separator = "&" if "?" in path else "?"
    base = f"{path}{separator}limit={limit}"
    items = []
    cursors = set()
    pages = 0
    cursor = None
    while True:
        url = base if cursor is None else f"{base}&cursor={quote(cursor, safe='')}"
        page = lifecycle.document(port, url, deadline)
        if not isinstance(page, dict) or "items" not in page or not isinstance(page["items"], list):
            raise AssertionError(f"{path}: invalid collection page {page!r}")
        if set(page) - {"items", "next_cursor"}:
            raise AssertionError(f"{path}: unexpected collection fields {sorted(page)!r}")
        rows = page["items"]
        if len(rows) > limit:
            raise AssertionError(f"{path}: page exceeds limit {limit}")
        if pages == 0 and not rows:
            if "next_cursor" in page:
                raise AssertionError(f"{path}: empty page has a cursor")
            break
        if not rows:
            raise AssertionError(f"{path}: empty non-first page")
        items.extend(rows)
        pages += 1
        if pages > 64:
            raise AssertionError(f"{path}: pagination did not terminate")
        if "next_cursor" not in page:
            break
        token = page["next_cursor"]
        if not isinstance(token, str) or not token or token in cursors:
            raise AssertionError(f"{path}: invalid or repeated cursor")
        cursors.add(token)
        cursor = token
    return items, pages


def _read_public(port, deadline, oracle):
    if lifecycle.document(port, "/healthz", deadline) != {"status": "ok"}:
        raise AssertionError("unexpected liveness")
    if lifecycle.document(port, "/readyz", deadline) != {"status": "ready"}:
        raise AssertionError("database not ready")
    labels = lifecycle.document(port, "/v1/labels", deadline)
    if set(labels) != {"items"} or not isinstance(labels["items"], list):
        raise AssertionError("labels: unexpected shape")
    entities, _ = _paged(port, "/v1/entities?units=canonical", deadline, 200)
    entity_details = {
        entity_id: lifecycle.document(port, f"/v1/entities/{entity_id}", deadline)
        for entity_id in oracle["entities"]
    }
    devices, _ = _paged(port, "/v1/devices", deadline, 200)
    device_details = {}
    for binding in oracle["bindings"]:
        device_id = binding["DeviceID"]
        if device_id not in device_details:
            device_details[device_id] = lifecycle.document(
                port, f"/v1/devices/{device_id}?units=canonical", deadline,
            )
    adapter_id = oracle["adapter"]
    adapter = lifecycle.document(port, f"/v1/adapters/{adapter_id}", deadline)
    adapters, _ = _paged(port, "/v1/adapters", deadline, 200)
    health_history, health_pages = _paged(
        port, f"/v1/adapters/{adapter_id}/health/history", deadline, oracle["pageSize"],
    )
    availability = {}
    availability_pages = {}
    state_history = {}
    events = {}
    entity_commands = {}
    for entity_id in oracle["entities"]:
        availability[entity_id], availability_pages[entity_id] = _paged(
            port, f"/v1/entities/{entity_id}/availability/history", deadline, oracle["pageSize"],
        )
        state_history[entity_id], _ = _paged(
            port, f"/v1/entities/{entity_id}/state/history?disposition=all", deadline, 200,
        )
        events[entity_id], _ = _paged(
            port, f"/v1/entities/{entity_id}/events", deadline, 200,
        )
        entity_commands[entity_id], _ = _paged(
            port, f"/v1/entities/{entity_id}/commands", deadline, 200,
        )
    commands, _ = _paged(port, "/v1/commands", deadline, 200)
    command_lookup = lifecycle.document(
        port, f"/v1/commands/{oracle['command']['ID']}", deadline,
    )
    return {
        "labels": labels["items"],
        "entities": entities,
        "entity_details": entity_details,
        "devices": devices,
        "device_details": device_details,
        "adapter": adapter,
        "adapters": adapters,
        "adapter_health": health_history,
        "adapter_health_pages": health_pages,
        "availability": availability,
        "availability_pages": availability_pages,
        "state_history": state_history,
        "events": events,
        "commands": commands,
        "command_lookup": command_lookup,
        "entity_commands": entity_commands,
    }


def _page_count(total, limit):
    return 0 if total == 0 else (total + limit - 1) // limit


def _verify_entity(label, item, expected, paired):
    base = {
        "adapter_name", "name_override", "id", "device_id", "adapter_id",
        "name", "type", "support", "enabled", "area", "tags", "state", "availability",
    }
    if not isinstance(item, dict):
        raise AssertionError(f"{label}: expected an Entity object")
    wanted_keys = base if paired else base | {"quantities"}
    if set(item) != wanted_keys:
        raise AssertionError(f"{label}: unexpected Entity fields {sorted(item)!r}")
    for key, value in expected["fields"].items():
        if key not in item:
            raise AssertionError(f"{label}: missing field {key}")
        _same(f"{label} {key}", item[key], value)
    anchor = expected["state_anchor"]
    state = item["state"]
    if anchor is None:
        if state is not None:
            raise AssertionError(f"{label}: unexpected State")
        return
    if not isinstance(state, dict):
        raise AssertionError(f"{label}: missing State object")
    for key in ("observation_id", "adapter_received_at", "observed_at"):
        if key not in state:
            raise AssertionError(f"{label}: missing State field {key}")
        _same(f"{label} state {key}", state[key], anchor[key])
    if "source_updated_at" in anchor:
        if "source_updated_at" not in state:
            raise AssertionError(f"{label}: missing source_updated_at")
        _same(f"{label} state source_updated_at", state["source_updated_at"],
              anchor["source_updated_at"])
    elif "source_updated_at" in state:
        raise AssertionError(f"{label}: unexpected source_updated_at")
    if paired:
        if set(state) != {
            "observation_id", "adapter_received_at", "observed_at",
            "source_updated_at", "canonical", "display",
        } - (set() if "source_updated_at" in anchor else {"source_updated_at"}):
            raise AssertionError(f"{label}: unexpected State fields {sorted(state)!r}")
        if "canonical" not in state or "display" not in state:
            raise AssertionError(f"{label}: paired State is incomplete")
    else:
        expected_keys = {
            "observation_id", "adapter_received_at", "observed_at", "value",
        } | ({"source_updated_at"} if "source_updated_at" in anchor else set())
        if set(state) != expected_keys:
            raise AssertionError(f"{label}: unexpected State fields {sorted(state)!r}")
        _same(f"{label} state value", state["value"], expected["state_value"])
    _same(f"{label} availability", item["availability"], expected["availability"])


def _verify_public(snapshot, expected, oracle):
    _same("labels", snapshot["labels"], expected["labels"])
    entity_items = snapshot["entities"]
    ids = [item.get("id") for item in entity_items if isinstance(item, dict)]
    if len(ids) != len(entity_items) or ids != expected["entity_order"]:
        raise AssertionError(f"unexpected Entity list order or IDs {ids!r}")
    entity_map = {item["id"]: item for item in entity_items}
    for entity_id in expected["entity_order"]:
        entity = expected["entities"][entity_id]
        _verify_entity(f"{entity_id} list", entity_map[entity_id], entity, False)
        _verify_entity(
            f"{entity_id} detail", snapshot["entity_details"][entity_id], entity, True,
        )
        _same(f"{entity_id} state history", snapshot["state_history"][entity_id],
              entity["state_history"])
        _same(f"{entity_id} availability history", snapshot["availability"][entity_id],
              entity["availability_history"])
        pages = _page_count(len(entity["availability_history"]), oracle["pageSize"])
        if snapshot["availability_pages"][entity_id] != pages:
            raise AssertionError(f"{entity_id}: unexpected availability page count")
        _same(f"{entity_id} events", snapshot["events"][entity_id], expected["events"][entity_id])
        _same(f"{entity_id} commands", snapshot["entity_commands"][entity_id],
              expected["entity_commands"][entity_id])

    _same("devices", snapshot["devices"], expected["devices"])
    if [device.get("id") for device in snapshot["devices"]] != expected["device_order"]:
        raise AssertionError("unexpected Device list order or IDs")
    for device_id in expected["device_order"]:
        detail = snapshot["device_details"][device_id]
        if not isinstance(detail, dict):
            raise AssertionError(f"device {device_id}: expected object")
        allowed = {
            "adapter_name", "name_override", "id", "kind", "name", "area", "tags", "entities",
        }
        if set(detail) - allowed - {"next_entity_cursor"}:
            raise AssertionError(f"device {device_id}: unexpected fields {sorted(detail)!r}")
        if "next_entity_cursor" in detail:
            raise AssertionError(f"device {device_id}: unexpected next_entity_cursor")
        device = expected["devices_by_id"][device_id]
        for key, value in device.items():
            if key not in detail:
                raise AssertionError(f"device {device_id}: missing {key}")
            _same(f"device {device_id} {key}", detail[key], value)
        child_ids = [item.get("id") for item in detail["entities"]]
        if child_ids != expected["device_entities"][device_id]:
            raise AssertionError(f"device {device_id}: unexpected Entity associations {child_ids!r}")
        for item in detail["entities"]:
            _verify_entity(
                f"device {device_id} entity {item['id']}",
                item, expected["entities"][item["id"]], False,
            )

    _same("adapter detail", snapshot["adapter"], expected["adapter"])
    _same("adapters list", snapshot["adapters"], [expected["adapter"]])
    _same("adapter health history", snapshot["adapter_health"], expected["health_history"])
    if snapshot["adapter_health_pages"] != _page_count(
        len(expected["health_history"]), oracle["pageSize"],
    ):
        raise AssertionError("adapter health history: unexpected page count")
    _same("commands", snapshot["commands"], expected["commands"])
    _same("command lookup", snapshot["command_lookup"], expected["command"])


def _loopback_port():
    with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def _write_config(path, port, database):
    path.write_text(
        f"http_addr: 127.0.0.1:{port}\n"
        f"sqlite_path: {database}\n"
        "household_timezone: UTC\n"
        "household_unit_system: metric\n"
        "adapters: []\n"
        "agent:\n"
        "  base_url: https://127.0.0.1:1\n"
        "  starter_questions: {enabled: false}\n",
        encoding="utf-8",
    )


def _boot(case, binary, config, copy, oracle):
    port = _loopback_port()
    _write_config(config, port, copy)
    snapshot, _ = lifecycle.run(
        case, binary, config, stop=signal.SIGTERM, port=port,
        simulator=lambda port, deadline: _read_public(port, deadline, oracle),
    )
    return snapshot


def _digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def check_history(binary, database, scratch):
    binary = Path(binary)
    database = Path(database)
    scratch = Path(scratch)
    for name, path in (("binary", binary), ("database", database), ("scratch", scratch)):
        if not path.is_absolute():
            raise AssertionError(f"{name} path must be absolute")
    if not binary.is_file() or not os.access(binary, os.X_OK):
        raise AssertionError("binary must be executable")
    if not database.is_file():
        raise AssertionError("database must be a regular file")
    for suffix in ("-wal", "-shm", "-journal"):
        if Path(str(database) + suffix).exists():
            raise AssertionError(f"stopped database has a {suffix} sidecar")
    if not scratch.is_dir() or any(scratch.iterdir()):
        raise AssertionError("scratch must be an empty private directory")
    original_stat = database.stat()
    original_digest = _digest(database)
    oracle = json.loads(ORACLE_PATH.read_text(encoding="utf-8"))
    for key in (
        "adapter", "runtime", "boundary", "pageSize", "entities", "health",
        "command", "event", "bindings", "at",
    ):
        if key not in oracle:
            raise AssertionError(f"missing oracle field {key}")
    copy = scratch / "hearthd.db"
    config = scratch / "hearthd.yaml"
    shutil.copyfile(database, copy)
    copy.chmod(0o600)
    with closing(_fixture_db()) as legacy:
        cutover = _inspect_migrated(copy, legacy, oracle)
        expected = _expected_public(oracle, legacy, cutover)
    before = _db_snapshot(copy)
    started_ns = time.time_ns()
    first = _boot("history first boot", binary, config, copy, oracle)
    finished_ns = time.time_ns()
    after_first = _db_snapshot(copy)
    _verify_public(first, expected, oracle)
    watermark = _check_first_boot(
        "first boot", before, after_first, started_ns, finished_ns,
    )
    started_ns = time.time_ns()
    second = _boot("history second boot", binary, config, copy, oracle)
    finished_ns = time.time_ns()
    after_second = _db_snapshot(copy)
    _verify_public(second, expected, oracle)
    if _normalize(second) != _normalize(first):
        raise AssertionError("second boot changed public history or replayed work")
    _check_second_boot(
        "second boot", after_first, after_second, watermark, started_ns, finished_ns,
    )
    final_stat = database.stat()
    if (final_stat.st_size != original_stat.st_size
            or final_stat.st_mtime_ns != original_stat.st_mtime_ns
            or _digest(database) != original_digest):
        raise AssertionError("source database was modified")
