"""Synthetic HTTPS peers for the isolated household journey."""
from contextlib import contextmanager
from datetime import datetime, timedelta, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json
import os
from pathlib import Path
import select
import signal
import socket
import ssl
from threading import Event, Lock, Thread
from time import monotonic
from urllib.parse import parse_qs, urlsplit


WEATHER = "dataservice.accuweather.com"
DISCORD = "discord.com"
WEBHOOK = "/api/webhooks/123/not-a-real-secret"
CASE = Path("/case")
TITLE = "High tree pollen"
MESSAGE = "Tree pollen is high today"
RECEIPT = "123456789"
STATIONS = {"45.42,-75.69": "55487", "46.42,-75.69": "55488"}
HOME, NORTH = STATIONS.values()


def require(condition, explanation):
    if not condition:
        raise AssertionError(explanation)


def isolated(hosts=(WEATHER, DISCORD)):
    require(os.environ.get("HEARTH_ISOLATED_FIXTURE") == "1", "isolation required")
    for host in hosts:
        addresses = socket.getaddrinfo(host, 443, type=socket.SOCK_STREAM)
        require(addresses, "missing provider alias")
        for family, kind, proto, _, address in addresses:
            # A local bind verifies address ownership without connecting.
            require(family == socket.AF_INET and address[0] != "0.0.0.0",
                    "fixture requires local IPv4 aliases")
            with socket.socket(family, kind, proto) as probe:
                probe.bind((address[0], 0))


def forecast(key):
    # v0.46.0 tests/journeys/accuweather/journey_e2e_test.go:148-190
    def entries(count, category, level):
        return [
            dict(Name="AirQuality", Value=41, Category="Good", CategoryValue=1, Type="Ozone"),
            dict(Name="Grass", Value=3, Category="Low", CategoryValue=1),
            dict(Name="Ragweed", Value=0, Category="Low", CategoryValue=1),
            dict(Name="Tree", Value=count, Category=category, CategoryValue=level),
            dict(Name="Mold", Value=250, Category="Moderate", CategoryValue=2),
        ]

    days = ((120, "High", 4), (3, "Low", 1)) if key == HOME else (
        (120, "Moderate", 2), (600, "Extreme", 5))
    today = datetime.now(timezone.utc).date()
    return {"DailyForecasts": [
        {"Date": f"{today + timedelta(days=i)}T07:00:00+00:00", "AirAndPollen": entries(*tree)}
        for i, tree in enumerate(days)
    ]}


def unique(pairs):
    result = dict(pairs)
    require(len(result) == len(pairs), "duplicate Discord JSON field")
    return result


class Gate:
    def __init__(self):
        self.arrived = Event()
        self.release = Event()


