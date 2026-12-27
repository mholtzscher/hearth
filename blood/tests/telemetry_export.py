"""Verify a release hearthd exports OTLP/HTTP JSON to a loopback Collector."""

import argparse
from contextlib import closing, contextmanager
import http.client
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import re
import signal
import socket
import sqlite3
import subprocess
import tempfile
from threading import Condition, Event, Lock, Thread
import time

import lifecycle


ENDPOINT_PREFIX = "/synthetic-d9-collector"
HEADER_VALUE = "synthetic-d9-ingestion-key"
TRACE_ID = "11111111111111111111111111111111"
PARENT_SPAN_ID = "2222222222222222"
PROBE_SENTINEL = "SYNTHETIC-D9-PROBE-QUERY"
QUERY_SENTINEL = "SYNTHETIC-D9-ROUTE-QUERY"
TITLE_SENTINEL = "SYNTHETIC-D9-BODY-TITLE"
MESSAGE_SENTINEL = "SYNTHETIC-D9-BODY-MESSAGE"
HEADER_SENTINEL = "SYNTHETIC-D9-REQUEST-HEADER"
WATCHDOG = lifecycle.WATCHDOG
STALL_WATCHDOG = 12
MAX_OUTPUT = 131072
HEX32 = re.compile(r"^[0-9a-f]{32}$")
HEX16 = re.compile(r"^[0-9a-f]{16}$")
VERSION = re.compile(r"^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$")
COMMAND_ROUTE = re.compile(r"^/v1/entities/:[A-Za-z0-9_]+/commands$")
NOTIFICATION_ROUTE = re.compile(r"^/v1/notification-destinations/:[A-Za-z0-9_]+/notifications$")
FORBIDDEN_ATTRS = {
    "url.full", "url.path", "url.query", "http.target", "db.query.text",
    "db.statement", "messaging.destination.name", "client.address",
    "user_agent.original",
}
RAW_ERROR_PHRASES = (
    b"://", b"connection refused", b"i/o timeout", b"context deadline exceeded",
    b"no such host", b"dial tcp", b"broken pipe", b"client.timeout",
    b'post "', b"http: request",
)
NOTIFICATION_ADAPTER = """  - kind: simulator
    adapter_id: sim-notify
    settings:
      notifications:
        - key: accepted
          name: Synthetic accepted notification
          outcome: accepted
"""
ADAPTERS = lifecycle.SIMULATOR + NOTIFICATION_ADAPTER
REQUIRED_HEALTHY_ADAPTERS = ("sim", "sim-notify")
HEALTH_STATUSES = ("healthy", "unhealthy", "unknown")
METRICS_PATH = f"{ENDPOINT_PREFIX}/v1/metrics"
WALL_TOLERANCE_NS = 2_000_000_000


def unique_object(pairs):
    value = dict(pairs)
    if len(value) != len(pairs):
        raise AssertionError("duplicate JSON field")
    return value


def free_port():
    with closing(socket.socket()) as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def remaining(deadline):
    return lifecycle.remaining(deadline)


def config_text(root, port, database):
    return f"""http_addr: 127.0.0.1:{port}
sqlite_path: {database}
household_timezone: UTC
agent:
  base_url: https://127.0.0.1:1
  starter_questions: {{enabled: false}}
{ADAPTERS}"""


class Collector:
    """Loopback OTLP/HTTP JSON sink; stall mode never replies until released."""

    def __init__(self, mode="normal"):
        self.mode = mode
        self.requests = []
        self.arrived = Event()
        self.release = Event()
        self.responded = Event()
        self.condition = Condition(Lock())
        self.server = None
        self.port = None
        self.thread = None

    @property
    def endpoint(self):
        return f"http://127.0.0.1:{self.port}{ENDPOINT_PREFIX}"

    def snapshot(self):
        with self.condition:
            return list(self.requests)

    def mark(self):
        with self.condition:
            return len(self.requests)

    def wait_for(self, predicate, deadline, message):
        while True:
            with self.condition:
                if predicate(list(self.requests)):
                    return
                try:
                    timeout = remaining(deadline)
                except TimeoutError:
                    raise AssertionError(message) from None
                self.condition.wait(timeout)

    def __enter__(self):
        collector = self

        class Server(ThreadingHTTPServer):
            daemon_threads = True
            allow_reuse_address = True

        class Handler(BaseHTTPRequestHandler):
            protocol_version = "HTTP/1.1"

            def log_message(self, *args):
                pass

            def _record(self, method):
                length = self.headers.get("Content-Length", "0")
                try:
                    size = int(length)
                except ValueError:
                    size = 0
                body = self.rfile.read(size) if 0 < size <= 4 << 20 else b""
                record = {
                    "method": method,
                    "path": self.path,
                    "headers": {key.lower(): value for key, value in self.headers.items()},
                    "body": body,
                }
                with collector.condition:
                    collector.requests.append(record)
                    collector.condition.notify_all()
                if method != "POST":
                    self.send_error(405)
                    return
                if collector.mode == "stall":
                    collector.arrived.set()
                    if collector.release.wait(30):
                        self.close_connection = True
                        return
                response = b"{}"
                self.send_response(200)
                self.send_header("Content-Type", "application/json")
                self.send_header("Content-Length", str(len(response)))
                self.end_headers()
                try:
                    self.wfile.write(response)
                except OSError:
                    pass
                if collector.mode == "stall":
                    collector.responded.set()

            def do_POST(self):
                self._record("POST")

            def do_GET(self):
                self._record("GET")

            def do_PUT(self):
                self._record("PUT")

        self.server = Server(("127.0.0.1", 0), Handler)
        self.port = self.server.server_address[1]
        self.thread = Thread(target=self.server.serve_forever, daemon=True)
        self.thread.start()
        return self

    def __exit__(self, *exc):
        self.release.set()
        if self.server is not None:
            self.server.shutdown()
            self.server.server_close()
        if self.thread is not None:
            self.thread.join(timeout=5)


