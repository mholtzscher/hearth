"""Public read-only August journey for the isolated Linux controller."""
from datetime import datetime
import json
import signal

from august_peer import INSTALL, LOCK, OWNER, provider
from household import credential, fields, host, inline, items, wait_ready, watchdog
from providers import require

VALUES = {"Lock": "locked", "Door open": False, "Reported battery estimate": 71.57}


def _rows():
    rows = items("entities", units="canonical")
    entities = {row["adapter_name"]: row for row in rows}
    require(len(rows) == 3 and entities.keys() == VALUES.keys(), "selected lock registration")
    device = entities["Lock"]["device_id"]
    require(device and len({row["id"] for row in rows}) == 3, "lock identities")
    fields(entities["Lock"]["support"], operations={})
    for name, row in entities.items():
        fields(row, adapter_id="august-home", device_id=device)
        fields(row["state"], value=VALUES[name])
        require(row["state"]["observation_id"], "missing State anchor")
    return entities


def _history(rows):
    return {name: items(f"entities/{row['id']}/state/history", disposition="all")
            for name, row in rows.items()}


def _offline(peer, initial, previous=None):
    while not peer.failed.is_set():
        stamps = {}
        for name, row in _rows().items():
            before = initial[name]
            fields(row, id=before["id"], device_id=before["device_id"], state=before["state"])
            evidence = row["availability"]
            if previous is None and evidence["status"] == "available":
                continue
            fields(evidence, status="unavailable", source="entity_report")
            fields(evidence["reason"], code="adapter.hearth-adapter-august.device_offline")
            stamp = datetime.fromisoformat(evidence["source_observed_at"].replace("Z", "+00:00"))
            if previous is not None:
                earlier, since = previous[name]
                fields(evidence, since=since)
                if stamp <= earlier:
                    continue
            stamps[name] = stamp, evidence["since"]
        if stamps.keys() == initial.keys():
            return stamps
    raise AssertionError("August request failed")


def _run(peer):
    name = "august-batch" if peer.batch else "august"
    credential(name + "-owner", json.dumps(OWNER))
    inline(name, "august", "august-home", f"""\
      credentials_file: /case/{name}-owner
      installation_id: "{INSTALL}"
      poll_interval: 1m
      inventory_interval: 1m
      locks:
        - binding_key: front
          lock_id: "{LOCK}"
          commands_enabled: false
""")
    host("START create")
    wait_ready()
    push = peer.gates[4]
    require(push.arrived.wait(10), "initial subscription")
    if peer.batch:
        push.release.set()
        push = peer.gates[5]
        require(push.arrived.wait(8), "subscription cursor")
    initial = _rows()
    for row in initial.values():
        fields(row["availability"], status="available")
    history = _history(initial)
    push.release.set()
    barrier = peer.gates[6 if peer.batch else 5]
    require(barrier.arrived.wait(8), "push recovery detail" if peer.batch else "subscription cursor")
    offline = _offline(peer, initial)
    require(_history(initial) == history, "offline push entered history")
    if not peer.batch:
        barrier.release.set()
        barrier = peer.gates[7]
        require(barrier.arrived.wait(12), "reconnect detail")
    barrier.release.set()
    # A second offline report proves the cached detail has been processed.
    _offline(peer, initial, offline)
    require(_history(initial) == history, "cached observation entered history")
    if peer.batch:
        require(peer.gates[7].arrived.wait(8), "missing subscription cursor 124")
    host("STOP")


def journey(case):
    require(case == "august", "unexpected case")
    previous = signal.signal(signal.SIGALRM, watchdog)
    signal.alarm(60)
    try:
        for batch in (False, True):
            with provider(batch=batch) as peer:
                _run(peer)
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)