class Exchange:
    def __init__(self):
        self.lock = Lock()
        self.post = Gate()
        self.location = Gate()
        self.pending_socket = None
        self.teardown = Event()
        self.failed = Event()
        self.posts = 0
        self.forecasts = {}
        self.restart()

    def restart(self):
        with self.lock:
            self.locations = set()
            previous = self.forecasts
            self.forecasts = {key: Gate() for key in STATIONS.values()}
            for gate in previous.values():
                gate.release.set()
            self.deadline = None

    def remaining(self, *, grace=0):
        require(not self.failed.is_set(), "provider validation failed")
        remaining = self.deadline + grace - monotonic()
        if remaining <= 0:
            raise TimeoutError("provider barrier")
        return remaining

    def check_pending(self):
        # The handler parks after reading the POST. Only the controller reads
        # this socket from then until the crash barrier is released.
        conn = self.pending_socket
        readable, _, errors = select.select([conn], [], [conn], 0)
        require(not readable and not errors and not conn.pending(),
                "Discord connection no longer idle before kill")

    def observe_close(self):
        self.pending_socket.settimeout(self.remaining())
        try:
            eof = self.pending_socket.recv(1) == b""
        except (ConnectionResetError, BrokenPipeError):
            # A TLS read may write a protocol response after the peer died.
            eof = True
        require(eof, "unexpected Discord data after kill")
        self.post.release.set()


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass  # Request targets contain credentials.

    def send_error(self, *args, **kwargs):
        self.server.exchange.failed.set()

    def reply(self, payload):
        body = json.dumps(payload).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        x = self.server.exchange
        require(self.headers.get_all("Host") == [WEATHER], "weather host")
        require(self.headers.get_all("Authorization") == ["Bearer test-weather-key"],
                "weather authorization")
        require(self.headers.get_all("Accept") == ["application/json"], "weather accept")
        target = urlsplit(self.path)
        query = parse_qs(target.query, keep_blank_values=True, strict_parsing=True)
        if target.path == "/locations/v1/cities/geoposition/search":
            coordinates, = query["q"]
            require(len(query) == 1, "location query")
            key = STATIONS[coordinates]
            with x.lock:
                require(key not in x.locations, "repeat location")
                x.locations.add(key)
                if x.deadline is None:
                    x.deadline = monotonic() + 7
                    # Arm the main controller even if START is still awaiting acknowledgement.
                    signal.setitimer(signal.ITIMER_REAL, x.remaining())
                if len(x.locations) == len(STATIONS):
                    x.location.arrived.set()
            require(x.location.release.wait(x.remaining(grace=1)), "location watchdog")
            if x.teardown.is_set():
                return
            self.reply({"Key": key, "LocalizedName": "Ottawa" if key == HOME else "North"})
            return

        key = target.path.split("/")[-1]
        require(target.path == f"/forecasts/v1/daily/5day/{key}", "forecast path")
        require(query == {"details": ["true"], "language": ["en-us"]}, "forecast query")
        with x.lock:
            gate = x.forecasts[key]
            require(key in x.locations and not gate.arrived.is_set(), "forecast sequence")
            timeout = x.remaining(grace=1)
            gate.arrived.set()
        require(gate.release.wait(timeout), "forecast watchdog")
        if not x.teardown.is_set() and gate is x.forecasts[key]:
            self.reply(forecast(key))

    def do_POST(self):
        x = self.server.exchange
        with x.lock:
            x.posts += 1
            require(x.posts == 1, "repeat Discord submission")
        require(self.headers.get_all("Host") == [DISCORD], "Discord host")
        require(self.path == WEBHOOK + "?wait=true", "Discord target")
        require(self.headers.get_content_type() == "application/json", "Discord media type")
        size = int(self.headers["Content-Length"])
        require(0 < size <= 8192, "Discord request size")
        body = json.loads(self.rfile.read(size), object_pairs_hook=unique)
        require(body == {"embeds": [{"title": TITLE, "description": MESSAGE}],
                         "allowed_mentions": {"parse": []}}, "Discord payload")
        x.pending_socket = self.connection
        timeout = x.remaining(grace=1)
        x.post.arrived.set()
        require(x.post.release.wait(timeout), "Discord watchdog")
        if not self.server.crash and not x.teardown.is_set():
            self.reply({"id": RECEIPT})


class Server(ThreadingHTTPServer):
    daemon_threads = False

    def get_request(self):
        conn, addr = super().get_request()
        conn.settimeout(8)
        tls = self.context.wrap_socket(conn, server_side=True, do_handshake_on_connect=False)
        return tls, addr

    def handle_error(self, request, client_address):
        self.exchange.failed.set()  # Never print request data or tracebacks.


@contextmanager
def providers(crash):
    isolated()
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(CASE / "server.pem", CASE / "server.key")
    x = Exchange()
    with Server(("0.0.0.0", 443), Handler) as server:
        server.context, server.exchange, server.crash = context, x, crash
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield x
        finally:
            signal.alarm(0)
            x.teardown.set()
            for gate in (*x.forecasts.values(), x.post, x.location):
                gate.release.set()
            server.shutdown()
            thread.join()
    require(not x.failed.is_set() and x.posts == 1, "provider request failure")