class Capture:
    def __init__(self, stream):
        self.stream = stream
        self.data = bytearray()
        self.lock = Lock()
        self.overflow = False
        self.ready = Event()
        self.done = Event()
        self.thread = Thread(target=self._drain, daemon=True)
        self.thread.start()

    def _drain(self):
        try:
            while True:
                chunk = os.read(self.stream.fileno(), 4096)
                if not chunk:
                    return
                with self.lock:
                    room = MAX_OUTPUT - len(self.data)
                    if room > 0:
                        self.data.extend(chunk[:room])
                    if len(chunk) > room:
                        self.overflow = True
                    if lifecycle.READY in self.data or lifecycle.READY in chunk:
                        self.ready.set()
        finally:
            self.done.set()

    def join(self):
        if not self.done.wait(timeout=3):
            raise AssertionError("process output was not drained")

    def snapshot(self):
        with self.lock:
            return bytes(self.data)


class Session:
    def __init__(self, child, port, database, out, err):
        self.child = child
        self.port = port
        self.database = database
        self.out = out
        self.err = err

    def stop(self, sig=signal.SIGTERM, timeout=WATCHDOG):
        if self.child.poll() is not None:
            raise AssertionError("process exited before shutdown signal")
        started = time.monotonic()
        self.child.send_signal(sig)
        try:
            status = self.child.wait(timeout=remaining(started + timeout))
        except subprocess.TimeoutExpired:
            raise AssertionError(f"process did not exit within {timeout}s") from None
        if status != 0:
            raise AssertionError(f"process exited with status {status}")
        self.out.join()
        self.err.join()
        if self.out.overflow or self.err.overflow:
            raise AssertionError("excessive process output")
        return time.monotonic() - started

    def output(self):
        return self.out.snapshot() + self.err.snapshot()


@contextmanager
def running(binary, root, extra_env):
    root.mkdir(parents=True)
    port = free_port()
    database = root / "hearthd.db"
    config = root / "hearthd.yaml"
    config.write_text(config_text(root, port, database))
    env = {"HOME": str(root), "TMPDIR": str(root), "HEARTH_OPENAI_API_KEY": "synthetic-only"}
    env.update(extra_env)
    child = subprocess.Popen(
        [str(binary), "--config", str(config), "--create"], cwd=root, env=env,
        stdin=subprocess.DEVNULL, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
        start_new_session=True,
    )
    out, err = Capture(child.stdout), Capture(child.stderr)
    try:
        try:
            if not err.ready.wait(timeout=remaining(time.monotonic() + WATCHDOG)):
                raise AssertionError(f"process did not reach ready (status {child.poll()})")
        except TimeoutError:
            raise AssertionError(f"process did not reach ready within {WATCHDOG}s") from None
        if child.poll() is not None:
            raise AssertionError(f"process exited before ready (status {child.returncode})")
        yield Session(child, port, database, out, err)
    finally:
        if child.poll() is None:
            child.kill()
            try:
                child.wait(timeout=5)
            except subprocess.TimeoutExpired:
                pass


def check_output_safe(label, output, endpoint):
    tokens = (
        endpoint.encode(), ENDPOINT_PREFIX.encode(), HEADER_VALUE.encode(),
        PROBE_SENTINEL.encode(), QUERY_SENTINEL.encode(), TITLE_SENTINEL.encode(),
        MESSAGE_SENTINEL.encode(), HEADER_SENTINEL.encode(),
    )
    for token in tokens:
        if token in output:
            raise AssertionError(f"{label}: process output exposed endpoint, header or request text")
    lowered = output.lower()
    for phrase in RAW_ERROR_PHRASES:
        if phrase in lowered:
            raise AssertionError(f"{label}: process output exposed URL or raw error text")


def post_json(port, path, body, deadline, status=200, headers=None):
    request_headers = {"Content-Type": "application/json"}
    if headers:
        request_headers.update(headers)
    try:
        with closing(http.client.HTTPConnection(
            "127.0.0.1", port, timeout=remaining(deadline),
        )) as connection:
            connection.request("POST", path, json.dumps(body), request_headers)
            reply = connection.getresponse()
            data = reply.read(65537)
            if (reply.status != status or len(data) > 65536
                    or reply.getheader("Content-Type") != "application/json"):
                raise AssertionError(f"POST {path.split('?')[0]}: unexpected response")
            return json.loads(data, object_pairs_hook=unique_object)
    except (OSError, http.client.HTTPException, ValueError) as error:
        raise AssertionError(f"POST {path.split('?')[0]}: {type(error).__name__}") from None


