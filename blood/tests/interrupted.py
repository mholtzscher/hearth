"""Kill a blocked writer after Devices commit and check for replay on restart."""

import argparse
from contextlib import closing
import json
import os
from pathlib import Path
import re
import selectors
import signal
import socket
import sqlite3
import subprocess
import tempfile
import time

import lifecycle


UUID7 = r"[0-9a-f]{8}-[0-9a-f]{4}-7[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}"
BARRIER = re.compile(
    rf"COMMITTED (obs_{UUID7}) (ent_{UUID7}) (aut_{UUID7}) ([1-9][0-9]{{0,18}})\n"
)


def wait_for_commit(child):
    deadline = time.monotonic() + lifecycle.WATCHDOG
    data = bytearray()
    with selectors.DefaultSelector() as selector:
        selector.register(child.stdout, selectors.EVENT_READ)
        while b"\n" not in data:
            remaining = deadline - time.monotonic()
            if remaining <= 0 or not selector.select(remaining):
                raise AssertionError("writer did not reach the Devices commit barrier")
            chunk = os.read(child.stdout.fileno(), 256)
            if not chunk or len(data) + len(chunk) > 256:
                raise AssertionError("missing or oversized commit announcement")
            data.extend(chunk)
    match = BARRIER.fullmatch(data.decode("ascii"))
    if not match or int(match[4]) > 2**63 - 1:
        raise AssertionError("invalid commit announcement")
    return match[1], match[2], match[3], int(match[4])


def interrupt(binary, path):
    env = {"HOME": str(path.parent), "TMPDIR": str(path.parent)}
    child = subprocess.Popen(
        [binary, path], cwd=path.parent, env=env, start_new_session=True,
        stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
    )
    # Keep stdin open and silent through wait: EOF must never release the writer.
    with child.stdin, child.stdout:
        try:
            target = wait_for_commit(child)
            if child.poll() is not None:
                raise AssertionError("writer exited before SIGKILL")
            child.kill()
            if child.wait(timeout=lifecycle.WATCHDOG) != -signal.SIGKILL:
                raise AssertionError("writer did not die from SIGKILL")
            os.set_blocking(child.stdout.fileno(), False)
            if os.read(child.stdout.fileno(), 1):
                raise AssertionError("unexpected output after commit announcement")
            return target
        finally:
            if child.poll() is None:
                child.kill()
                child.wait(timeout=lifecycle.WATCHDOG)


def qualifying_destination(db, automation, entity):
    rows = db.execute("""
        SELECT a.id, r.definition_json FROM automations a
        JOIN automation_definition_revisions r
          ON r.automation_id=a.id AND r.revision=a.revision
    """).fetchall()
    if len(rows) != 1 or rows[0][0] != automation:
        raise AssertionError("expected exactly the announced Automation")
    definition = json.loads(rows[0][1])
    trigger, = definition["triggers"]
    step, = definition["steps"]
    if (definition["enabled"] is not True or trigger["kind"] != "observation"
            or trigger["entity_id"] != entity or trigger["dispositions"] != ["applied"]
            or trigger.get("previous_comparisons")
            or trigger["comparisons"] != [{"value_pointer": "", "operator": "gte", "operand": 4}]
            or step["kind"] != "notification"):
        raise AssertionError("the announced Observation must qualify for the Notification")
    return step["destination_id"]


def inspect(path, target, previous=None):
    observation, entity, automation, order = target
    # mode=ro (without immutable) sees committed pages still in the killed writer's WAL.
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute("""
            SELECT o.observation_id, o.receive_order, o.disposition, o.state_value_json, s.value_json
            FROM observations o LEFT JOIN entity_states s
              ON s.entity_id=o.entity_id AND s.observation_id=o.observation_id
             AND s.receive_order=o.receive_order
            WHERE o.entity_id=?
        """, (entity,)).fetchall()
        if (len(rows) != 1 or rows[0][:3] != (observation, order, "applied")
                or json.loads(rows[0][3]) != 4 or rows[0][4] is None or json.loads(rows[0][4]) != 4):
            raise AssertionError("expected one applied 4 and its matching State anchor")

        destination = qualifying_destination(db, automation, entity)
        route = db.execute("""
            SELECT d.runtime_id, i.active_runtime_id, i.health_status, r.ended_at, r.end_reason
            FROM notification_destinations d
            JOIN adapter_instances i ON i.adapter_id=d.adapter_id
            JOIN adapter_runtimes r ON r.runtime_id=d.runtime_id AND r.adapter_id=d.adapter_id
            WHERE d.id=?
        """, (destination,)).fetchone()
        if not route:
            raise AssertionError("missing destination registration")
        runtime, active, health, ended, reason = route
        if previous is None:
            if active != runtime or health == "unhealthy" or ended is not None:
                raise AssertionError("destination was unavailable at the cut")
        elif ((destination, runtime) != previous or active is not None or ended is None
              or reason != "hearth.core_restarted"):
            raise AssertionError("restart did not fence the original destination")

        for table in ("automation_history", "automation_step_executions", "automation_sequences",
                      "notification_attempts", "commands"):
            if db.execute(f"SELECT 1 FROM {table} LIMIT 1").fetchone() is not None:
                raise AssertionError(f"unexpected work in {table}")
        return destination, runtime


def interrupted(child, release, root):
    path = root / "household.db"
    target = interrupt(child, path)
    route = inspect(path, target)
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    config = root / "hearthd.yaml"
    config.write_text(
        f"http_addr: 127.0.0.1:{port}\n"
        f"sqlite_path: {json.dumps(str(path))}\n"
        "household_timezone: UTC\n"
        "adapters: []\n"
        "agent:\n"
        "  base_url: https://127.0.0.1:1\n"
        "  starter_questions: {enabled: false}\n"
    )
    lifecycle.run("restart after Devices commit", release, config, stop=signal.SIGTERM)
    lifecycle.check_database(path)
    inspect(path, target, route)
    print("Devices commit survived SIGKILL and restart without Automation replay")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("child", type=Path)
    parser.add_argument("release", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="hearth-interrupted-") as directory:
        interrupted(args.child.resolve(strict=True), args.release.resolve(strict=True), Path(directory).resolve())
