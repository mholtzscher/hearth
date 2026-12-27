"""Public Levoit journey for the isolated Linux package fixture."""
from concurrent.futures import ThreadPoolExecutor
from contextlib import closing
from http.client import HTTPConnection
import json

from household import credential, fields, host, inline, items, request, wait_ready
from levoit_peer import CREDENTIALS, provider
from providers import require


ADAPTER = "levoit-main"
COMMAND = dict(operation="set", parameters=dict(value=True))


def _snapshot(pm):
    expected = {"Power": False, "Mode": "manual", "Manual fan level": "2", "Display": True,
                "Child lock": False, "PM2.5": pm, "Filter life": 80}
    while True:
        rows = items("entities", units="canonical")
        entities = {row["adapter_name"]: row for row in rows}
        if len(rows) < 7:
            continue
        require(len(rows) == 7 and entities.keys() == expected.keys(), "purifier registration")
        available = True
        for row in rows:
            availability = row["availability"]
            require(isinstance(availability, dict), "invalid availability")
            status = availability.get("status")
            require(isinstance(status, str), "invalid availability status")
            if status == "available":
                require("reason" not in availability, "available availability reason")
            else:
                # Registration starts unknown while awaiting the first report.
                require(status == "unknown", "unexpected availability status")
                reason = availability.get("reason")
                require(isinstance(reason, dict), "invalid availability reason")
                fields(reason, code="hearth.awaiting_entity_report")
                available = False
        ready = (all(row["state"] for row in rows)
                 and entities["PM2.5"]["state"]["value"] == pm
                 and entities["Power"]["state"]["value"] is False)
        if ready and available:
            break
    device, = items("devices")
    fields(device, adapter_name="Study", kind="air-purifier")
    for name, row in entities.items():
        fields(row, adapter_id=ADAPTER, device_id=device["id"])
        fields(row["availability"], status="available")
        fields(row["state"], value=expected[name])
    fields(request("adapters/" + ADAPTER)["health"], status="healthy")
    return entities["Power"]


def _post(path, status):
    with closing(HTTPConnection("hearthd", 8080, timeout=12)) as conn:
        conn.request("POST", "/v1/" + path + "/commands", json.dumps(COMMAND),
                     {"Content-Type": "application/json"})
        response = conn.getresponse()
        require(response.status == status, "control HTTP status")
        return json.load(response)


def _history(path):
    return items(path + "/state/history", disposition="all")


def _control(path, gate, status, initial):
    with ThreadPoolExecutor(max_workers=1) as worker:
        future = worker.submit(_post, path, status)
        try:
            require(gate.arrived.wait(6), "missing control")
            require(not future.done() and _history(path) == initial, "premature outcome")
        finally:
            gate.release.set()
        return future.result()


def journey(case):
    require(case == "levoit", "unexpected case")
    with provider() as peer:
        credential("levoit.json", json.dumps(CREDENTIALS))
        inline(case, case, ADAPTER, """\
      credentials_file: /case/levoit.json
      poll_interval: 30s
      time_zone: UTC
""")
        host("START create")
        wait_ready()
        power = _snapshot(4)
        path = "entities/" + power["id"]
        initial = _history(path)
        first, = initial
        fields(first, disposition="applied", value=False,
               observation_id=power["state"]["observation_id"])

        # RejectUnavailable is the v0.46 result for an explicit inner error code.
        fields(_control(path, peer.gates[4], 503, initial), status=503, detail="entity unavailable")
        rejected, = items(path + "/commands")
        require("$schema" not in rejected, "nested Command schema")
        fields(rejected, entity_id=power["id"], status="entity_unavailable",
               failure_code="entity_unavailable", **COMMAND)
        require(not rejected.get("outcome_observation_id") and _history(path) == initial,
                "rejected control published")
        fields(request(path)["state"], observation_id=first["observation_id"], canonical=False)

        reply = _control(path, peer.gates[5], 200, initial)
        fields(reply, status="satisfied", value=True)
        observation = reply["observation_id"]
        retained = request("commands/" + reply["command_id"])
        # The schema describes the top-level response, never a collection item.
        require(retained.pop("$schema") == "https://hearthd:8080/schemas/CommandRecordBody.json",
                "Command detail schema")
        fields(retained, id=reply["command_id"], entity_id=power["id"], status="satisfied",
               outcome_observation_id=observation, **COMMAND)
        fields(request(path)["state"], observation_id=observation, canonical=True)
        linked, original = _history(path)
        fields(linked, disposition="applied", value=True, observation_id=observation)
        require(original == first and observation != first["observation_id"], "linked history")

        poll = peer.gates[7]
        require(poll.arrived.wait(45), "missing periodic status")
        fields(request(path)["state"], observation_id=observation, canonical=True)
        poll.release.set()
        current = _snapshot(9)
        fields(current, id=power["id"])
        latest, previous, oldest = _history(path)
        fields(latest, disposition="applied", value=False,
               observation_id=current["state"]["observation_id"])
        require(previous == linked and oldest == first and latest["observation_id"] not in
                (observation, first["observation_id"]), "periodic overwrite")
        history = items(path + "/commands")
        require(json.dumps(history, sort_keys=True) == json.dumps([retained, rejected], sort_keys=True),
                "changed Command history")
        host("STOP")
