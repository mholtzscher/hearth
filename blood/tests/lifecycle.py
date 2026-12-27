"""Smoke-test hearthd startup, storage ownership and signal handling."""

import argparse
from contextlib import ExitStack, closing, contextmanager
import http.client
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

import automation_journey
import readiness


KEY = "synthetic-lifecycle-key"
NATS = "nats://127.0.0.1:1/lifecycle"
READY = b"hearthd: ready\n"
WATCHDOG = 10

TOKEN = "synthetic-lifecycle-hook"
GAP = b'event: gap\ndata: {"reason":"connected"}\n\n'
FACTS = "/v1/debug/device-facts/stream"
DESTINATIONS = "/v1/notification-destinations"
DISCORD = """adapters:
  - kind: discord
    adapter_id: discord-main
    settings:
      destinations:
        household:
          name: Household alerts
          webhook_url_env: LIFECYCLE_HOOK
"""


def remaining(deadline):
    seconds = deadline - time.monotonic()
    if seconds <= 0:
        raise TimeoutError
    return seconds


@contextmanager
def probe_deadline(deadline):
    # Socket timeouts bound inactivity, not a peer trickling partial headers.
    def expired(signum, frame):
        raise TimeoutError

    previous = signal.signal(signal.SIGALRM, expired)
    try:
        signal.setitimer(signal.ITIMER_REAL, remaining(deadline))
        yield
    finally:
        signal.setitimer(signal.ITIMER_REAL, 0)
        signal.signal(signal.SIGALRM, previous)


def request(stack, port, path, deadline, media, status=200, headers=None, post=None):
    # Direct IPv4 loopback only. No redirects, proxy discovery or inherited credentials.
    connection = stack.enter_context(closing(http.client.HTTPConnection(
        "127.0.0.1", port, timeout=remaining(deadline),
    )))
    if post is None:
        connection.request("GET", path, headers=headers or {})
    else:
        connection.request("POST", path, json.dumps(post), {"Content-Type": "application/json"})
    response = stack.enter_context(connection.getresponse())
    if response.status != status or response.getheader("Content-Type") != media:
        raise AssertionError(f"{path}: unexpected HTTP status or content type ({response.status})")
    return response


def document(port, path, deadline, status=200, *, post=None):
    media = "application/json" if 200 <= status < 300 or path == "/readyz" else "application/problem+json"
    return _document(port, path, deadline, media, status, post)


def missing_route(port, path, deadline):
    value = _document(port, path, deadline, "application/json", 404, None, missing=True)
    if value != {"message": "Not Found"}:
        raise AssertionError(f"{path}: unexpected unknown route response")


def _document(port, path, deadline, media, status, post, *, missing=False):
    schema_objects = []

    def unique_object(pairs):
        obj = dict(pairs)
        if len(obj) != len(pairs):
            raise AssertionError(f"{path}: duplicate JSON field")
        if "$schema" in obj:
            schema_objects.append(obj)
        return obj

    with ExitStack() as stack:
        response = request(stack, port, path, deadline, media, status, post=post)
        data = response.read(16385)
        if len(data) > 16384 or response.length:
            raise AssertionError(f"{path}: oversized or incomplete response")
        if TOKEN.encode() in data or KEY.encode() in data:
            raise AssertionError(f"{path}: response exposed a credential or URL")
        value = json.loads(data, object_pairs_hook=unique_object)
        if not isinstance(value, dict):
            raise AssertionError(f"{path}: expected a JSON object")
        link = response.getheader("Link")
        if missing and (link is not None or response.getheader("Allow") is not None):
            raise AssertionError(f"{path}: unexpected route headers")
        if link is not None or schema_objects:
            match = re.fullmatch(r'<(/schemas/[A-Za-z][A-Za-z0-9_]*\.json)>; rel="describedBy"', link or "")
            if (not match or len(schema_objects) != 1 or schema_objects[0] is not value
                    or value["$schema"] != f"http://127.0.0.1:{port}{match[1]}"):
                raise AssertionError(f"{path}: invalid schema metadata")
            del value["$schema"]
        payload = json.dumps(value)
        if TOKEN in payload or KEY in payload or "://" in payload:
            raise AssertionError(f"{path}: response exposed a credential or URL")
        return value


