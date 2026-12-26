"""GW2000 synthetic reports; call journey() only in the isolated fixture container."""
from contextlib import contextmanager
from datetime import datetime
import os
from queue import Queue
import signal
import socket
import subprocess
from threading import Event, Thread
from time import monotonic
from urllib.parse import urlencode

from household import credential, fields, host, inline, items, request, wait_ready, watchdog
from providers import CASE, require


BROKER = "station-broker"
TOPIC = "ecowitt/943cc64457a7"
PASSKEY = "0123456789abcdef" * 2
ADAPTER = "adapters/ecowitt"
TEMPERATURE = "Indoor Temperature"
HUMIDITY = "Indoor Humidity"
DOWN = "hearth.external_system_unavailable"
SILENT = "adapter.hearth-adapter-ecowitt.station_silent"
STALE = "adapter.hearth-adapter-ecowitt.measurement_stale"


def _configure():
    require(os.environ.get("HEARTH_ISOLATED_FIXTURE") == "1", "isolation required")
    address, = socket.gethostbyname_ex(BROKER)[2]
    require(address != "0.0.0.0", "private broker address")
    with socket.socket() as probe:
        probe.bind((address, 0))
    (CASE / "station.conf").write_text(f"""\
listener 1883 {address}
allow_anonymous true
persistence false
log_dest stderr
log_type all
""")
    credential("station-key", PASSKEY)
    inline("station", "ecowitt", "ecowitt", f"""\
      mqtt:
        url: mqtt://{BROKER}:1883
        topic: {TOPIC}
      station:
        gateway_name: Weather Station Gateway
        outdoor_array_name: Outdoor Weather Array
        passkey_file: /case/station-key
        upload_interval_seconds: 8
""")
    return address


@contextmanager
def _broker():
    # Private Mosquitto 2.x verbose diagnostics are consumed here only. The
    # publisher never subscribes, so SUBACK identifies the daemon's connection.
    events = Queue()

    def drain(stream):
        for line in stream:
            if "mosquitto version" in line and " running" in line:
                events.put("ready")
            elif "Sending SUBACK to" in line:
                events.put("subscribed")
            elif "Sending PUBLISH to" in line and "r1," in line and TOPIC in line:
                events.put("retained")
        events.put("exit")

    with subprocess.Popen(["mosquitto", "-c", "/case/station.conf"],
                          stdout=subprocess.DEVNULL, stderr=subprocess.PIPE,
                          text=True) as process:
        reader = Thread(target=drain, args=(process.stderr,))
        reader.start()
        try:
            require(events.get(timeout=5) == "ready", "broker startup")
            yield events
            require(process.poll() is None and events.empty(), "unexpected broker transition")
        finally:
            process.terminate()
            try:
                process.wait(timeout=5)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait()
                raise
            finally:
                reader.join()


def _publish(address, second, temp, humidity, *, retained=False, key=PASSKEY):
    # v0.46 adapters/ecowitt/provider/report.go: identity plus two gateway fields.
    report = urlencode(dict(PASSKEY=key, stationtype="GW2000B_V3.3.2",
                            dateutc=f"2025-01-01 12:00:{second:02d}",
                            tempinf=temp, humidityin=humidity))
    command = ["mosquitto_pub", "-h", address, "-p", "1883", "-V", "mqttv311",
               "-q", "1", "-t", TOPIC, "-s"]
    if retained:
        command.append("-r")
    subprocess.run(command, input=report.encode(), check=True, timeout=5,
                   stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)


def _entities():
    rows = items("entities", units="canonical")
    result = {row["adapter_name"]: row for row in rows}
    require(len(rows) == len(result) == 19, "station registration")
    for row in rows:
        fields(row, adapter_id="ecowitt")
    return result[TEMPERATURE], result[HUMIDITY]


def _history(row):
    return items(f"entities/{row['id']}/state/history", disposition="all")


def _at(record):
    return datetime.fromisoformat(record["observed_at"].replace("Z", "+00:00"))


