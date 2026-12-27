"""Encrypted ESPHome generation and Command evidence under the provider watchdog."""
from base64 import b64encode
from contextlib import closing, contextmanager
import fcntl
from http.client import HTTPConnection
from importlib.metadata import version
import json
import os
import secrets
import socket
import sqlite3

from esphome_peer import COMPACT, MAC, NAME, generation, reject_authentication
from household import credential, fields, host, inline, items, request, wait_ready
from providers import CASE, isolated, require
from zeroconf import IPVersion, ServiceInfo, Zeroconf


ADAPTER = "esphome-main"


def _inventory():
    while request("adapters/" + ADAPTER)["health"]["status"] != "healthy":
        pass
    device, = items("devices")
    fields(device, adapter_name=NAME)
    rows = items("entities", units="canonical")
    require(len(rows) == 2, "unexpected inventory")
    for row in rows:
        fields(row, adapter_id=ADAPTER, device_id=device["id"], enabled=True)
    power, = [row for row in rows if row["type"] == "hearth.power/v1"]
    probe, = [row for row in rows if row["type"] == "hearth.temperature/v1"]
    return device["id"], power["id"], probe["id"]


def _entity(entity):
    return request(f"entities/{entity}")


def _reading(entity, value, unit=None):
    while True:
        row = _entity(entity)
        state = row["state"]
        if state is None:
            continue
        if unit is None:
            if state["canonical"] != value:
                continue
            fields(state, canonical=value)
        else:
            reading = state["canonical"]
            fields(reading, unit=unit)
            if reading["value"] != value:
                continue
            fields(reading, value=value)
        fields(row["availability"], status="available", source="entity_report")
        return state["observation_id"]


def _dispatch(conn, peer, power, value):
    body = json.dumps(dict(operation="set", parameters={"value": value}))
    conn.request("POST", f"/v1/entities/{power}/commands", body,
                 {"Content-Type": "application/json"})
    peer.command(value)
    while True:
        row = items("commands")[0]
        if row["status"] != "requested":
            fields(row, status="accepted", entity_id=power, operation="set",
                   parameters={"value": value})
            require(row["accepted_at"] and not row.get("outcome_observation_id"),
                    "premature Command outcome")
            return row["id"]


def _response(conn, status):
    response = conn.getresponse()
    require(response.status == status, "unexpected Command response")
    return json.load(response)


def _history(entity, readings):
    rows = items(f"entities/{entity}/state/history", disposition="all")
    require(len(rows) == len(readings), "unexpected observation count")
    for row, (value, obs) in zip(reversed(rows), readings):
        fields(row, disposition="applied", value=value, observation_id=obs)


def _durable(database, device, power, probe, old, fresh, observations):
    uri = database.as_uri() + "?mode=ro"
    with closing(sqlite3.connect(uri, uri=True)) as db:
        binding = "esphome-" + COMPACT
        require(db.execute("SELECT adapter_id,binding_key,device_id,external_device_id "
                           "FROM adapter_bindings").fetchall() == [(ADAPTER, binding, device, MAC)],
                "noncanonical Device binding")
        mapped = db.execute("SELECT entity_id,external_entity_id FROM adapter_entity_mappings "
                            "WHERE adapter_id=? AND binding_key=?", (ADAPTER, binding)).fetchall()
        require(dict(mapped) == {power: MAC + "/0/switch/Relay#power",
                                 probe: MAC + "/0/sensor/Probe"}, "noncanonical Entity binding")
        rows = db.execute("SELECT observation_id,disposition FROM observations "
                          "WHERE entity_id=? ORDER BY receive_order", (power,)).fetchall()
        require(rows == [(obs, "applied") for obs in observations], "durable switch history")
        outcomes = db.execute("SELECT id,status,outcome_observation_id FROM commands").fetchall()
        require(set(outcomes) == {(old, "outcome_timeout", None),
                                  (fresh, "satisfied", observations[-1])}, "durable evidence")