SIMULATOR = """adapters:
  - kind: simulator
    adapter_id: sim
    settings: {}
"""
CLOSED = {"position": 0, "motion": "idle"}


def simulator_entities(port, deadline):
    page = document(port, "/v1/entities?units=canonical", deadline)
    items = page["items"]
    if page.get("next_cursor") or any(item["adapter_id"] != "sim" for item in items):
        raise AssertionError("unexpected simulator inventory")
    if any(not re.fullmatch(r"ent_[0-9a-f-]{36}", item["id"]) for item in items):
        raise AssertionError("invalid simulator Entity ID")
    return {item["type"]: item for item in items}


def simulator_ready(port, deadline):
    # Ready precedes registration, health projection and initial Observations.
    while True:
        inventory = simulator_entities(port, deadline)
        power = inventory.get("hearth.power/v1")
        cover = inventory.get("hearth.cover/v1")
        if all(item and item["enabled"] is True and item["state"]
               and item["availability"]["status"] == "available" for item in (power, cover)):
            return power, cover


def controls(port, deadline):
    power, cover = simulator_ready(port, deadline)
    if power["state"]["value"] is not True or cover["state"]["value"] != CLOSED:
        raise AssertionError("unexpected initial simulator State")

    commands = []
    observations = {item["id"]: [(item["state"]["observation_id"], "applied", item["state"]["value"])]
                    for item in (power, cover)}
    cover_state = cover["state"]
    for item, operation, parameters in (
        (power, "set", {"value": False}),
        (power, "set", {"value": False}),
        (cover, "set", {"position": 75}),
        (cover, "stop", {}),
    ):
        entity = item["id"]
        body = {"operation": operation, "parameters": parameters}
        reply = document(port, f"/v1/entities/{entity}/commands", deadline, post=body)
        command = reply["command_id"]
        if not command.startswith("cmd_") or any(row["id"] == command for row in commands):
            raise AssertionError("invalid or reused Command ID")
        record = dict(body, entity_id=entity, id=command)
        state = simulator_entities(port, deadline)[item["type"]]["state"]
        if item is power:
            obs = reply["observation_id"]
            if (reply["status"] != "satisfied" or reply["value"] is not False
                    or state["value"] is not False or state["observation_id"] != obs):
                raise AssertionError("power Command did not satisfy with its projected Observation")
            disposition = "applied" if len(observations[entity]) == 1 else "unchanged"
            observations[entity].append((obs, disposition, False))
            record.update(status="satisfied", outcome_observation_id=obs)
        elif operation == "set":
            obs = reply["observation_id"]
            target = {"position": 75, "motion": "idle"}
            if (reply["status"] != "satisfied" or reply["value"] != target
                    or state["value"] != target or state["observation_id"] != obs):
                raise AssertionError("cover set did not satisfy with its projected Observation")
            cover_state = state
            observations[entity].append((obs, "applied", target))
            record.update(status="satisfied", outcome_observation_id=obs)
        else:
            if reply != {"command_id": command, "status": "dispatched"} or state != cover_state:
                raise AssertionError("cover stop must preserve the State projected by set")
            record.update(status="dispatched")
        commands.append(record)

    ids = [obs for rows in observations.values() for obs, _, _ in rows]
    if len(set(ids)) != 5 or not all(obs.startswith("obs_") for obs in ids):
        raise AssertionError("expected five distinct simulator Observations")
    history = document(port, "/v1/commands", deadline)
    if history.get("next_cursor") or len(history["items"]) != len(commands):
        raise AssertionError("unexpected Command history length")
    for actual, expected in zip(history["items"], reversed(commands)):
        if (any(actual[key] != value for key, value in expected.items())
                or actual.get("outcome_observation_id") != expected.get("outcome_observation_id")
                or (expected["status"] == "dispatched" and not actual.get("accepted_at"))
                or not actual.get("completed_at")):
            raise AssertionError("unexpected Command history order, outcome or evidence")
    for entity, rows in observations.items():
        page = document(port, f"/v1/entities/{entity}/state/history?disposition=all", deadline)
        actual = [(row["observation_id"], row["disposition"], row["value"]) for row in page["items"]]
        if page.get("next_cursor") or actual != rows[::-1]:
            raise AssertionError("unexpected retained simulator Observation history")
    return commands, observations


