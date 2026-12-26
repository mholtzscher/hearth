"""Public Z-Wave JS journey in the isolated packaged Linux fixture."""
from contextlib import closing
from datetime import datetime
from http.client import HTTPConnection
import json
import socket

from household import fields, host, inline, items, request, wait_ready
from providers import require
from zwave_peer import generation


DIMMER_LEVEL = 50


def _inventory(dimmer_level):
    while request("adapters/zwave-main")["health"]["status"] != "healthy":
        pass
    dimmer_power = dimmer_level > 0
    dimmer_brightness = (dimmer_level * 100 + 49) // 99
    identity = None
    while True:
        devices = items("devices")
        rows = items("entities", units="canonical")
        require(len(devices) == 2, "unexpected Z-Wave devices")
        require(len(rows) == 4, "unexpected Z-Wave inventory")
        switch, = [row for row in devices if row["adapter_name"] == "Hallway Switch"]
        dimmer, = [row for row in devices if row["adapter_name"] == "Hallway Dimmer"]
        fields(switch, kind="relay")
        fields(dimmer, kind="light")
        for row in rows:
            fields(row, adapter_id="zwave-main")
            require(row["device_id"] in (switch["id"], dimmer["id"]),
                    "unexpected Entity Device")
        power, = [row for row in rows if row["device_id"] == switch["id"]
                  and row["type"] == "hearth.power/v1"]
        scene, = [row for row in rows if row["device_id"] == switch["id"]
                  and row["type"] == "hearth.enumevent/v1"]
        dimmer_power_entity, = [row for row in rows if row["device_id"] == dimmer["id"]
                                and row["type"] == "hearth.power/v1"]
        brightness, = [row for row in rows if row["device_id"] == dimmer["id"]
                       and row["type"] == "hearth.brightness/v1"]
        fields(scene, adapter_name="Scene 001", state=None)
        current = (tuple(sorted(device["id"] for device in devices)),
                   tuple(sorted((row["id"], row["type"], row["device_id"]) for row in rows)))
        if identity is None:
            identity = current
        else:
            require(current == identity, "changed inventory while starting")
        if not all(row["state"] is not None and row["availability"]["status"] == "available"
                   for row in (power, dimmer_power_entity, brightness)):
            continue
        fields(power["state"], value=False)
        fields(dimmer_power_entity["state"], value=dimmer_power)
        fields(brightness["state"], value=dimmer_brightness)
        return power["id"], scene["id"], dimmer_power_entity["id"], brightness["id"]


def _history(entity, values):
    while True:
        rows = items(f"entities/{entity}/state/history", disposition="all")[::-1]
        if len(rows) >= len(values):
            break
    require(len(rows) == len(values), "duplicate or unsolicited observation")
    ids = []
    for index, row in enumerate(rows):
        changed = index == 0 or values[index] != values[index - 1]
        fields(row, value=values[index], disposition="applied" if changed else "unchanged")
        ids.append(row["observation_id"])
    require(len(set(ids)) == len(ids), "reused observation")
    return ids


def _events(scene):
    return items(f"entities/{scene}/events")


def _live(peer, power, scene):
    _history(power, [False])
    require(not _events(scene), "snapshot tap")
    peer.update(True)
    peer.tap()
    _history(power, [False, True])
    while not (events := _events(scene)):
        pass
    event, = events
    fields(event, entity_id=scene, name="pressed_2x", disposition="accepted")
    fields(request(f"entities/{scene}"), state=None)
    return events


def _post(conn, entity, value):
    # Leave the HTTP response pending while driving the real provider socket.
    conn.request("POST", f"/v1/entities/{entity}/commands",
                 json.dumps(dict(operation="set", parameters={"value": value})),
                 {"Content-Type": "application/json"})


def _submit(conn, peer, power, value):
    _post(conn, power, value)
    return peer.write(value)


def _response(conn, status):
    response = conn.getresponse()
    require(response.status == status, "unexpected Command HTTP status")
    return json.load(response)


def _accepted(entity):
    while True:
        rows = items(f"entities/{entity}/commands")
        if rows:
            row = rows[0]
            if row["status"] != "requested":
                fields(row, status="accepted", entity_id=entity)
                require(not row.get("outcome_observation_id"), "premature satisfaction")
                return row


def _success(peer, power):
    with closing(HTTPConnection("hearthd", 8080, timeout=16)) as conn:
        key = _submit(conn, peer, power, False)
        peer.reply(key, result={"status": 255})
        poll = peer.poll()
        peer.update(False)
        _history(power, [False, True, False])
        pending = _accepted(power)
        peer.reply(poll, value=True)
        retry = peer.poll()
        _history(power, [False, True, False, True])
        fields(request("commands/" + pending["id"]), status="accepted")
        peer.reply(retry, value=False)
        reply = _response(conn, 200)
    ids = _history(power, [False, True, False, True, False])
    fields(reply, command_id=pending["id"], status="satisfied", observation_id=ids[-1], value=False)
    record, = items("commands")
    fields(record, id=pending["id"], status="satisfied", outcome_observation_id=ids[-1],
           operation="set", parameters={"value": False})
    return record, ids