def probes(port, deadline):
    if lifecycle.document(port, f"/healthz?note={PROBE_SENTINEL}", deadline) != {"status": "ok"}:
        raise AssertionError("unexpected liveness response")
    if lifecycle.document(port, f"/readyz?note={PROBE_SENTINEL}", deadline) != {"status": "ready"}:
        raise AssertionError("unexpected readiness response")


def destination(port, deadline):
    while True:
        page = lifecycle.document(port, "/v1/notification-destinations", deadline)
        items = page.get("items")
        if page.get("next_cursor") is not None or not isinstance(items, list) or len(items) > 1:
            raise AssertionError("unexpected notification destination page")
        if items:
            item = items[0]
            identifier = item.get("id")
            if (item.get("name") != "Synthetic accepted notification"
                    or not isinstance(identifier, str) or not identifier.startswith("ndst_")):
                raise AssertionError("unexpected scripted notification destination")
            if item.get("available") is True:
                return identifier
            if item.get("available") is not False:
                raise AssertionError("missing destination availability")
        remaining(deadline)


def perform_command(port, entity_id, deadline, trace=True):
    path = f"/v1/entities/{entity_id}/commands?note={QUERY_SENTINEL}"
    headers = {"X-Synthetic-Sentinel": HEADER_SENTINEL}
    if trace:
        headers["traceparent"] = f"00-{TRACE_ID}-{PARENT_SPAN_ID}-01"
    reply = post_json(
        port, path, {"operation": "set", "parameters": {"value": False}},
        deadline, 200, headers,
    )
    command_id = reply.get("command_id")
    observation_id = reply.get("observation_id")
    if (reply.get("status") != "satisfied" or reply.get("value") is not False
            or not isinstance(command_id, str) or not command_id.startswith("cmd_")
            or not isinstance(observation_id, str) or not observation_id.startswith("obs_")):
        raise AssertionError("Command did not satisfy with its projected Observation")
    return {"id": command_id, "observation_id": observation_id}


def perform_notification(port, destination_id, deadline):
    reply = lifecycle.document(
        port,
        f"/v1/notification-destinations/{destination_id}/notifications?note={QUERY_SENTINEL}",
        deadline, status=201,
        post={"title": "Synthetic title " + TITLE_SENTINEL,
              "message": "Synthetic message " + MESSAGE_SENTINEL},
    )
    attempt_id = reply.get("id")
    if (reply.get("status") != "accepted" or reply.get("destination_id") != destination_id
            or not isinstance(attempt_id, str) or not attempt_id.startswith("ntf_")
            or not reply.get("completed_at")):
        raise AssertionError("Notification was not accepted with a completed Attempt")
    return {"id": attempt_id, "destination_id": destination_id}


def durable(path, command_id, entity_id, attempt_id=None):
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute(
            "SELECT id, entity_id, status, failure_code, completed_at FROM commands WHERE id=?",
            (command_id,),
        ).fetchall()
        if (len(rows) != 1 or rows[0][0] != command_id or rows[0][1] != entity_id
                or rows[0][2] != "satisfied" or rows[0][3] is not None or not rows[0][4]):
            raise AssertionError("unexpected durable Command record")
        if db.execute("SELECT count(*) FROM commands").fetchone() != (1,):
            raise AssertionError("expected one durable Command")
        result = {
            "command": {"id": rows[0][0], "entity_id": rows[0][1], "status": rows[0][2],
                        "failure_code": rows[0][3]},
        }
        if attempt_id is not None:
            rows = db.execute(
                "SELECT id, outcome, reason_code, completed_at FROM notification_attempts WHERE id=?",
                (attempt_id,),
            ).fetchall()
            if (len(rows) != 1 or rows[0][0] != attempt_id or rows[0][1] != "accepted"
                    or rows[0][2] != "" or not rows[0][3]):
                raise AssertionError("unexpected durable Notification Attempt")
            if db.execute("SELECT count(*) FROM notification_attempts").fetchone() != (1,):
                raise AssertionError("expected one durable Notification Attempt")
            result["attempt"] = {"id": rows[0][0], "status": rows[0][1],
                                 "reason_code": rows[0][2]}
        return result


def attr_value(value):
    if not isinstance(value, dict):
        return None
    if "stringValue" in value:
        return value["stringValue"]
    if "intValue" in value:
        raw = value["intValue"]
        if isinstance(raw, bool):
            return None
        if isinstance(raw, int):
            return raw
        if isinstance(raw, str) and re.fullmatch(r"-?\d+", raw):
            return int(raw)
        return None
    if "doubleValue" in value:
        raw = value["doubleValue"]
        if isinstance(raw, (int, float)) and not isinstance(raw, bool):
            return float(raw)
        if isinstance(raw, str):
            try:
                return float(raw)
            except ValueError:
                return None
        return None
    if "boolValue" in value:
        return bool(value["boolValue"])
    return None