def check_controls(path, commands, observations):
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        runtimes = db.execute("""
            SELECT ended_at, end_reason FROM adapter_runtimes WHERE adapter_id='sim'
        """).fetchall()
        if len(runtimes) != 1 or not runtimes[0][0] or runtimes[0][1] != "stopped":
            raise AssertionError("expected one cleanly stopped simulator runtime")
        mappings = db.execute("""
            SELECT binding_key, entity_key, entity_id FROM adapter_entity_mappings
            WHERE adapter_id='sim' ORDER BY binding_key
        """).fetchall()
        if mappings != [("simulated-garage-door", "door", commands[2]["entity_id"]),
                        ("simulated-light", "power", commands[0]["entity_id"])]:
            raise AssertionError("unexpected simulator control identities")
        stored = db.execute("""
            SELECT id, entity_id, operation, status, outcome_observation_id
            FROM commands ORDER BY requested_at, id
        """).fetchall()
        if stored != [(c["id"], c["entity_id"], c["operation"], c["status"],
                       c.get("outcome_observation_id")) for c in commands]:
            raise AssertionError("shutdown changed Command evidence")
        identities = db.execute("""
            SELECT count(DISTINCT correlation_id), count(DISTINCT runtime_id)
            FROM commands WHERE adapter_id='sim' AND completed_at IS NOT NULL
              AND (status='satisfied' OR accepted_at IS NOT NULL)
        """).fetchone()
        if identities != (4, 1):
            raise AssertionError("expected four independent Commands on one simulator runtime")
        linked = db.execute("""
            SELECT c.id, o.observation_id FROM commands c
            JOIN observations o ON o.observation_id=c.outcome_observation_id
              AND o.entity_id=c.entity_id AND o.runtime_id=c.runtime_id AND o.adapter_id=c.adapter_id
            WHERE c.requested_at <= o.adapter_received_at AND o.adapter_received_at <= o.observed_at
              AND o.observed_at <= c.completed_at
            ORDER BY o.receive_order
        """).fetchall()
        if linked != [(c["id"], c["outcome_observation_id"]) for c in commands if c["status"] == "satisfied"]:
            raise AssertionError("unexpected simulator Command reception order, timing or linkage")
        if db.execute("SELECT count(*) FROM entity_states").fetchone() != (2,):
            raise AssertionError("unexpected simulator State count")
        if db.execute("SELECT count(*) FROM observations").fetchone() != (5,):
            raise AssertionError("unexpected simulator Observation count")
        for entity, expected in observations.items():
            rows = db.execute("""
                SELECT observation_id, disposition, state_value_json FROM observations
                WHERE entity_id=? AND adapter_id='sim' ORDER BY receive_order
            """, (entity,))
            if [(obs, disposition, json.loads(value)) for obs, disposition, value in rows] != expected:
                raise AssertionError("shutdown changed simulator history")
            state = db.execute("""
                SELECT s.observation_id, s.value_json FROM entity_states s
                JOIN observations o USING(entity_id, observation_id, receive_order)
                WHERE s.entity_id=? AND s.adapter_received_at=o.adapter_received_at
                  AND s.observed_at=o.observed_at
            """, (entity,)).fetchone()
            if not state or state[0] != expected[-1][0] or json.loads(state[1]) != expected[-1][2]:
                raise AssertionError("unexpected durable simulator State")


