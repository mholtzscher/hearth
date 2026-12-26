"""One isolated hearthd, one schema-29 switch, one independent HAP controller."""
import asyncio
from contextlib import closing
from http.client import HTTPConnection
import json
import os
import socket
import stat

from homekit_peer import closing_handle, connect, discover, inventory, read, subscriptions
from household import fields, host, inline, items, request, wait_ready
from providers import CASE, isolated, require
from zwave_peer import generation


ADAPTER = "homekit-main"
STORE = CASE / "homekit-private"


def _invoke(key, **arguments):
    path = f"adapters/{ADAPTER}/functions/{key}"
    descriptor = request(path)
    fields(descriptor, adapter_id=ADAPTER, function_key=key, callable=True)
    body = dict(catalog_revision=descriptor["catalog_revision"], arguments=arguments)
    with closing(HTTPConnection("hearthd", 8080, timeout=32)) as conn:
        conn.request("POST", f"/v1/{path}/invocations", json.dumps(body),
                     {"Content-Type": "application/json"})
        response = conn.getresponse()
        require(response.status == 200, "Function HTTP status")
        invocation = json.load(response)
    fields(invocation, status="succeeded", adapter_id=ADAPTER, function_key=key, **body)
    result = invocation["result"]
    fields(request("adapter-function-invocations/" + invocation["id"]),
           id=invocation["id"], result=result, status="succeeded")
    return result


def _private():
    files = 0
    for path in (STORE, *STORE.rglob("*")):
        info = path.lstat()
        directory = stat.S_ISDIR(info.st_mode)
        require(directory or stat.S_ISREG(info.st_mode), "unexpected store entry")
        require(info.st_uid == 65532 and stat.S_IMODE(info.st_mode) ==
                (0o700 if directory else 0o600), "private bridge storage")
        files += int(not directory)
    require(files > 0, "empty store")
    return STORE.stat().st_ino


def _state(power, value):
    while True:
        row = request(f"entities/{power}")
        if (row["availability"]["status"] == "available" and row["state"]
                and row["state"]["canonical"] is value):
            return row["state"]["observation_id"]


def _bindings():
    for adapter in ("zwave-main", ADAPTER):
        while request("adapters/" + adapter)["health"]["status"] != "healthy":
            pass
    device, = items("devices")
    rows = items("entities", units="canonical")
    require(len(rows) == 2, "switch inventory")
    for row in rows:
        fields(row, adapter_id="zwave-main", device_id=device["id"])
    power, = [r["id"] for r in rows if r["type"] == "hearth.power/v1"]
    scene, = [r["id"] for r in rows if r["type"] == "hearth.enumevent/v1"]
    _state(power, False)
    return device["id"], power, scene


def _expose(device, power, scene):
    while True:
        listing = _invoke("list_accessories")
        fields(listing, paired=False, accessory_count=0, accessories=[], truncated=False)
        if listing["candidates"]:
            break
    candidate, = listing["candidates"]
    fields(candidate, device_id=device)
    require("switch" in candidate["allowed_kinds"], "missing switch candidate")
    args = dict(device_id=device, kind="switch", name="Hallway Switch",
                entities=[dict(role="on", entity_id=power), dict(role="button", entity_id=scene)])
    first = _invoke("expose_device", **args)
    fields(first, **args, status="reachable")
    require(first["aid"] > 1, "reserved accessory ID")
    fields(_invoke("unexpose_device", device_id=device), device_id=device, status="unexposed")
    fields(_invoke("list_accessories"), accessory_count=0, accessories=[])
    fields(_invoke("expose_device", **args), **first)
    return first


def _paired(accessory):
    require(_invoke("pairing_info") == dict(paired=True, controller_count=1),
            "paired status or credential disclosure")
    fields(_invoke("list_accessories"), paired=True, accessory_count=1,
           accessories=[accessory], truncated=False)


def _history(power):
    return items(f"entities/{power}/state/history", disposition="all")


async def _admit(peer, pairing, keys):
    async with asyncio.TaskGroup() as group:
        write = group.create_task(pairing.put_characteristics([(*keys[0], True)]))
        key = await asyncio.to_thread(peer.write, True)
        require(await asyncio.wait_for(write, 6) == {}, "HAP admission failure")
        await read(pairing, keys, False)
    return key