def attributes(raw):
    if raw is None:
        return {}
    if not isinstance(raw, list):
        raise AssertionError("attributes is not a list")
    result = {}
    for item in raw:
        if not isinstance(item, dict) or not isinstance(item.get("key"), str):
            raise AssertionError("invalid attribute item")
        key = item["key"]
        if key in result:
            raise AssertionError(f"duplicate attribute {key!r}")
        result[key] = attr_value(item.get("value"))
    return result


def integer(value, label):
    if isinstance(value, bool):
        raise AssertionError(f"{label}: expected an integer")
    if isinstance(value, int):
        return value
    if isinstance(value, str) and re.fullmatch(r"-?\d+", value):
        return int(value)
    if isinstance(value, float) and value.is_integer():
        return int(value)
    raise AssertionError(f"{label}: expected an integer")


def wall_timestamp(value, label, window):
    if value is None:
        raise AssertionError(f"{label}: missing timestamp")
    ns = integer(value, label)
    lower, upper = window
    if ns < lower or ns > upper:
        raise AssertionError(f"{label}: timestamp is outside the test wall clock window")
    return ns


def nonzero_hex(value, pattern):
    return isinstance(value, str) and bool(pattern.fullmatch(value)) and int(value, 16) != 0


def parse_signal(payloads, top_key, scope_key, rows_key, label):
    resources, rows = [], []
    for payload in payloads:
        groups = payload.get(top_key)
        if not isinstance(groups, list):
            raise AssertionError(f"{label}: missing {top_key}")
        for group in groups:
            if not isinstance(group, dict):
                raise AssertionError(f"{label}: invalid resource group")
            resource = group.get("resource")
            if not isinstance(resource, dict):
                raise AssertionError(f"{label}: missing resource")
            attrs = attributes(resource.get("attributes"))
            for key in ("service.name", "service.instance.id", "service.version", "host.name"):
                if not isinstance(attrs.get(key), str) or not attrs[key]:
                    raise AssertionError(f"{label}: missing resource {key}")
            resources.append(attrs)
            scopes = group.get(scope_key)
            if not isinstance(scopes, list):
                raise AssertionError(f"{label}: missing {scope_key}")
            for scope in scopes:
                if not isinstance(scope, dict):
                    raise AssertionError(f"{label}: invalid scope")
                items = scope.get(rows_key)
                if not isinstance(items, list):
                    raise AssertionError(f"{label}: missing {rows_key}")
                for item in items:
                    if not isinstance(item, dict):
                        raise AssertionError(f"{label}: invalid {rows_key} entry")
                    rows.append(item)
    if not resources or not rows:
        raise AssertionError(f"{label}: empty {label} export")
    return resources, rows


def check_attributes_safe(attrs, label):
    for key in FORBIDDEN_ATTRS:
        if key in attrs:
            raise AssertionError(f"{label}: forbidden attribute {key!r}")


def decode_payload(request, label):
    try:
        payload = json.loads(
            request["body"].decode("utf-8"), object_pairs_hook=unique_object,
        )
    except (UnicodeDecodeError, ValueError):
        raise AssertionError(f"{label} body is not JSON") from None
    if not isinstance(payload, dict):
        raise AssertionError(f"{label} body is not a JSON object")
    return payload


def metrics_rows_for_request(request, label):
    if request.get("method") != "POST" or request.get("path") != METRICS_PATH:
        return None
    payload = decode_payload(request, label)
    _, rows = parse_signal(
        [payload], "resourceMetrics", "scopeMetrics", "metrics", label,
    )
    return rows


def inspect_gauges(rows, label, window):
    ready = []
    health = {}
    for metric in rows:
        if "gauge" not in metric:
            continue
        gauge = metric.get("gauge")
        if not isinstance(gauge, dict):
            raise AssertionError(f"{label}: invalid gauge")
        data_points = gauge.get("dataPoints")
        if not isinstance(data_points, list) or not data_points:
            raise AssertionError(f"{label}: gauge without data points")
        name = metric.get("name")
        for point in data_points:
            if not isinstance(point, dict):
                raise AssertionError(f"{label}: invalid gauge data point")
            wall_timestamp(point.get("timeUnixNano"), f"{label} gauge time", window)
            if point.get("startTimeUnixNano") is not None:
                wall_timestamp(point["startTimeUnixNano"], f"{label} gauge start", window)
            labels = attributes(point.get("attributes"))
            check_attributes_safe(labels, label)
            if name not in ("hearth.core.ready", "hearth.adapter.health"):
                continue
            if metric.get("unit") != "1":
                raise AssertionError(f"{label}: unexpected gauge unit")
            raw_value = point.get("asInt", point.get("asDouble", point.get("value")))
            value = integer(raw_value, label)
            if value not in (0, 1):
                raise AssertionError(f"{label}: unexpected gauge value")
            if name == "hearth.core.ready":
                if set(labels) != {"hearth.readiness.reason"}:
                    raise AssertionError(f"{label}: unallowlisted readiness gauge labels")
                reason = labels["hearth.readiness.reason"]
                if reason not in ("ready", "not_ready"):
                    raise AssertionError(f"{label}: invalid readiness gauge reason")
                if value != (1 if reason == "ready" else 0):
                    raise AssertionError(f"{label}: readiness gauge disagrees with reason")
                ready.append((labels, value))
            else:
                if set(labels) != {
                        "hearth.adapter.id", "hearth.adapter.health.status"}:
                    raise AssertionError(f"{label}: unallowlisted adapter health labels")
                adapter = labels["hearth.adapter.id"]
                status = labels["hearth.adapter.health.status"]
                if (not isinstance(adapter, str) or not adapter
                        or status not in HEALTH_STATUSES):
                    raise AssertionError(f"{label}: invalid adapter health gauge")
                health.setdefault(adapter, []).append((status, value))
    for adapter, entries in health.items():
        if len(entries) != len(HEALTH_STATUSES):
            raise AssertionError(f"{label}: adapter health gauge is not one-hot")
        values = {}
        for status, value in entries:
            if status in values:
                raise AssertionError(f"{label}: duplicate adapter health status")
            values[status] = value
        if set(values) != set(HEALTH_STATUSES) or sum(values.values()) != 1:
            raise AssertionError(f"{label}: adapter health gauge is not one-hot")
        health[adapter] = values
    return ready, health


