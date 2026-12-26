"""Exercise stateless MCP calls against the public simulator release."""

import argparse
from itertools import count
import json
from pathlib import Path
import signal
import socket
import tempfile

import lifecycle
from public_contracts import SSE, check_mcp, client, expect


def run_simulator(case, probe, after_stop=None, *, adapters=lifecycle.SIMULATOR):
    parser = argparse.ArgumentParser(description=case)
    parser.add_argument("binary", type=Path)
    binary = parser.parse_args().binary.resolve(strict=True)
    with tempfile.TemporaryDirectory(prefix="hearth-roundtrip-") as directory:
        root = Path(directory).resolve()
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        config = root / "hearthd.yaml"
        config.write_text(
            f"http_addr: 127.0.0.1:{port}\n"
            f"sqlite_path: {root / 'hearthd.db'}\n"
            "household_timezone: UTC\n"
            f"{adapters}"
            "agent:\n"
            "  base_url: https://127.0.0.1:1\n"
            "  starter_questions: {enabled: false}\n"
        )
        result, stderr = lifecycle.run(case, binary, config, "--create", port=port,
                                       stop=signal.SIGTERM, simulator=probe)
        if after_stop:
            after_stop(root / "hearthd.db", result, stderr)


def tool_client(fetch):
    ids = count(100)

    def call(name, /, **arguments):
        envelope = {"jsonrpc": "2.0", "id": next(ids)}
        request = dict(envelope, method="tools/call", params={"name": name, "arguments": arguments})
        headers, body = fetch("POST", "/mcp", 200, "text/event-stream",
                              {"Accept": "application/json, text/event-stream",
                               "Content-Type": "application/json"},
                              json.dumps(request), name)
        expect(name, headers.get("Mcp-Session-Id"), None)
        if not body.startswith(SSE) or not body.endswith("\n\n") or body.count("\n") != 3:
            raise AssertionError(f"{name}: expected one complete SSE message")
        message = json.loads(body[len(SSE):-2])
        result = message.pop("result", None)
        expect(name, message, envelope)
        expect(name, result.get("isError", False), False)
        text, = result["content"]
        expect(name, text["type"], "text")
        expect(name, json.loads(text["text"]), result["structuredContent"])
        return result["structuredContent"]

    return call


def adapters(call, get):
    summary, = call("list_adapters")["items"]
    expect("MCP summary", summary["adapter_id"], "sim")
    detail = call("get_adapter", adapter_id=summary["adapter_id"])
    http_summary, = get("/v1/adapters")["items"]
    http = get("/v1/adapters/sim")
    for item, key, other in ((summary, "adapter_id", "id"), (detail, "adapter_id", "id"),
                             (http_summary, "id", "adapter_id"), (http, "id", "adapter_id")):
        expect("Adapter identity", item[key], "sim")
        expect("wrong identity field", other in item, False)
        expect("health", item["health"]["status"], detail["health"]["status"])
        for field in ("last_heartbeat_at", "lease_expires_at"):
            if field in json.dumps(item):
                raise AssertionError(f"obsolete runtime field: {field}")
    runtime = http["health"]["runtime"]
    fields = ["software_name", "software_version", "status"]
    expect("HTTP runtime fields", sorted(runtime), sorted(fields + ["id", "claimed_at"]))
    expect("runtime online", runtime["status"], "online")
    if not all(runtime.values()):
        raise AssertionError("missing runtime evidence")
    expect("MCP runtime", detail["health"]["runtime"], {k: runtime[k] for k in fields})


def verify(port, deadline):
    fetch = client(port, deadline)
    # Includes a pre-initialize tools/list, catalog digest and wrong methods.
    check_mcp(fetch)
    call = tool_client(fetch)
    power, _ = lifecycle.simulator_ready(port, deadline)
    adapters(call, lambda path: lifecycle.document(port, path, deadline))
    entity = power["id"]
    device = power["device_id"]
    expect("initial power", power["state"]["value"], True)
    label = call("create_label", kind="area", name="Workshop")
    area = {"label_id": label["label_id"], "name": "Workshop"}
    expect("area", label, dict(area, kind="area"))
    updated = call("update_device", device_id=device, name_override="Bench", area_id=area["label_id"])
    expect("Device", [updated["device_id"], updated["name"], updated["area"]], [device, "Bench", area])
    edited = call("update_entity", entity_id=entity, name_override="Bench power", enabled=True)
    inherited = dict(area, source="device")
    expect("Entity", [edited["entity_id"], edited["name"], edited["area"]],
           [entity, "Bench power", inherited])

    command = {"entity_id": entity, "operation": "set", "parameters": {"value": False}}
    receipt = call("execute_entity_command", **command)
    observation = receipt["observation_id"]
    if not observation or observation == power["state"]["observation_id"]:
        raise AssertionError("expected a new power Observation")
    expect("Command outcome", [receipt["status"], receipt["value"]], ["satisfied", False])
    record = call("get_command", command_id=receipt["command_id"])
    expected = dict(command, status="satisfied", command_id=receipt["command_id"],
                    outcome_observation_id=observation)
    expect("stored Command", {k: record[k] for k in expected}, expected)
    current = call("get_entity", entity_id=entity, units="canonical")
    expect("persisted area", current["area"], inherited)
    http = lifecycle.simulator_entities(port, deadline)[power["type"]]
    for item, key in ((current, "entity_id"), (http, "id")):
        expect("Entity read-back", [item[key], item["device_id"], item["name"],
                                    item["state"]["value"], item["state"]["observation_id"]],
               [entity, device, "Bench power", False, observation])


if __name__ == "__main__":
    import mcp_batch
    import mcp_disconnect

    run_simulator(__doc__, verify)
    mcp_batch.run(run_simulator)
    run_simulator("lost MCP stream", mcp_disconnect.verify, mcp_disconnect.durable,
                  adapters=mcp_disconnect.ADAPTERS)