def _dimmer(conn, peer, brightness, dimmer_power):
    _history(brightness, [0])
    _history(dimmer_power, [False])
    with closing(HTTPConnection("hearthd", 8080, timeout=16)) as queued:
        _post(conn, brightness, DIMMER_LEVEL)
        first_key = peer.dimmer_write(DIMMER_LEVEL)
        peer.reply(first_key, result={"status": 255})
        first_poll = peer.dimmer_poll()
        first = _accepted(brightness)
        require(first["accepted_at"] and not first.get("outcome_observation_id"),
                "premature dimmer acceptance")

        # Queue a second write on the same node behind the accepted first one.
        _post(queued, brightness, DIMMER_LEVEL)
        while True:
            rows = items(f"entities/{brightness}/commands")
            if len(rows) >= 2:
                break
        require(len(rows) == 2, "unexpected queued Command count")
        require(rows[0]["id"] != first["id"] and rows[1]["id"] == first["id"],
                "unexpected queued Command order")
        fields(rows[0], entity_id=brightness, operation="set",
               parameters={"value": DIMMER_LEVEL}, status="requested")
        require(not rows[0].get("accepted_at") and not rows[0].get("completed_at")
                and not rows[0].get("outcome_observation_id"), "queued Command advanced early")

        # Canonical 49 is within Core's +/-1 tolerance for 50%, but must not
        # release this node's FIFO until a fresh poll reports exact native 50.
        peer.reply(first_poll, value=49)
        first_ids = _history(brightness, [0, 49])
        _history(dimmer_power, [False, True])

        retry = peer.dimmer_poll()
        peer.reply(retry, value=DIMMER_LEVEL)
        second_key = peer.dimmer_write(DIMMER_LEVEL)
        retry_ids = _history(brightness, [0, 49, 51])
        _history(dimmer_power, [False, True, True])
        first_reply = _response(conn, 200)
        fields(first_reply, command_id=first["id"], status="satisfied")
        require((first_reply["observation_id"], first_reply["value"]) in
                ((first_ids[-1], 49), (retry_ids[-1], 51)),
                "unexpected dimmer linked evidence")
        first_observation = first_reply["observation_id"]
        fields(request("commands/" + first["id"]), id=first["id"], entity_id=brightness,
               status="satisfied", outcome_observation_id=first_observation, operation="set",
               parameters={"value": DIMMER_LEVEL})
        peer.reply(second_key, result={"status": 255})
        second_poll = peer.dimmer_poll()
        second = _accepted(brightness)
        require(second["id"] != first["id"], "reused Command")
        peer.reply(second_poll, value=DIMMER_LEVEL)
        second_ids = _history(brightness, [0, 49, 51, 51])
        dimmer_power_ids = _history(dimmer_power, [False, True, True, True])
        second_reply = _response(queued, 200)
        fields(second_reply, command_id=second["id"], status="satisfied",
               observation_id=second_ids[-1], value=51)
        fields(request("commands/" + second["id"]), id=second["id"], entity_id=brightness,
               status="satisfied", outcome_observation_id=second_ids[-1], operation="set",
               parameters={"value": DIMMER_LEVEL})
    listed = items(f"entities/{brightness}/commands")
    require(len(listed) == 2 and listed[0]["id"] == second["id"]
            and listed[1]["id"] == first["id"], "unexpected dimmer Command history")
    fields(listed[0], entity_id=brightness, status="satisfied",
           outcome_observation_id=second_ids[-1], operation="set",
           parameters={"value": DIMMER_LEVEL})
    fields(listed[1], entity_id=brightness, status="satisfied",
           outcome_observation_id=first_observation, operation="set",
           parameters={"value": DIMMER_LEVEL})
    for item in listed:
        require(item.get("accepted_at") and item.get("completed_at")
                and not item.get("failure_code"), "incomplete dimmer Command lifecycle")
        fields(request("commands/" + item["id"]), **item)
    return listed, second_ids, dimmer_power_ids


def _failed(conn, power, status, code):
    fields(_response(conn, status), status=status)
    record = items("commands")[0]
    fields(record, entity_id=power, operation="set", parameters={"value": True},
           status=code, failure_code=code)
    require(bool(record.get("accepted_at")) == (status == 504)
            and not record.get("outcome_observation_id"), "incorrect acceptance or evidence")
    for field in ("deadline_at", "completed_at"):
        require(record[field], "missing deadline or completion")
    require(datetime.fromisoformat(record["completed_at"].replace("Z", "+00:00")) >=
            datetime.fromisoformat(record["deadline_at"].replace("Z", "+00:00")),
            "premature timeout")
    return record