def inspect_metric_timestamps(rows, label, window):
    for metric in rows:
        name = metric.get("name")
        for kind in ("sum", "gauge"):
            data = metric.get(kind)
            if not isinstance(data, dict):
                continue
            points = data.get("dataPoints")
            if not isinstance(points, list):
                continue
            for point in points:
                if not isinstance(point, dict):
                    continue
                wall_timestamp(point.get("timeUnixNano"), f"{label} {name} time", window)
                if kind == "sum" or point.get("startTimeUnixNano") is not None:
                    wall_timestamp(
                        point.get("startTimeUnixNano"), f"{label} {name} start", window,
                    )


def has_ready_gauges(rows, label, window):
    ready, health = inspect_gauges(rows, label, window)
    if len(ready) != 1 or ready[0] != ({"hearth.readiness.reason": "ready"}, 1):
        return False
    if any(values.get("healthy") != 1 for values in health.values()):
        return False
    return all(
        health.get(adapter, {}).get("healthy") == 1
        for adapter in REQUIRED_HEALTHY_ADAPTERS
    )


def wait_for_ready_export(collector, marker, deadline, wall_start):
    def observed(requests):
        window = (
            wall_start - WALL_TOLERANCE_NS,
            time.time_ns() + WALL_TOLERANCE_NS,
        )
        for request in requests[marker:]:
            rows = metrics_rows_for_request(request, "metrics")
            if rows is not None and has_ready_gauges(rows, "metrics", window):
                return True
        return False

    collector.wait_for(
        observed, deadline,
        "no pre-shutdown metric export reported ready healthy Adapter gauges",
    )


def check_payload_text(requests, endpoint):
    tokens = (
        endpoint, ENDPOINT_PREFIX, HEADER_VALUE, PROBE_SENTINEL, QUERY_SENTINEL,
        TITLE_SENTINEL, MESSAGE_SENTINEL, HEADER_SENTINEL,
    )
    for request in requests:
        raw = request["body"]
        decoded = raw.decode("utf-8", errors="replace")
        for token in tokens:
            if token in decoded:
                raise AssertionError("exported OTLP payload exposed endpoint, header or request text")
        lowered = decoded.lower()
        for word in ("healthz", "readyz", "://"):
            if word in lowered:
                raise AssertionError("exported OTLP payload exposed probe route or URL text")
        for phrase in RAW_ERROR_PHRASES:
            if phrase.decode() in lowered:
                raise AssertionError("exported OTLP payload exposed raw error text")