async def _write(peer, pairing, keys, power):
    initial, = _history(power)
    fields(initial, value=False, disposition="applied")
    key = await _admit(peer, pairing, keys)
    peer.reply(key, result={"status": 255})
    poll = await asyncio.to_thread(peer.poll)
    while True:
        pending, = await asyncio.to_thread(items, f"entities/{power}/commands")
        if pending["status"] != "requested":
            break
    fields(pending, status="accepted", entity_id=power, operation="set",
           parameters={"value": True})
    require(not pending.get("outcome_observation_id") and _history(power) == [initial],
            "premature write evidence")
    # Core can expose the commit before the bridge projects it. Subscribe
    # after the write echo and hold the poll until membership is confirmed.
    await subscriptions(pairing, keys, True)
    queue = asyncio.Queue()
    detach = pairing.dispatcher_connect(queue.put_nowait)
    try:
        peer.reply(poll, value=True)
        event = await asyncio.wait_for(queue.get(), 6)
        require(set(event) == {keys[0]}, "poll notification target")
        fields(event[keys[0]], value=True)
        obs = await asyncio.to_thread(_state, power, True)
        while True:
            record, = await asyncio.to_thread(items, "commands")
            if record["status"] != "accepted":
                break
        fields(record, id=pending["id"], entity_id=power, status="satisfied",
               outcome_observation_id=obs)
        require(record["accepted_at"] and record["completed_at"] and not record.get("failure_code"),
                "missing Command lifecycle")
        # Detail also carries $schema. Keep list-shaped evidence for restart.
        fields(request("commands/" + record["id"]), **record)
        applied, previous = _history(power)
        require(previous == initial and obs != initial["observation_id"], "poll evidence")
        fields(applied, observation_id=obs, disposition="applied", value=True)
        await read(pairing, keys, True)
        await subscriptions(pairing, keys, False)
        require(queue.empty(), "duplicate poll notification")
    finally:
        detach()
    return record


async def _notifications(peer, pairing, keys, scene):
    queue = asyncio.Queue()
    detach = pairing.dispatcher_connect(lambda event: queue.put_nowait(event) if event else None)
    try:
        await subscriptions(pairing, keys, True)
        for key, expected in ((keys[0], False), (keys[1], 1), (keys[1], 1)):
            require(queue.empty(), "unsolicited notification")
            if key == keys[0]:
                peer.update(False)
            else:
                peer.tap()
            event = await asyncio.wait_for(queue.get(), 6)
            require(set(event) == {key}, "notification target")
            fields(event[key], value=expected)
            await read(pairing, keys, False)
        await subscriptions(pairing, keys, False)
        require(queue.empty(), "duplicate notification")
    finally:
        detach()
    events = items(f"entities/{scene}/events")
    require(len(events) == len({e["event_id"] for e in events}) == 2, "distinct button presses")
    for event in events:
        fields(event, entity_id=scene, name="pressed_2x", disposition="accepted")
    fields(request(f"entities/{scene}"), state=None)
    return events


async def _rejection(peer, pairing, keys, power, record):
    history = _history(power)
    fields(history[0], disposition="applied", value=False)
    await subscriptions(pairing, keys, True)
    key = await _admit(peer, pairing, keys)
    # Attach after aiohomekit's local echo and read barrier. Issue no
    # controller requests until the peer rejection triggers an EVENT.
    queue = asyncio.Queue()
    detach = pairing.dispatcher_connect(lambda event: queue.put_nowait(event) if event else None)
    try:
        peer.reply(key, result={"status": 2})
        event = await asyncio.wait_for(queue.get(), 6)
        require(set(event) == {keys[0]}, "rejection notification target")
        fields(event[keys[0]], value=False)
        await read(pairing, keys, False)
        await subscriptions(pairing, keys, False)
        require(queue.empty(), "duplicate rejection notification")
    finally:
        detach()
    rejected, previous = items("commands")
    fields(rejected, entity_id=power, operation="set", parameters={"value": True},
           status="rejected", failure_code="upstream_rejected")
    require(previous == record and rejected["id"] != record["id"] and rejected["completed_at"]
            and not rejected.get("accepted_at") and not rejected.get("outcome_observation_id"),
            "rejected Command lifecycle")
    fields(request("commands/" + rejected["id"]), **rejected)
    fields(request(f"entities/{power}")["state"], canonical=False,
           observation_id=history[0]["observation_id"])
    require(_history(power) == history, "rejection created an Observation")
    return rejected, history


