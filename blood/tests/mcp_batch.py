"""Check public MCP batches with a fresh simulator per protocol version."""

from contextlib import closing
from functools import partial
import json
import sqlite3

import lifecycle
from public_contracts import SSE, client, expect


PING = {"jsonrpc": "2.0", "method": "ping", "id": 6}
NOTE = {"jsonrpc": "2.0", "method": "notifications/initialized"}


def tool(identifier, name, **arguments):
    return {"jsonrpc": "2.0", "id": identifier, "method": "tools/call",
            "params": {"name": name, "arguments": arguments}}


def post(fetch, version, batch, status, expected):
    headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
    if version:
        headers["MCP-Protocol-Version"] = version
    media = {200: "text/event-stream", 202: None, 400: "text/plain; charset=utf-8"}
    label = f"batch {version or 'unversioned'} {status}"
    response, body = fetch("POST", "/mcp", status, media[status], headers, json.dumps(batch), label)
    expect(label, response.get("Mcp-Session-Id"), None)
    if status != 200:
        expect(label, body, expected)
        return

    *frames, tail = body.split("\n\n")
    expect(label, tail, "")
    expect(label, len(frames), len(expected))
    replies = {}
    for frame in frames:
        if not frame.startswith(SSE) or frame.count("\n") != 1:
            raise AssertionError(f"{label}: invalid SSE message")
        message = json.loads(frame[len(SSE):])
        expect(label, message.pop("jsonrpc"), "2.0")
        replies[message.pop("id")] = message
    expect(label, sorted(map(json.dumps, replies)), sorted(map(json.dumps, expected)))
    return replies


def verify(port, deadline, *, version):
    fetch = client(port, deadline)
    power, _ = lifecycle.simulator_ready(port, deadline)
    entity = power["id"]
    expect("initial power", power["state"]["value"], True)
    execute = tool("set", "execute_entity_command", entity_id=entity,
                   operation="set", parameters={"value": False})

    # An actionable prefix must survive validation of the entire batch before dispatch.
    post(fetch, version, [execute, dict(PING, jsonrpc="1.0")], 400,
         'malformed payload: invalid message version tag "1.0"; expected "2.0"\n')
    post(fetch, version, [execute, dict(NOTE, id=4)], 400,
         'invalid request: unexpected id for "notifications/initialized"\n')
    for forbidden in ("2025-06-18", "2025-11-25"):
        post(fetch, forbidden, [execute, PING], 400,
             f"JSON-RPC batching is not supported in 2025-06-18 and later (request version: {forbidden})\n")
    expect("rejected Commands", lifecycle.document(port, "/v1/commands", deadline)["items"], [])
    expect("unchanged power", lifecycle.simulator_entities(port, deadline)[power["type"]]["state"],
           power["state"])

    post(fetch, version, [NOTE, NOTE], 202, "")
    expect("duplicate ping", post(fetch, version, [PING, PING], 200, [6])[6], {"result": {}})
    batch = [NOTE, PING, execute, tool("read", "list_adapters"), tool(7, "missing")]
    replies = post(fetch, version, batch, 200, [6, "set", "read", 7])
    expect("ping", replies[6], {"result": {}})
    expect("unknown tool", replies[7], {"error": {"code": -32602, "message": 'unknown tool "missing"'}})
    for key in ("read", "set"):
        expect(key, list(replies[key]), ["result"])
        result = replies[key]["result"]
        expect(key, result.get("isError", False), False)
        text, = result["content"]
        expect(key, json.loads(text["text"]), result["structuredContent"])
    adapter, = replies["read"]["result"]["structuredContent"]["items"]
    expect("Adapter", adapter["adapter_id"], "sim")
    receipt = replies["set"]["result"]["structuredContent"]
    observation = receipt["observation_id"]
    if not observation or observation == power["state"]["observation_id"]:
        raise AssertionError("missing new power Observation")
    expect("Command outcome", [receipt["status"], receipt["value"]], ["satisfied", False])
    state = lifecycle.simulator_entities(port, deadline)[power["type"]]["state"]
    expect("projected power", [state["value"], state["observation_id"]], [False, observation])
    return dict(id=receipt["command_id"], entity_id=entity, status="satisfied",
                outcome_observation_id=observation)


def durable(path, command, stderr):
    lifecycle.check_completions("MCP batch", stderr, [command])
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute("""
            SELECT c.id, c.entity_id, c.status, c.operation, o.observation_id
            FROM commands c LEFT JOIN observations o
              ON o.observation_id=c.outcome_observation_id AND o.entity_id=c.entity_id
              AND o.runtime_id=c.runtime_id AND o.adapter_id=c.adapter_id
              AND c.requested_at <= o.adapter_received_at AND o.observed_at <= c.completed_at
        """).fetchall()
        expect("durable batch Command", rows, [(command["id"], command["entity_id"],
               command["status"], "set", command["outcome_observation_id"])])


def run(run_simulator):
    for version in (None, "2024-11-05", "2025-03-26"):
        run_simulator(f"MCP batch {version or 'unversioned'}", partial(verify, version=version), durable)


if __name__ == "__main__":
    from tool_roundtrip import run_simulator

    run(run_simulator)