def check_export(collector, binary, expected, endpoint, shutdown_marker, window):
    requests = collector.snapshot()
    if not requests:
        raise AssertionError("collector received no OTLP export")
    paths = {
        f"{ENDPOINT_PREFIX}/v1/traces": "traces",
        f"{ENDPOINT_PREFIX}/v1/logs": "logs",
        METRICS_PATH: "metrics",
    }
    by_signal = {"traces": [], "logs": [], "metrics": []}
    metric_request_indices = []
    for index, request in enumerate(requests):
        if request["method"] != "POST":
            raise AssertionError(f"unexpected OTLP method {request['method']!r}")
        signal = paths.get(request["path"])
        if signal is None:
            raise AssertionError("unexpected OTLP path")
        headers = request["headers"]
        if headers.get("authorization") != HEADER_VALUE:
            raise AssertionError("OTLP request missing configured header")
        if headers.get("content-type", "").split(";")[0].strip().lower() != "application/json":
            raise AssertionError("OTLP request is not JSON")
        payload = decode_payload(request, "OTLP")
        by_signal[signal].append(payload)
        if signal == "metrics":
            metric_request_indices.append(index)
    for signal in by_signal:
        if not by_signal[signal]:
            raise AssertionError(f"missing OTLP {signal} export")
    check_payload_text(requests, endpoint)

    specs = (
        ("traces", "resourceSpans", "scopeSpans", "spans"),
        ("logs", "resourceLogs", "scopeLogs", "logRecords"),
        ("metrics", "resourceMetrics", "scopeMetrics", "metrics"),
    )
    resources, records = {}, {}
    for signal, top_key, scope_key, rows_key in specs:
        resources[signal], records[signal] = parse_signal(
            by_signal[signal], top_key, scope_key, rows_key, signal,
        )
    metric_periods = [
        (index, metrics_rows_for_request(requests[index], "metrics"))
        for index in metric_request_indices
    ]
    all_resources = [item for group in resources.values() for item in group]
    names = {item["service.name"] for item in all_resources}
    if names != {binary.name}:
        raise AssertionError(f"unexpected service.name {names!r}")
    versions = {item["service.version"] for item in all_resources}
    if len(versions) != 1 or not VERSION.fullmatch(next(iter(versions))):
        raise AssertionError("sender service.version is missing or inconsistent across signals")
    instances = {item["service.instance.id"] for item in all_resources}
    if len(instances) != 1 or not next(iter(instances)).strip():
        raise AssertionError("sender service.instance.id is missing or inconsistent across signals")
    for item in all_resources:
        if not item["host.name"].strip():
            raise AssertionError("missing host.name")

    spans = []
    for raw in records["traces"]:
        name = raw.get("name")
        trace_id, span_id = raw.get("traceId"), raw.get("spanId")
        parent_id = raw.get("parentSpanId") or ""
        if not isinstance(name, str) or not name:
            raise AssertionError("span missing name")
        if not nonzero_hex(trace_id, HEX32) or not nonzero_hex(span_id, HEX16):
            raise AssertionError("span has missing or zero trace/span ID")
        if parent_id and not nonzero_hex(parent_id, HEX16):
            raise AssertionError("span has invalid parentSpanId")
        start_ns = wall_timestamp(raw.get("startTimeUnixNano"), "span start", window)
        end_ns = wall_timestamp(raw.get("endTimeUnixNano"), "span end", window)
        if end_ns < start_ns:
            raise AssertionError("span ends before it starts")
        attrs = attributes(raw.get("attributes"))
        check_attributes_safe(attrs, "span")
        spans.append({"name": name, "trace_id": trace_id, "span_id": span_id,
                      "parent_id": parent_id, "attrs": attrs})
    if not spans:
        raise AssertionError("no spans exported")

    command_spans = [span for span in spans if COMMAND_ROUTE.fullmatch(str(span["attrs"].get("http.route", "")))]
    if len(command_spans) != 1:
        raise AssertionError("expected one traced Command HTTP route span")
    route_span = command_spans[0]
    route = route_span["attrs"]["http.route"]
    if (route_span["name"] != "POST " + route
            or route_span["attrs"].get("http.request.method") != "POST"
            or integer(route_span["attrs"].get("http.response.status_code"), "route status") != 200):
        raise AssertionError("Command route span labels do not match method, template or status")
    if route_span["trace_id"] != TRACE_ID or route_span["parent_id"] != PARENT_SPAN_ID:
        raise AssertionError("Command route span did not continue the W3C traceparent")

    notification_spans = [
        span for span in spans
        if NOTIFICATION_ROUTE.fullmatch(str(span["attrs"].get("http.route", "")))
    ]
    if len(notification_spans) != 1:
        raise AssertionError("expected one traced Notification HTTP route span")
    notify_span = notification_spans[0]
    notify_route = notify_span["attrs"]["http.route"]
    if (notify_span["name"] != "POST " + notify_route
            or notify_span["attrs"].get("http.request.method") != "POST"
            or integer(notify_span["attrs"].get("http.response.status_code"), "route status") != 201):
        raise AssertionError("Notification route span labels do not match method, template or status")
    for span in spans:
        if any(token in span["name"] for token in (expected["command"]["id"], expected["attempt"]["id"],
                                                   expected["command"]["entity_id"], "healthz", "readyz")):
            raise AssertionError("span name exposed a concrete ID or probe route")

    logs = []
    for raw in records["logs"]:
        attrs = attributes(raw.get("attributes"))
        check_attributes_safe(attrs, "log record")
        trace_id, span_id = raw.get("traceId") or "", raw.get("spanId") or ""
        if trace_id and not nonzero_hex(trace_id, HEX32):
            raise AssertionError("log record has zero or invalid traceId")
        if span_id and not nonzero_hex(span_id, HEX16):
            raise AssertionError("log record has zero or invalid spanId")
        seen_time = False
        for key in ("timeUnixNano", "observedTimeUnixNano"):
            if raw.get(key) is not None:
                wall_timestamp(raw.get(key), f"log record {key}", window)
                seen_time = True
        if not seen_time:
            raise AssertionError("log record missing timestamp")
        logs.append({"attrs": attrs, "trace_id": trace_id, "span_id": span_id})

    def single_event(name):
        found = [record for record in logs if record["attrs"].get("event") == name]
        if len(found) != 1:
            raise AssertionError(f"expected one {name} event, got {len(found)}")
        record = found[0]
        if not nonzero_hex(record["trace_id"], HEX32) or not nonzero_hex(record["span_id"], HEX16):
            raise AssertionError(f"{name} event missing nonzero trace/span ID")
        return record

    def check_completion_correlation(record, event_name, span_name, span_attrs, request_span):
        if record["trace_id"] != request_span["trace_id"]:
            raise AssertionError(f"{event_name} event trace does not match its HTTP request")
        matches = [
            span for span in spans
            if span["trace_id"] == record["trace_id"]
            and span["span_id"] == record["span_id"]
        ]
        if len(matches) != 1:
            raise AssertionError(f"{event_name} event does not identify one completion span")
        span = matches[0]
        if span["name"] != span_name:
            raise AssertionError(f"{event_name} event identifies a non-completion span")
        if span["attrs"] != span_attrs:
            raise AssertionError(f"{event_name} completion span attributes do not match")
        if span["trace_id"] != request_span["trace_id"]:
            raise AssertionError(f"{event_name} completion span is on another trace")
        if span["parent_id"] != request_span["span_id"]:
            raise AssertionError(
                f"{event_name} completion span is not a direct child of its HTTP request"
            )
        return span

    command_event = single_event("command.completed")
    command = expected["command"]
    wanted = {"event", "command_id", "entity_id", "status", "duration_ms"}
    if command["failure_code"] is not None:
        wanted.add("failure_code")
    if set(command_event["attrs"]) != wanted:
        raise AssertionError("command.completed exposed unallowlisted fields")
    attrs = command_event["attrs"]
    if (attrs["command_id"] != command["id"] or attrs["entity_id"] != command["entity_id"]
            or attrs["status"] != command["status"]):
        raise AssertionError("command.completed does not match the durable Command")
    if (command["failure_code"] is not None
            and attrs.get("failure_code") != command["failure_code"]) or integer(
                attrs.get("duration_ms"), "duration_ms") < 0:
        raise AssertionError("command.completed failure code or duration mismatch")
    check_completion_correlation(
        command_event, "command.completed", "devices.execute_command",
        {"hearth.command.id": command["id"], "hearth.entity.id": command["entity_id"]},
        route_span,
    )

    attempt_event = single_event("notification.attempt_completed")
    attempt = expected["attempt"]
    wanted = {"event", "attempt_id", "status", "duration_ms"}
    if attempt["reason_code"]:
        wanted.add("reason_code")
    if set(attempt_event["attrs"]) != wanted:
        raise AssertionError("notification.attempt_completed exposed unallowlisted fields")
    attrs = attempt_event["attrs"]
    if (attrs["attempt_id"] != attempt["id"] or attrs["status"] != attempt["status"]
            or integer(attrs.get("duration_ms"), "duration_ms") < 0):
        raise AssertionError("notification.attempt_completed does not match the durable Attempt")
    if attempt["reason_code"] and attrs.get("reason_code") != attempt["reason_code"]:
        raise AssertionError("notification.attempt_completed reason mismatch")
    check_completion_correlation(
        attempt_event, "notification.attempt_completed", "notifications.attempt",
        {"hearth.notification.attempt.id": attempt["id"]},
        notify_span,
    )

    def check_counter(name, unit, expected_attrs, expected_value):
        observations = []
        for metric in records["metrics"]:
            if metric.get("name") != name:
                continue
            if metric.get("unit") != unit:
                raise AssertionError(f"{name}: unexpected unit")
            sum_data = metric.get("sum")
            if not isinstance(sum_data, dict):
                raise AssertionError(f"{name}: missing sum")
            if sum_data.get("aggregationTemporality") not in (2, "2", "AGGREGATION_TEMPORALITY_CUMULATIVE"):
                raise AssertionError(f"{name}: not a cumulative counter")
            if sum_data.get("isMonotonic") is False:
                raise AssertionError(f"{name}: counter is not monotonic")
            data_points = sum_data.get("dataPoints")
            if not isinstance(data_points, list) or not data_points:
                raise AssertionError(f"{name}: no data points")
            for point in data_points:
                if not isinstance(point, dict):
                    raise AssertionError(f"{name}: invalid data point")
                wall_timestamp(point.get("timeUnixNano"), f"{name} time", window)
                wall_timestamp(point.get("startTimeUnixNano"), f"{name} start", window)
                labels = attributes(point.get("attributes"))
                check_attributes_safe(labels, name)
                raw_value = point.get("asInt", point.get("asDouble", point.get("value")))
                value = integer(raw_value, name)
                if value < 0:
                    raise AssertionError(f"{name}: negative counter value")
                if labels != expected_attrs:
                    raise AssertionError(f"{name}: unallowlisted labels")
                observations.append(value)
        if not observations:
            raise AssertionError(f"missing {name} counter")
        for previous, value in zip(observations, observations[1:]):
            if value < previous:
                raise AssertionError(f"{name}: cumulative counter decreased across exports")
        if observations[-1] != expected_value:
            raise AssertionError(
                f"{name}: expected cumulative count {expected_value}, got {observations[-1]}"
            )

    check_counter("hearth.commands", "{command}",
                  {"hearth.status": command["status"]}, 1)
    check_counter("hearth.notification.attempts", "{attempt}",
                  {"hearth.status": attempt["status"]}, 1)
    for _, rows in metric_periods:
        inspect_metric_timestamps(rows, "metrics", window)
        inspect_gauges(rows, "metrics", window)
    pre_shutdown = [rows for index, rows in metric_periods if index < shutdown_marker]
    if not any(has_ready_gauges(rows, "metrics", window) for rows in pre_shutdown):
        raise AssertionError(
            "missing pre-shutdown metric export with ready healthy Adapter gauges"
        )
    final_index, final_rows = metric_periods[-1]
    if final_index < shutdown_marker:
        raise AssertionError("missing final shutdown metric flush")
    final_ready, _ = inspect_gauges(final_rows, "shutdown metrics", window)
    if len(final_ready) != 1 or final_ready[0] != (
            {"hearth.readiness.reason": "not_ready"}, 0):
        raise AssertionError("final shutdown metric flush did not report not-ready")


