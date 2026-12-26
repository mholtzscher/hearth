"""Public packaged Zigbee2MQTT journey. The isolated provider runner owns the watchdog."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from http.client import HTTPConnection
import json

from household import fields, host, inline, items, request, wait_ready
from providers import require
from zigbee_peer import A, B, BASE, BROKER, bridge


ADAPTER = "zigbee-main"
REASON = "adapter.hearth-adapter-zigbee2mqtt."
TARGET = {"x": 4000, "y": 2000}
COLOR = {"x": 0.4, "y": 0.2}


def _health(status, reason=None):
    while True:
        health = request("adapters/" + ADAPTER)["health"]
        if health["status"] == status and (
                not reason or health["reason"]["code"] == REASON + reason):
            return
        require(health["status"] != "healthy", "unsafe bridge accepted")


def _bindings():
    devices = items("devices")
    routes = {row["id"]: row["adapter_name"] for row in devices}
    require(len(devices) == len(routes) == 2 and set(routes.values()) == {A, B},
            "one Device per IEEE")
    for row in devices:
        fields(row, kind="light")
    expected = {(A, "Power"): "power", (B, "Power"): "power",
                (A, "Color XY"): "colorxy", (A, "Color Mode"): "colormode"}
    result = {}
    for row in items("entities", units="canonical"):
        key = routes[row["device_id"]], row["adapter_name"]
        fields(row, adapter_id=ADAPTER, enabled=True, type=f"hearth.{expected[key]}/v1")
        require(key not in result, "duplicate binding")
        result[key] = row["id"]
    require(result.keys() == expected.keys() and len(set(result.values())) == 4,
            "distinct Entity bindings")
    return routes, result


def _entity(entity):
    return request(f"entities/{entity}")


def _history(entity):
    return items(f"entities/{entity}/state/history", disposition="all")


def _state(entity, value):
    while True:
        row = _entity(entity)
        if row["state"] and row["state"]["canonical"] == value:
            fields(row["state"], canonical=value)
            return row


def _discover(peer):
    _health("unhealthy", "incompatible_configuration")
    require(not items("devices") and not items("entities"), "optimistic discovery")
    peer.info({})
    _health("unhealthy", "invalid_inventory")
    require(not items("entities"), "optimism defaulted")
    peer.info(dict(optimistic=False))
    _health("healthy")
    routes, ids = _bindings()
    for route in (A, B):
        peer.report(route, state="OFF")
        _state(ids[route, "Power"], False)
    for entity in ids.values():
        fields(_entity(entity)["availability"], status="unknown")
    for route in (A, B):
        peer.report(route + "/availability", state="online")
        for (owner, _), entity in ids.items():
            if owner == route:
                while _entity(entity)["availability"]["status"] == "unknown":
                    pass
                fields(_entity(entity)["availability"], status="available", source="entity_report")
            elif route == A:
                fields(_entity(entity)["availability"], status="unknown")
    return routes, ids


def _post(entity, params):
    body = json.dumps(dict(operation="set", parameters=params))
    with closing(HTTPConnection("hearthd", 8080, timeout=15)) as conn:
        conn.request("POST", f"/v1/entities/{entity}/commands", body,
                     {"Content-Type": "application/json"})
        response = conn.getresponse()
        require(response.status == 200, "Command HTTP status")
        return json.load(response)


def _pending(entity, status):
    while True:
        rows = items(f"entities/{entity}/commands")
        if rows:
            row, = rows
            if status == "accepted" and row["status"] == "requested":
                continue
            fields(row, entity_id=entity, status=status)
            require(not row.get("completed_at") and not row.get("outcome_observation_id"),
                    "premature Command outcome")
            return row["id"]


def _proof(entity, command, params, expected, reply):
    fields(reply, command_id=command, status="satisfied", value=expected)
    obs = reply["observation_id"]
    require(obs.startswith("obs_") and command.startswith("cmd_"), "Command linkage")
    record = request("commands/" + command)
    fields(record, id=command, entity_id=entity, operation="set", parameters=params,
           status="satisfied", outcome_observation_id=obs)
    require(record["accepted_at"] and record["completed_at"] and not record.get("failure_code"),
            "missing Command lifecycle")
    listed, = items(f"entities/{entity}/commands")
    fields(record, **listed)
    # Entity detail wraps quantity leaves; Command results and history keep raw values.
    canonical = expected
    if params == TARGET:
        canonical = dict(active=True, **{
            axis: {"value": expected[axis], "unit": "10*-4"} for axis in ("x", "y")
        })
    fields(_entity(entity)["state"], observation_id=obs, canonical=canonical)
    history = _history(entity)
    fields(history[0], disposition="applied", observation_id=obs, value=expected)
    return record, history


def _exercise(peer, ids, pool):
    xy, mode = ids[A, "Color XY"], ids[A, "Color Mode"]
    desk, hall = ids[A, "Power"], ids[B, "Power"]
    first = pool.submit(_post, xy, TARGET)
    peer.expect(f"{BASE}/{A}/set", {"color": COLOR})
    color_id = _pending(xy, "accepted")

    # Changing power proves receipt of each partial report independently.
    peer.report(A, color=COLOR, state="ON")
    _state(desk, True)
    fields(_entity(xy), state=None)
    peer.report(A, color_mode="xy", state="OFF")
    _state(desk, False)
    _state(mode, "xy")
    require(not _history(xy), "assembled XY across reports")

    on = {"value": True}
    second = pool.submit(_post, desk, on)
    desk_id = _pending(desk, "requested")
    third = pool.submit(_post, hall, on)
    peer.expect(f"{BASE}/{B}/set", {"state": "ON"})
    hall_id = _pending(hall, "accepted")
    peer.report(B, state="ON")
    hall_proof = _proof(hall, hall_id, on, True, third.result())
    require(_pending(xy, "accepted") == color_id and _pending(desk, "requested") == desk_id,
            "same-Device Commands advanced early")
    require(not first.done() and not second.done() and not _history(xy), "early completion")
    fields(_entity(xy), state=None)
    peer.barrier("hall-complete")

    peer.report(A, color=COLOR, color_mode="xy")
    peer.expect(f"{BASE}/{A}", dict(color=COLOR, color_mode="xy"))
    peer.expect(f"{BASE}/{A}/set", {"state": "ON"})
    require(_pending(desk, "accepted") == desk_id, "queued Command replaced")
    peer.report(A, state="ON")
    color_proof = _proof(xy, color_id, TARGET, dict(active=True, **TARGET), first.result())
    desk_proof = _proof(desk, desk_id, on, True, second.result())
    proofs = [color_proof, desk_proof, hall_proof]
    for (_, history), values in zip(proofs, [[dict(active=True, **TARGET)],
                                             [True, False, True, False], [True, False]]):
        require([row["value"] for row in history] == values, "unexpected State history")
    require(len({record["outcome_observation_id"] for record, _ in proofs}) == 3,
            "shared Command evidence")
    return proofs


def journey(case):
    require(case == "zigbee", "unexpected case")
    with bridge() as peer:
        inline("zigbee", "zigbee2mqtt", ADAPTER, f"""\
      mqtt:
        url: mqtt://{BROKER}:1883
        base_topic: {BASE}
""")
        host("START create")
        wait_ready()
        bindings = _discover(peer)
        with ThreadPoolExecutor(max_workers=3) as pool:
            proofs = _exercise(peer, bindings[1], pool)
        host("STOP")
        host("START existing")
        wait_ready()
        _health("healthy")
        require(_bindings() == bindings, "changed canonical bindings")
        require(len(items("commands")) == 3, "lost or repeated Command")
        for record, history in proofs:
            require(request("commands/" + record["id"]) == record, "changed durable Command")
            require(_history(record["entity_id"]) == history, "changed durable evidence")
        host("STOP")