def registered(port, path, deadline):
    # Process readiness precedes worker registration. Wait for a positive public
    # result, then pin the exact runtime rather than inferring it after shutdown.
    while True:
        page = document(port, DESTINATIONS, deadline)
        items = page.get("items")
        if page.get("next_cursor") is not None or not isinstance(items, list) or len(items) > 1:
            raise AssertionError("unexpected destination page")
        if not items:
            continue
        item = items[0]
        if (not isinstance(item, dict) or item.get("name") != "Household alerts"
                or not isinstance(item.get("id"), str) or not item["id"].startswith("ndst_")):
            raise AssertionError("unexpected Discord destination")
        if item.get("available") is True:
            break
        if item.get("available") is not False:
            raise AssertionError("missing destination availability")

    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True, timeout=remaining(deadline))) as db:
        rows = db.execute("""
            SELECT d.id, r.runtime_id
            FROM notification_destinations d
            JOIN adapter_instances i ON i.adapter_id=d.adapter_id AND i.active_runtime_id=d.runtime_id
            JOIN adapter_runtimes r ON r.adapter_id=i.adapter_id AND r.runtime_id=i.active_runtime_id
            WHERE i.adapter_id='discord-main' AND d.local_key='household'
              AND i.health_status!='unhealthy' AND r.ended_at IS NULL
        """).fetchall()
        if len(rows) != 1 or rows[0][0] != item["id"]:
            raise AssertionError("public destination does not match the active Discord runtime")
        return rows[0]


def probe(stack, port, discord_db, deadline):
    if document(port, "/healthz", deadline) != {"status": "ok"}:
        raise AssertionError("unexpected liveness")
    if document(port, "/readyz", deadline) != {"status": "ready"}:
        raise AssertionError("writer not serving after ready")
    missing_route(port, "/v1/no-such-route", deadline)

    streams = []
    for headers in ({}, {"Last-Event-ID": "1"}):
        response = request(stack, port, FACTS, deadline, "text/event-stream", headers=headers)
        if (response.getheader("Cache-Control") != "no-store" or not response.chunked
                or response.read(len(GAP)) != GAP):
            raise AssertionError("expected an uncached connected gap on every subscription")
        streams.append(response)
    route = registered(port, discord_db, deadline) if discord_db else None
    if document(port, "/v1/notifications", deadline) != {"items": [], "next_cursor": None}:
        raise AssertionError("unexpected Notification Attempt")
    return streams, route


def check_stopped(path, route, runs):
    destination, runtime = route
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        if db.execute("""
            SELECT d.id, d.runtime_id FROM notification_destinations d
            JOIN adapter_instances i ON i.adapter_id=d.adapter_id
            WHERE i.adapter_id='discord-main' AND i.active_runtime_id IS NULL
              AND i.health_reason_code='hearth.stopped' AND d.local_key='household'
        """).fetchall() != [(destination, runtime)]:
            raise AssertionError("Discord destination was not fenced at shutdown")
        rows = db.execute("""
            SELECT runtime_id, ended_at, end_reason FROM adapter_runtimes
            WHERE adapter_id='discord-main'
        """).fetchall()
        if ({row[0] for row in rows} != runs
                or any(not ended or reason != "stopped" for _, ended, reason in rows)):
            raise AssertionError("unexpected Discord generation or shutdown reason")
        if db.execute("SELECT count(*) FROM observations").fetchone() != (2,):
            raise AssertionError("retained history changed during restart")
        for table in ("notification_attempts", "automation_history", "automation_step_executions"):
            if db.execute(f"SELECT 1 FROM {table} LIMIT 1").fetchone():
                raise AssertionError(f"unexpected replay in {table}")