def _verify(power, scene, dimmer_power, brightness, events, records, switch_records,
            dimmer_records, ids, dimmer_ids, dimmer_power_ids, dimmer_level):
    require(_inventory(dimmer_level) == (power, scene, dimmer_power, brightness),
            "identity changed after reconnect")
    require(_events(scene) == events, "lost or repeated Scene event")
    require(items("commands") == records, "lost or repeated Command")
    require(items(f"entities/{power}/commands") == switch_records,
            "lost or repeated switch Command")
    require(items(f"entities/{brightness}/commands") == dimmer_records,
            "lost or repeated dimmer Command")
    require(not items(f"entities/{dimmer_power}/commands"),
            "unexpected dimmer power Command")
    for record in records:
        fields(request("commands/" + record["id"]), **record)
    history = _history(power, [False, True, False, True, False, False, False])
    require(history[:-1] == ids, "prior observations changed")
    brightness_history = _history(brightness, [0, 49, 51, 51, 51, 51])
    require(brightness_history[:-1] == dimmer_ids, "prior brightness observations changed")
    dimmer_power_history = _history(dimmer_power, [False, True, True, True, True, True])
    require(dimmer_power_history[:-1] == dimmer_power_ids,
            "prior dimmer power observations changed")
    return history, brightness_history, dimmer_power_history


def journey(case):
    require(case == "zwave", "unexpected case")
    inline("zwave", "zwavejs", "zwave-main", "      zwave_js:\n        url: ws://zwave-server:3000")
    dimmer_level = 0
    with socket.create_server(("zwave-server", 3000)) as listener:
        listener.settimeout(16)
        host("START create")
        wait_ready()
        with closing(HTTPConnection("hearthd", 8080, timeout=16)) as conn:
            with generation(listener, dimmer_level=dimmer_level) as peer:
                power, scene, dimmer_power, brightness = _inventory(dimmer_level)
                events = _live(peer, power, scene)
                success, ids = _success(peer, power)
                dimmer_records, dimmer_ids, dimmer_power_ids = _dimmer(
                    conn, peer, brightness, dimmer_power)
                dimmer_level = DIMMER_LEVEL
                key = _submit(conn, peer, power, True)
                peer.reply(key, result={"status": 255})
                poll = peer.poll()
                _accepted(power)
                # An unknown result ID terminates the generation. Accepted
                # work still needs independent evidence until its deadline.
                peer.reply(poll + "0", value=True)
            wrong = _failed(conn, power, 504, "outcome_timeout")

        with closing(HTTPConnection("hearthd", 8080, timeout=16)) as conn:
            with generation(listener, dimmer_level=dimmer_level) as peer:
                require(_inventory(dimmer_level) == (power, scene, dimmer_power, brightness),
                        "wrong-ID recovery")
                recovered = _history(power, [False, True, False, True, False, False])
                require(recovered[:-1] == ids, "wrong-ID result projected")
                dimmer_recovered = _history(brightness, [0, 49, 51, 51, 51])
                require(dimmer_recovered[:-1] == dimmer_ids,
                        "wrong-ID dimmer result projected")
                dimmer_power_recovered = _history(dimmer_power,
                                                  [False, True, True, True, True])
                require(dimmer_power_recovered[:-1] == dimmer_power_ids,
                        "wrong-ID dimmer power result projected")
                _submit(conn, peer, power, True)
                # Withhold the set result. Require client EOF without a retry.
            ambiguous = _failed(conn, power, 503, "adapter_unhealthy")

        switch_records = [ambiguous, wrong, success]
        records = [ambiguous, wrong, *dimmer_records, success]
        with generation(listener, dimmer_level=dimmer_level):
            retained, retained_brightness, retained_dimmer_power = _verify(
                power, scene, dimmer_power, brightness, events, records, switch_records,
                dimmer_records, recovered, dimmer_recovered, dimmer_power_recovered,
                dimmer_level)
            host("STOP")
        host("START existing")
        wait_ready()
        with generation(listener, dimmer_level=dimmer_level):
            require(_inventory(dimmer_level) == (power, scene, dimmer_power, brightness),
                    "identity changed on restart")
            require(_events(scene) == events and items("commands") == records, "replayed work")
            require(items(f"entities/{power}/commands") == switch_records
                    and items(f"entities/{brightness}/commands") == dimmer_records,
                    "changed scoped Command history")
            history = _history(power, [False, True, False, True, False, False, False, False])
            require(history[:-1] == retained, "lost committed history")
            brightness_history = _history(brightness, [0, 49, 51, 51, 51, 51, 51])
            require(brightness_history[:-1] == retained_brightness,
                    "lost retained brightness history")
            dimmer_power_history = _history(dimmer_power,
                                            [False, True, True, True, True, True, True])
            require(dimmer_power_history[:-1] == retained_dimmer_power,
                    "lost retained dimmer power history")
            host("STOP")