@contextmanager
def _advertised_listener():
    require(os.environ.get("HEARTH_ISOLATED_FIXTURE") == "1", "isolation required")
    isolated([NAME])
    require(version("zeroconf") == "0.154.1", "unexpected zeroconf version")
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as sock:
        # Linux SIOCGIFADDR: use only the isolated fixture's eth0 IPv4 address.
        packed = fcntl.ioctl(sock, 0x8915, b"eth0".ljust(256, b"\0"))[20:24]
    local = socket.inet_ntoa(packed)
    require(socket.gethostbyname_ex(NAME)[2] == [local], "unexpected fixture interface")
    service = "_esphomelib._tcp.local."
    port = 16053

    def record(name, address, port, mac):
        return ServiceInfo(service, f"{name}.{service}", addresses=[address], port=port,
                           server=f"{name}.local.", properties={
                               "mac": mac,
                               "api_encryption": "Noise_NNpsk0_25519_ChaChaPoly_SHA256",
                           })

    # TEST-NET-1 is TXT/SRV/A fixture data only. Nothing listens there.
    invalid = record("malformed-node", socket.inet_aton("192.0.2.1"), 16054, "invalid")
    valid = record(NAME, packed, port, COMPACT)
    with socket.create_server((local, port)) as listener:
        host("START create")
        wait_ready()
        with closing(Zeroconf(interfaces=[local], ip_version=IPVersion.V4Only)) as zc:
            zc.register_service(invalid)
            try:
                zc.register_service(valid)
                try:
                    yield listener
                finally:
                    zc.unregister_service(valid)
            finally:
                zc.unregister_service(invalid)


@contextmanager
def _static_listener():
    with socket.create_server((NAME, 6053)) as listener:
        host("START create")
        wait_ready()
        yield listener


def _exercise(name, discovery):
    key = secrets.token_bytes(32)
    path = credential(name + "-key", b64encode(key).decode("ascii"))
    if discovery:
        settings = f"""\
      discovery:
        enabled: true
      devices:
        - mac: "{MAC}"
          encryption_key_file: {path}
"""
    else:
        settings = f"""\
      devices:
        - mac: "{MAC}"
          address: {NAME}
          encryption_key_file: {path}
"""
    inline(name, "esphome", ADAPTER, settings)
    with (_advertised_listener() if discovery else _static_listener()) as listener:
        listener.settimeout(30)
        reject_authentication(listener)
        require(not items("devices") and not items("entities"), "unauthenticated inventory")
        with closing(HTTPConnection("hearthd", 8080, timeout=16)) as conn:
            with generation(listener, key) as peer:
                peer.report(False, 21.5)
                device, power, probe = _inventory()
                initial = _reading(power, False)
                cold = _reading(probe, 21500, "mCel")
                old = _dispatch(conn, peer, power, True)
                # EOF after encrypted dispatch, before any matching report.
            while _entity(power)["availability"]["status"] != "unavailable":
                pass
            with generation(listener, key) as peer:
                peer.report(True, 22)
                require(_inventory() == (device, power, probe), "rebound Device or Entity")
                recovered = _reading(power, True)
                warm = _reading(probe, 22000, "mCel")
                # Require the matching snapshot while the old Command is still live.
                fields(request("commands/" + old), status="accepted")
                fields(_response(conn, 504), status=504)
                expired = request("commands/" + old)
                fields(expired, status="outcome_timeout", failure_code="outcome_timeout")
                require(not expired.get("outcome_observation_id"), "cross-generation evidence")

                with closing(HTTPConnection("hearthd", 8080, timeout=16)) as next_conn:
                    fresh = _dispatch(next_conn, peer, power, False)
                    peer.report(False)
                    linked = _reading(power, False)
                    fields(_response(next_conn, 200), status="satisfied", command_id=fresh,
                           observation_id=linked, value=False)
                fields(request("commands/" + fresh), status="satisfied",
                       outcome_observation_id=linked)
                require(request("commands/" + old) == expired, "rewritten outcome")
                _history(power, [(False, initial), (True, recovered), (False, linked)])
                _history(probe, [(21500, cold), (22000, warm)])
                host("STOP")
    _durable(CASE / f"{name}.db", device, power, probe, old, fresh, [initial, recovered, linked])


def journey(case):
    require(case == "esphome", "unexpected case")
    _exercise("esphome-static", discovery=False)
    _exercise("esphome-mdns", discovery=True)