def seed_history(path):
    # A cursor of 1 must not replay the second retained Observation. Seed only
    # the stopped synthetic fixture; neither boot needs a weather provider.
    with closing(sqlite3.connect(path)) as db:
        db.executescript("""
            PRAGMA foreign_keys=ON;
            BEGIN;
            INSERT INTO devices(id,kind,name,created_at,updated_at)
            SELECT 'dev_01950000-0000-7000-8000-000000000001','weather','Weather',at,at
            FROM (SELECT strftime('%Y-%m-%dT%H:%M:%f000000Z','now') AS at);
            INSERT INTO entities(id,device_id,name,type_id,support_json,created_at,updated_at)
            SELECT 'ent_01950000-0000-7000-8000-000000000001',id,'Tree Pollen Level','hearth.numericsensor/v1',
                   '{"state":{"unit":"1","minimum":1,"maximum":5},"operations":{}}',created_at,updated_at FROM devices;
            INSERT INTO observations(receive_order,observation_id,adapter_id,entity_id,disposition,
                                     state_value_json,adapter_received_at,observed_at)
            SELECT n,'obs_01950000-0000-7000-8000-00000000000'||n,'weather',id,'applied',
                   CAST(n+2 AS TEXT),created_at,updated_at
            FROM entities CROSS JOIN (SELECT 1 AS n UNION ALL SELECT 2);
            INSERT INTO entity_states(entity_id,observation_id,value_json,adapter_received_at,observed_at,receive_order)
            SELECT entity_id,observation_id,state_value_json,adapter_received_at,observed_at,receive_order
            FROM observations WHERE receive_order=2;
            COMMIT;
        """)


def check_completions(case, stderr, commands=(), runs=()):
    expected = [dict(event="command.completed", command_id=row["id"],
                     entity_id=row["entity_id"], status=row["status"]) for row in commands]
    expected.extend(runs)
    records = []
    for line in stderr.splitlines():
        if b"event=" in line:
            records.append(sorted(re.sub(rb"^duration_ms=[0-9]+$", b"duration_ms", token)
                                  for token in line.split()))
    wanted = [sorted([b"level=INFO", b"duration_ms"] +
                     [f"{key}={value}".encode() for key, value in fields.items()])
              for fields in expected]
    if sorted(records) != sorted(wanted):
        raise AssertionError(f"{case}: unexpected completion fields or multiplicity "
                             f"({len(records)} records, expected {len(wanted)})")