def _reading(value, previous):
    while True:
        temp, humidity = _entities()
        state = temp["state"]
        if state and state["value"] == value:
            break
        require(state == previous, "unexpected station evidence")
    fields(temp["availability"], status="available")
    health = request(ADAPTER)["health"]
    fields(health, status="healthy")
    latest = items(ADAPTER + "/health/history")[0]
    fields(latest, status="healthy")
    available = items(f"entities/{temp['id']}/availability/history")[0]
    fields(available, status="available", source="entity_report")
    observed = _history(temp)[0]
    fields(observed, disposition="applied", value=value, observation_id=state["observation_id"])
    require(_at(latest) <= _at(available) <= _at(observed), "station evidence order")
    return temp, humidity


def _outage(reason, before):
    while True:
        health = request(ADAPTER)["health"]
        if health["status"] == "unhealthy" and health["reason"]["code"] == reason:
            break
        if reason == SILENT:
            fields(health, status="unhealthy")
            fields(health["reason"], code=DOWN)
        Event().wait(0.1)
    for old, current in zip(before, _entities()):
        fields(current, id=old["id"], state=old["state"])
        fields(current["availability"], status="unavailable")


def _live(address):
    _publish(address, 1, 68, 43)
    temp, humidity = _reading(20000, None)
    while humidity["state"] is None:
        _, humidity = _entities()
    fields(humidity["state"], value=43)
    fields(humidity["availability"], status="available")
    _publish(address, 1, 68, 43)  # Exact redelivery cannot append an Observation.
    previous = temp["state"]
    # Keep the station live at its configured cadence while humidity ages out.
    # The public stale transition, not elapsed wall time, releases the outage.
    start = monotonic()
    for index in range(1, 6):
        Event().wait(max(0, start + 8 * index - monotonic()))
        _publish(address, 1 + 8 * index, 68 + 9 * index, "invalid")
        temp, sibling = _reading(20000 + 5000 * index, previous)
        previous = temp["state"]
        fields(sibling, state=humidity["state"])
        if sibling["availability"]["status"] == "unavailable":
            require(index >= 3, "premature stale measurement")
            fields(sibling["availability"]["reason"], code=STALE)
            break
    else:
        raise AssertionError("measurement never expired")
    require(len(_history(temp)) == index + 1, "retained or duplicate report applied")
    return temp, sibling


def journey(case="station"):
    require(case == "station", "unexpected case")
    previous = signal.signal(signal.SIGALRM, watchdog)
    signal.alarm(120)
    try:
        address = _configure()
        with _broker() as events:
            _publish(address, 0, 50, 98, retained=True)
            host("START create")
            wait_ready()
            require(events.get(timeout=10) == "subscribed", "station subscription")
            require(events.get(timeout=5) == "retained", "missing retained replay")
            fields(request(ADAPTER)["health"], status="unknown")
            for row in _entities():
                fields(row, state=None)
            before = _live(address)
            history = _history(before[0])
        _outage(DOWN, before)
        with _broker() as events:
            require(events.get(timeout=30) == "subscribed", "missing resubscription")
            _publish(address, 50, 41, 99, key="f" * 32)
            _outage(SILENT, before)
            require(_history(before[0]) == history, "sealed generation published")
            _publish(address, 51, 59, "invalid")
            temp, sibling = _reading(15000, before[0]["state"])
            fields(temp, id=before[0]["id"])
            fields(sibling, id=before[1]["id"], state=before[1]["state"])
            require(_history(temp)[1:] == history, "unexpected recovery Observation")
            only, = _history(sibling)
            fields(only, value=43, observation_id=sibling["state"]["observation_id"])
            transitions = items(ADAPTER + "/health/history")
            healthy = [row for row in transitions if row["status"] == "healthy"]
            require(len(healthy) == 2, "recovered without fresh evidence")
            silent, down = transitions[1:3]
            for row, reason in ((silent, SILENT), (down, DOWN)):
                fields(row, status="unhealthy")
                fields(row["reason"], code=reason)
            require(_at(healthy[1]) <= _at(down) <= _at(silent) <= _at(healthy[0]),
                    "generation health order")
            host("STOP")
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)
