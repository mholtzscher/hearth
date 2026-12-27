"""Disconnect a batch caller while a scripted Function is held."""

from contextlib import closing
import http.client
import json
import socket
import sqlite3
import struct

import lifecycle
from mcp_batch import PING, post, tool
from public_contracts import SSE, client, expect
from simulation_controls import FUNCTIONS, HEALTHY, PENDING, fields, identity, require
from simulator_journey import Client


ADAPTERS = lifecycle.SIMULATOR + """  - kind: simulator
    adapter_id: sim-healthy
    settings:
      functions:
        - key: hold
          description: Wait for release
          timeout_ms: 30000
          input_schema: {type: object}
          output_schema: {type: object}
          hold: true
"""


def verify(port, deadline):
    api = Client(port, deadline)
    power, _ = lifecycle.simulator_ready(port, deadline)
    expect("initial power", power["state"]["value"], True)
    while not any(a["id"] == HEALTHY and a["health"]["status"] == "healthy" for a in api.items("adapters")):
        lifecycle.remaining(deadline)
    while not (catalog := api.items(FUNCTIONS)):
        lifecycle.remaining(deadline)
    descriptor, = catalog
    fields(descriptor, function_key="hold", callable=True)
    args = dict(adapter_id=HEALTHY, function_key="hold",
                catalog_revision=descriptor["catalog_revision"], arguments={"test": True})
    command = dict(entity_id=power["id"], operation="set")
    batch = [tool(1, "execute_entity_command", **command, parameters={"value": False}),
             tool(2, "invoke_adapter_function", **args),
             tool(3, "execute_entity_command", **command, parameters={"value": True})]
    headers = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
               "MCP-Protocol-Version": "2025-03-26"}
    with closing(http.client.HTTPConnection("127.0.0.1", port,
                                            timeout=lifecycle.remaining(deadline))) as conn:
        conn.request("POST", "/mcp", json.dumps(batch), headers)
        with conn.getresponse() as stream:
            expect("batch stream", stream.status, 200)
            expect("prefix", stream.read(len(SSE)).decode(), SSE)
            first = json.loads(stream.readline())
            expect("frame end", stream.readline().decode(), "\n")
            fields(first, id=1, jsonrpc="2.0")
            receipt = first["result"]["structuredContent"]
            fields(receipt, status="satisfied", value=False)
            while not (pending := api(PENDING)):
                lifecycle.remaining(deadline)
            captured, = pending
            fields(captured, adapter_id=HEALTHY)
            invocation = identity(captured["invocation_id"], "afi")
            detail = "adapter-function-invocations/" + invocation
            fields(api(detail), id=invocation, status="running", completed_at=None, **args)
            # Closing both owners with zero linger sends a TCP reset before the next request.
            conn.sock.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))

    fetch = client(port, deadline)
    replies = post(fetch, "2025-03-26", [PING, tool(7, "list_adapters")], 200, [6, 7])
    expect("independent ping", replies[6], {"result": {}})
    adapters = replies[7]["result"]["structuredContent"]["items"]
    expect("independent metadata", sorted(a["adapter_id"] for a in adapters), ["sim", HEALTHY])
    prefix, = api.items("commands")
    fields(prefix, id=receipt["command_id"], status="satisfied", **command,
           parameters={"value": False}, outcome_observation_id=receipt["observation_id"])
    expect("still captured", api(PENDING), pending)
    fields(api(detail), status="running", completed_at=None)
    api(f"{PENDING}/{invocation}/release", "POST", status=204)
    while (result := api(detail))["status"] == "running":
        lifecycle.remaining(deadline)
    fields(result, id=invocation, status="succeeded", result={}, **args)
    require(result["completed_at"], "missing Function completion")
    expect("released", api(PENDING), [])
    expect("only prefix admitted", api.items("commands"), [prefix])
    state = lifecycle.simulator_entities(port, deadline)[power["type"]]["state"]
    fields(state, value=False, observation_id=receipt["observation_id"])
    return prefix, invocation


def durable(path, result, stderr):
    prefix, invocation = result
    lifecycle.check_completions("lost MCP stream", stderr, [prefix], [
        dict(event="function.invocation_completed", invocation_id=invocation, status="succeeded")
    ])
    with closing(sqlite3.connect(path.as_uri() + "?mode=ro", uri=True)) as db:
        rows = db.execute("""
            SELECT id, adapter_id, function_key, status, result_json, completed_at IS NOT NULL
            FROM adapter_function_invocations
        """).fetchall()
        expect("one completed Invocation", rows, [(invocation, HEALTHY, "hold", "succeeded", "{}", 1)])
        rows = db.execute("""
            SELECT c.id, c.status, o.observation_id FROM commands c LEFT JOIN observations o
              ON o.observation_id=c.outcome_observation_id AND o.entity_id=c.entity_id
              AND o.runtime_id=c.runtime_id AND o.adapter_id=c.adapter_id
        """).fetchall()
        expect("only prefix persisted", rows, [(prefix["id"], "satisfied", prefix["outcome_observation_id"])])