def run(case, binary, config, *flags, stop=None, key=True, legacy_env=False,
        port=None, discord_db=None, simulator=None, http_env=None, reason=None, recovery=None):
    env = {"HOME": str(config.parent), "TMPDIR": str(config.parent)}
    if key:
        env["HEARTH_OPENAI_API_KEY"] = KEY
    if discord_db:
        env["LIFECYCLE_HOOK"] = f"https://discord.com/api/webhooks/123/{TOKEN}"
    if legacy_env:
        env["HEARTHD_NATS_URL"] = NATS

    if http_env is not None:
        env["HEARTHD_HTTP_ADDR"] = http_env

    streams, route = [], None
    with ExitStack() as stack, selectors.DefaultSelector() as selector:
        reader, writer = readiness.bounded_stderr(stack) if recovery else (None, subprocess.PIPE)
        child = stack.enter_context(subprocess.Popen(
            [binary, "--config", config, *flags],
            cwd=config.parent, env=env, stdin=subprocess.DEVNULL,
            stdout=subprocess.PIPE, stderr=writer, start_new_session=True,
        ))
        stderr = bytearray()
        sent = False
        deadline = time.monotonic() + WATCHDOG
        try:
            pending = bool(recovery)
            if pending:
                writer.close()
            selector.register(child.stdout, selectors.EVENT_READ, bytearray())
            selector.register(reader or child.stderr, selectors.EVENT_READ, stderr)
            while selector.get_map():
                for stream, _ in selector.select(remaining(deadline)):
                    chunk = os.read(stream.fd, 1 if pending else 8192)
                    if not chunk:
                        selector.unregister(stream.fd)
                        continue
                    output = stream.data
                    output.extend(chunk)
                    if KEY.encode() in output or TOKEN.encode() in output or b"://" in output:
                        raise AssertionError(f"{case}: exposed key or URL in output")
                    if len(output) > 65536:
                        raise AssertionError(f"{case}: excessive process output")
                    if pending and b"\n" in stderr:
                        first = stderr.splitlines()[0]
                        matches = [item for item in recovery if item["attempt_id"].encode() in first]
                        if len(matches) != 1:
                            raise AssertionError("missing recovery completion")
                        check_completions(case, first, runs=matches)
                        with probe_deadline(deadline):
                            readiness.blocked(document, port, deadline)
                        pending = False
                    if not sent and READY in stderr.splitlines(keepends=True):
                        if stop is None:
                            raise AssertionError(f"{case}: unexpectedly reached ready")
                        if child.poll() is not None:
                            raise AssertionError(f"{case}: exited before shutdown signal")
                        if port is not None:
                            with probe_deadline(deadline):
                                if recovery:
                                    check_completions(case, stderr.partition(READY)[0], runs=recovery)
                                    if document(port, "/readyz", deadline) != {"status": "ready"}:
                                        raise AssertionError("not ready after recovery")
                                elif simulator:
                                    route = simulator(port, deadline)
                                else:
                                    streams, route = probe(stack, port, discord_db, deadline)
                        child.send_signal(stop)
                        sent = True
                        deadline = time.monotonic() + WATCHDOG
            status = child.wait(timeout=max(0, deadline - time.monotonic()))
            # Shutdown is the end barrier: consume any queued frames without
            # guessing how long a replay would take or sleeping between probes.
            if streams:
                with probe_deadline(deadline):
                    for stream in streams:
                        if stream.read(1):
                            raise AssertionError(f"{case}: unexpected SSE replay")
        except (TimeoutError, subprocess.TimeoutExpired):
            phase = "shutdown" if sent else "startup"
            raise AssertionError(f"{case}: {phase} exceeded {WATCHDOG}s") from None
        except (OSError, http.client.HTTPException, ValueError, RecursionError) as error:
            raise AssertionError(f"{case}: loopback check failed ({type(error).__name__})") from None
        finally:
            if child.poll() is None:
                child.kill()
                child.wait(timeout=WATCHDOG)

    if stop is None:
        if status <= 0:
            raise AssertionError(f"{case}: expected refusal, exit status {status}")
        if reason is not None and reason not in stderr.splitlines():
            raise AssertionError(f"{case}: missing expected refusal diagnostic {reason!r}")
    elif not sent or status != 0:
        raise AssertionError(
            f"{case}: ready={sent}, expected clean {stop.name} shutdown, "
            f"exit status {status}"
        )
    if recovery:
        check_completions(case, stderr, runs=recovery)
    if simulator:
        return route, stderr
    return route


def check_database(path):
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        marker = db.execute("SELECT version, legacy_receive_order FROM hearth_schema")
        if marker.fetchall() != [(1, 0)]:
            raise AssertionError("expected a single fresh version 1 schema marker")
        if db.execute("PRAGMA foreign_key_check").fetchone() is not None:
            raise AssertionError("foreign key violation after shutdown")