def enabled_flow(binary, root):
    with Collector("normal") as collector:
        env = {
            "OTEL_EXPORTER_OTLP_ENDPOINT": collector.endpoint,
            "OTEL_EXPORTER_OTLP_HEADERS": f"authorization={HEADER_VALUE}",
            "OTEL_METRIC_EXPORT_INTERVAL": "500",
        }
        wall_start = time.time_ns()
        with running(binary, root / "enabled", env) as session:
            deadline = time.monotonic() + 10
            probes(session.port, deadline)
            power, _ = lifecycle.simulator_ready(session.port, deadline)
            destination_id = destination(session.port, deadline)
            command = perform_command(session.port, power["id"], deadline)
            attempt = perform_notification(session.port, destination_id, deadline)
            # Observe committed replies, then wait on Collector's Condition for
            # a periodic metric export rather than using exported timestamps.
            committed = collector.mark()
            wait_for_ready_export(collector, committed, deadline, wall_start)
            shutdown_marker = collector.mark()
            session.stop(signal.SIGTERM, timeout=WATCHDOG)
            output = session.output()
            expected = durable(session.database, command["id"], power["id"], attempt["id"])
        wall_end = time.time_ns()
        check_output_safe("enabled", output, collector.endpoint)
        window = (
            wall_start - WALL_TOLERANCE_NS,
            wall_end + WALL_TOLERANCE_NS,
        )
        check_export(collector, binary, expected, collector.endpoint,
                     shutdown_marker, window)


