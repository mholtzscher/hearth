"""Hold startup recovery at committed Notification Attempt telemetry."""

from contextlib import closing
import socket
import sqlite3


def seed(path, destination):
    ids = [f"ntf_01950000-0000-7000-8000-{i:012d}" for i in range(192)]
    with closing(sqlite3.connect(path)) as db, db:
        db.execute("PRAGMA foreign_keys=ON")
        inserted = db.executemany("""
            INSERT INTO notification_attempts(id,destination_id,destination_name,adapter_id,
                local_key,runtime_id,title,message,started_at,deadline)
            SELECT ?,id,name,adapter_id,local_key,runtime_id,'Probe','Synthetic alert',
                   strftime('%Y-%m-%dT%H:%M:%f000000Z','now'),
                   strftime('%Y-%m-%dT%H:%M:%f000000Z','now','+10 seconds')
            FROM notification_destinations WHERE id=?
        """, ((item, destination) for item in ids))
        if inserted.rowcount != len(ids):
            raise AssertionError("missing synthetic destination")
    return [dict(event="notification.attempt_completed", attempt_id=item,
                 status="unknown", reason_code="core_restarted") for item in ids]


def bounded_stderr(stack):
    reader, writer = socket.socketpair()
    stack.enter_context(reader)
    stack.enter_context(writer)
    writer.setsockopt(socket.SOL_SOCKET, socket.SO_SNDBUF, 4096)
    reader.setsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF, 4096)
    # Even with buffer doubling and reading the first line, 192 completion
    # lines (>140 bytes each) cannot fit until the selector resumes draining.
    if (writer.getsockopt(socket.SOL_SOCKET, socket.SO_SNDBUF)
            + reader.getsockopt(socket.SOL_SOCKET, socket.SO_RCVBUF) > 16384):
        raise AssertionError("stderr capacity exceeds fixture budget")
    return reader, writer


def blocked(document, port, deadline):
    if document(port, "/healthz", deadline) != {"status": "ok"}:
        raise AssertionError("not live during recovery")
    if document(port, "/readyz", deadline, 503) != {"status": "not_ready"}:
        raise AssertionError("unexpected readiness during recovery")
    if document(port, "/v1/notifications", deadline, 503) != {
        "title": "Service Unavailable", "status": 503, "detail": "startup in progress",
    }:
        raise AssertionError("ordinary route admitted during recovery")


def check(path, expected):
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute("""
            SELECT id,outcome,reason_code,completed_at IS NOT NULL,receipt
            FROM notification_attempts ORDER BY id
        """).fetchall()
        if rows != [(item["attempt_id"], "unknown", "core_restarted", 1, "") for item in expected]:
            raise AssertionError("unexpected replay or missing interrupted attempt")