def lifecycle(binary, root):
    config = root / "hearthd.yaml"
    path = root / "hearthd.db"
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    settings = (
        f"http_addr: 127.0.0.1:{port}\n"
        f"sqlite_path: {path}\n"
        "household_timezone: UTC\n"
        "adapters: []\n"
        "agent:\n"
        "  base_url: https://127.0.0.1:1\n"
        "  starter_questions: {enabled: false}\n"
    )

    def refuse(case, *flags, database=path, **options):
        before = database.read_bytes() if database.exists() else None
        run(case, binary, config, *flags, **options)
        after = database.read_bytes() if database.exists() else None
        if before != after:
            raise AssertionError(f"{case}: refusal changed database bytes or existence")

    refuse("missing config", "--create")
    config.write_text(settings + "unknown_setting: true\n")
    refuse("invalid config", "--create")
    config.write_text(settings + f"nats_url: {NATS}\n")
    refuse("obsolete NATS YAML", "--create")
    config.write_text(settings)
    refuse("obsolete NATS flag", "--create", "--nats-url", NATS)
    refuse("obsolete NATS environment", "--create", legacy_env=True)
    refuse("missing provider key", "--create", key=False)
    refuse("no implicit creation")

    run("fresh database", binary, config, "--create", stop=signal.SIGTERM, port=port)
    check_database(path)
    refuse("second creation", "--create")
    run("ordinary restart", binary, config, stop=signal.SIGINT, port=port)
    check_database(path)

    seed_history(path)
    config.write_text(settings.replace("adapters: []\n", DISCORD))
    first = run("Discord registration", binary, config, stop=signal.SIGTERM, port=port, discord_db=path)
    check_stopped(path, first, {first[1]})
    second = run("Discord restart", binary, config, stop=signal.SIGINT, port=port, discord_db=path)
    if first[0] != second[0] or first[1] == second[1]:
        raise AssertionError("restart must preserve the destination and replace its runtime")
    check_stopped(path, second, {first[1], second[1]})
    check_database(path)
    config.write_text(settings)

    # Reopen with no configured providers or webhook environment.
    expected = readiness.seed(path, second[0])
    run("recovery probes", binary, config, stop=signal.SIGTERM, port=port, recovery=expected)
    readiness.check(path, expected)
    check_database(path)

    # Keep the complete schema intact to isolate marker recognition.
    with closing(sqlite3.connect(path)) as db:
        db.executescript("PRAGMA journal_mode=DELETE; UPDATE hearth_schema SET version=2;")
    refuse("unsupported version")
    with closing(sqlite3.connect(path)) as db:
        db.executescript("DELETE FROM hearth_schema;")
    refuse("missing marker")

    path.unlink()
    with closing(sqlite3.connect(path)) as db:
        db.executescript("""
            CREATE TABLE goose_db_version (version_id INTEGER, is_applied INTEGER);
            INSERT INTO goose_db_version VALUES (1, 1);
        """)
    refuse("Go-like database")
    refuse("creation over Go-like database", "--create")

    simulator = root / "simulator.db"
    config.write_text(settings.replace(str(path), str(simulator)).replace("adapters: []\n", SIMULATOR))
    # Without --create, the absent database prevents listen even if validation regresses.
    if simulator.exists():
        raise AssertionError("expected an absent simulator database")
    public = f"0.0.0.0:{port}"
    reason = b"hearthd: check household settings and SQLite path"
    refuse("public simulator flag", "--http-addr", public, database=simulator, reason=reason)
    refuse("public simulator environment", http_env=public, database=simulator, reason=reason)
    evidence, logs = run("simulator controls", binary, config, "--create", stop=signal.SIGTERM,
                   port=port, simulator=controls)
    check_database(simulator)
    check_controls(simulator, *evidence)
    check_completions("controls", logs, evidence[0])

    def journey(port, deadline):
        def api(path, status=200, *, post=None):
            return document(port, path, deadline, status, post=post)

        power, cover = simulator_ready(port, deadline)
        return automation_journey.start(api, power, cover)

    def restart(port, deadline):
        simulator_ready(port, deadline)
        automation_journey.recovered(lambda path: document(port, path, deadline), retained)

    runs = root / "runs.db"
    config.write_text(settings.replace(str(path), str(runs)).replace("adapters: []\n", SIMULATOR))
    retained, logs = run("manual runs", binary, config, "--create", stop=signal.SIGTERM,
                   port=port, simulator=journey)
    check_database(runs)
    check_completions("manual runs", logs, retained[3], automation_journey.run_events(retained))
    _, logs = run("interrupted runs", binary, config, stop=signal.SIGTERM, port=port, simulator=restart)
    check_completions("restart", logs)
    check_database(runs)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="hearth-lifecycle-") as directory:
        lifecycle(args.binary.resolve(strict=True), Path(directory).resolve())
