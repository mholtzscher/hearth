"""Synthetic Pirate Weather peer. Call journey() on the isolated controller thread."""
from contextlib import closing, contextmanager
from http.client import HTTPConnection
from http.server import BaseHTTPRequestHandler
import json
import os
import signal
import socket
import ssl
from threading import Event, Lock, Thread
from time import time
from urllib.parse import parse_qs, urlsplit

from household import credential, fields, host, inline, items, request, wait_ready, watchdog
from providers import CASE, Gate, Server, require


HOST = "api.pirateweather.net"
KEY = "synthetic-weather-key"
ADAPTER = "pirateweather-home"
EXCLUDES = ("minutely,alerts", "currently,minutely,daily,alerts",
            "currently,minutely,hourly,alerts")


def _response(index):
    # Synthetic v0.46 tests/journeys/pirateweather data, with distinct live results.
    now = int(time())
    body = {"flags": {"units": "si"}, "timezone": "UTC"}
    if index == 0:
        body["currently"] = dict(time=now, temperature=12.345, apparentTemperature=11,
                                 humidity=0.42, pressure=1013, windSpeed=3, windGust=5,
                                 windBearing=180, precipIntensity=0, precipProbability=0.2,
                                 cloudCover=0.3, uvIndex=2)
    if index != 2:
        body["hourly"] = {"data": [
            dict(time=now // 3600 * 3600, temperature=21.5 if index else 12.5, icon="rain")
        ]}
    if index != 1:
        body["daily"] = {"data": [
            dict(time=now // 86400 * 86400, temperatureMin=9 if index else 4,
                 temperatureMax=15, icon="rain")
        ]}
    return body


class _Peer(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass  # Never log provider targets.

    def send_error(self, *args, **kwargs):
        self.server.exchange.failed.set()

    def do_GET(self):
        x = self.server.exchange
        require(self.headers.get_all("Host") == [HOST], "provider host")
        require(self.headers.get_all("Apikey") == [KEY] and "Authorization" not in self.headers,
                "provider credentials")
        target = urlsplit(self.path)
        require(target.path == "/forecast/KeyInHeader/45.42,-75.69"
                and not (target.scheme or target.netloc or target.fragment), "forecast path")
        query = parse_qs(target.query, keep_blank_values=True, strict_parsing=True)
        with x.lock:
            index = x.count
            require(index == x.allowed and index < len(EXCLUDES), "unexpected acquisition")
            require(query == dict(units=["si"], version=["2"], lang=["en"],
                                  exclude=[EXCLUDES[index]]), "forecast query")
            x.count += 1
        if index == 0:
            x.poll.arrived.set()
            require(x.poll.release.wait(7), "registration barrier")
        data = json.dumps(_response(index)).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


@contextmanager
def _provider():
    require(os.environ.get("HEARTH_ISOLATED_FIXTURE") == "1", "isolation required")
    for family, kind, proto, _, address in socket.getaddrinfo(HOST, 443, type=socket.SOCK_STREAM):
        require(family == socket.AF_INET and address[0] != "0.0.0.0", "local IPv4 required")
        with socket.socket(family, kind, proto) as probe:
            probe.bind((address[0], 0))
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(CASE / "server.pem", CASE / "server.key")
    with Server(("0.0.0.0", 443), _Peer) as server:
        server.context = context
        server.exchange = server
        server.failed, server.lock, server.poll = Event(), Lock(), Gate()
        server.count = server.allowed = 0
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield server
        finally:
            server.poll.release.set()
            server.shutdown()
            thread.join()
    require(server.count == 3 and not server.failed.is_set(), "provider sequence")


def _invoke(key, arguments, peer, index):
    path = f"adapters/{ADAPTER}/functions/{key}"
    descriptor = request(path)
    fields(descriptor, adapter_id=ADAPTER, function_key=key, callable=True)
    body = dict(catalog_revision=descriptor["catalog_revision"], arguments=arguments)
    with peer.lock:
        peer.allowed = index
    with closing(HTTPConnection("hearthd", 8080, timeout=17)) as conn:
        conn.request("POST", f"/v1/{path}/invocations", json.dumps(body),
                     {"Content-Type": "application/json"})
        response = conn.getresponse()
        require(response.status == 200, "Function HTTP status")
        invocation = json.load(response)
    require(peer.count == index + 1 and not peer.failed.is_set(), "missing fresh forecast")
    fields(invocation, status="succeeded", function_key=key, adapter_id=ADAPTER, **body)
    result = invocation["result"]
    fields(result, location_name="Home Weather", timezone="UTC")
    period, = result["periods"]
    if index == 1:
        fields(period, temperature=21.5, icon="rain")
    else:
        fields(period, temperature_min=9, temperature_max=15, icon="rain")
    fields(request("adapter-function-invocations/" + invocation["id"]),
           id=invocation["id"], result=result, status="succeeded")


def _entities():
    rows = items("entities", units="canonical")
    entities = {row["adapter_name"]: row for row in rows}
    require(len(entities) == len(rows) == 13, "weather registration")
    for row in rows:
        fields(row, adapter_id=ADAPTER)
    return entities


def _run(peer):
    credential("pirate-key", KEY)
    inline("pirate", "pirateweather", ADAPTER, f"""\
      api_key_file: /case/pirate-key
      location: {{name: Home Weather, latitude: 45.42, longitude: -75.69}}
      poll_interval: 1h
""")
    host("START create")
    wait_ready()
    require(peer.poll.arrived.wait(10), "missing initial acquisition")
    registered = _entities()
    for row in registered.values():
        fields(row, state=None)
    peer.poll.release.set()
    while True:
        initial = _entities()
        if all(row["state"] is not None for row in initial.values()):
            break
    for name, row in initial.items():
        fields(row, id=registered[name]["id"])
        fields(row["availability"], status="available")
        require(row["state"]["observation_id"], "missing periodic Observation")
    fields(initial["Temperature"]["state"], value=12345)
    hourly, = initial["Hourly forecast"]["state"]["value"]["periods"]
    daily, = initial["Daily forecast"]["state"]["value"]["periods"]
    fields(hourly, condition="rain", temperature=12.5)
    fields(daily, condition="rain", temperature_min=4, temperature_max=15)
    for index, (key, args) in enumerate((("get_hourly_forecast", {"hours": 1}),
                                         ("get_daily_forecast", {"days": 1})), 1):
        _invoke(key, args, peer, index)
        for name, row in _entities().items():
            fields(row, id=initial[name]["id"], state=initial[name]["state"])
    host("STOP")


def journey(case="pirate"):
    require(case == "pirate", "unexpected case")
    previous = signal.signal(signal.SIGALRM, watchdog)
    signal.alarm(60)
    try:
        with _provider() as peer:
            _run(peer)
    finally:
        signal.alarm(0)
        signal.signal(signal.SIGALRM, previous)