async def _wait_for_missed_update(pairing, keys):
    # No subscriber witnessed this change. Only a valid old snapshot may lag.
    switch, button = keys
    async with asyncio.timeout(6):
        while True:
            values = await pairing.get_characteristics(keys)
            require(set(values) == set(keys) and values[button]["value"] is None
                    and all(row.get("status", 0) == 0 for row in values.values()),
                    "invalid reconnect read")
            if values[switch]["value"] is True:
                return
            fields(values[switch], value=False)


async def _run(listener):
    asyncio.get_running_loop().set_exception_handler(
        lambda loop, context: loop.stop())
    host("START create")
    wait_ready()
    with generation(listener) as peer:
        bindings = _bindings()
        _, power, scene = bindings
        accessory = _expose(*bindings)
        setup = _invoke("pairing_info")
        fields(setup, paired=False)
        require(setup["setup_uri"].startswith("X-HM://"), "setup URI")
        service = await discover(False)
        async with closing_handle(await connect(service, code=setup["setup_code"])) as pairing:
            saved = dict(pairing.pairing_data)
            require(saved["AccessoryPairingID"].lower() == service.id, "pairing identity")
            keys = await inventory(pairing, accessory["aid"])
            await read(pairing, keys, False)
            _paired(accessory)
            record = await _write(peer, pairing, keys, power)
            events = await _notifications(peer, pairing, keys, scene)
            rejected, history = await _rejection(peer, pairing, keys, power, record)
        # Miss an update with no controller attached. Leave Core at True so
        # reopening must also reconcile the new False Z-Wave snapshot.
        peer.update(True)
        missed = _state(power, True)
        require(missed != record["outcome_observation_id"], "missing fresh switch update")
        async with closing_handle(await connect(service, saved=saved.copy())) as restored:
            await _wait_for_missed_update(restored, keys)
            await read(restored, keys, True)
        host("STOP")
    inode = _private()
    host("START existing")
    wait_ready()
    with generation(listener):
        require(_bindings() == bindings, "changed Core bindings")
        service = await discover(True)
        async with closing_handle(await connect(service, saved=saved.copy())) as pairing:
            require(await inventory(pairing, accessory["aid"]) == keys, "changed HAP IDs")
            await read(pairing, keys, False)
            _paired(accessory)
            require(_private() == inode, "replaced store")
            snapshot, update, *prior = _history(power)
            fields(snapshot, value=False, disposition="applied")
            fields(update, value=True, disposition="applied", observation_id=missed)
            require(prior == history, "changed Observation history")
            require(items("commands") == [rejected, record]
                    and items(f"entities/{scene}/events") == events,
                    "lost or replayed work")
            require(await pairing.remove_pairing(saved["iOSPairingId"]) is True, "unpair")
        fields(_invoke("pairing_info"), paired=False)
        reset = _invoke("reset_pairing", confirm="reset_all_homekit_pairings")
        fields(reset, paired=False)
        require(reset["setup_uri"] != setup["setup_uri"], "setup rotation")
        fields(_invoke("list_accessories"), paired=False, accessories=[accessory])
        host("STOP")


def journey(case):
    require(case == "homekit", "unexpected case")
    isolated(["zwave-server"])
    STORE.mkdir(mode=0o700)
    os.chown(STORE, 65532, 65532)
    inline("homekit", "zwavejs", "zwave-main", f"""\
      zwave_js:
        url: ws://zwave-server:3000
  - kind: homekit
    adapter_id: {ADAPTER}
    settings:
      data_dir: {STORE}
      bridge_name: Fixture
      interfaces: [eth0]
      listen_port: 21063
      resync_interval: 15s
""")
    with socket.create_server(("zwave-server", 3000)) as listener:
        listener.settimeout(16)
        asyncio.run(_run(listener))