def disabled_flow(binary, root, label, env_for):
    with Collector("normal") as collector:
        with running(binary, root / label, env_for(collector)) as session:
            deadline = time.monotonic() + 10
            probes(session.port, deadline)
            power, _ = lifecycle.simulator_ready(session.port, deadline)
            command = perform_command(session.port, power["id"], deadline)
            session.stop(signal.SIGTERM, timeout=WATCHDOG)
            output = session.output()
            durable(session.database, command["id"], power["id"])
        check_output_safe(label, output, collector.endpoint)
        if collector.snapshot():
            raise AssertionError(f"{label}: exported telemetry while disabled")
        if b"telemetry.enabled" in output.lower():
            raise AssertionError(f"{label}: installed telemetry while disabled")


def stalled_flow(binary, root):
    with Collector("stall") as collector:
        env = {
            "OTEL_EXPORTER_OTLP_ENDPOINT": collector.endpoint,
            "OTEL_EXPORTER_OTLP_HEADERS": f"authorization={HEADER_VALUE}",
            "OTEL_METRIC_EXPORT_INTERVAL": "500",
        }
        with running(binary, root / "stalled", env) as session:
            deadline = time.monotonic() + WATCHDOG
            try:
                arrived = collector.arrived.wait(timeout=remaining(deadline))
            except TimeoutError:
                arrived = False
            if not arrived or collector.responded.is_set():
                raise AssertionError("no export reached the stalled collector")
            probes(session.port, deadline)
            page = lifecycle.document(session.port, "/v1/entities?units=canonical", deadline)
            if not isinstance(page.get("items"), list):
                raise AssertionError("API inventory unavailable during stalled export")
            power, _ = lifecycle.simulator_ready(session.port, deadline)
            perform_command(session.port, power["id"], deadline)
            if collector.responded.is_set():
                raise AssertionError("stalled collector unexpectedly replied")
            session.stop(signal.SIGTERM, timeout=STALL_WATCHDOG)
            if collector.responded.is_set():
                raise AssertionError("stalled collector replied before process exit")
            output = session.output()
            if not collector.snapshot():
                raise AssertionError("stalled collector received no request")
        check_output_safe("stalled", output, collector.endpoint)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    args = parser.parse_args()
    binary = args.binary.absolute()
    if not binary.is_file():
        parser.error("binary must be a file")
    with tempfile.TemporaryDirectory(prefix="hearth-d9-telemetry-") as directory:
        root = Path(directory).resolve()
        enabled_flow(binary, root)
        disabled_flow(binary, root, "disabled", lambda collector: {})
        disabled_flow(binary, root, "sdk-disabled", lambda collector: {
            "OTEL_EXPORTER_OTLP_ENDPOINT": collector.endpoint,
            "OTEL_EXPORTER_OTLP_HEADERS": f"authorization={HEADER_VALUE}",
            "OTEL_SDK_DISABLED": "true",
        })
        stalled_flow(binary, root)
    print("Telemetry export checks passed")


if __name__ == "__main__":
    main()
