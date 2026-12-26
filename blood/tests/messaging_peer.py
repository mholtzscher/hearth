"""Synthetic messaging peers for the egress-denied D6 network."""
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler
import json
import os
import socket
import ssl
from threading import Event, Lock, Thread

from providers import CASE, DISCORD, WEBHOOK, Gate, Server, require, unique

WHATSAPP = "api.whatsapp.com"
TOKEN = "synthetic-agent-token"
RECIPIENT = "user:fixture-creator"
TITLE = "Fixture alert"
SCRIPTS = {
    "discord": [
        ("held notification", 200, "10001"),
        ("independent function", 200, "10002"),
        ("held function", 200, "10003"),
        ("independent notification", 200, "10004"),
    ],
    "whatsapp": [
        ("first", 200, "wamid.first"),
        ("second", 200, "wamid.second"),
        ("redirect", 307, None),
        ("lost", None, None),
        ("invalid", 200, "invalid"),
        ("limited", 429, None),
        ("recovered", 200, "wamid.recovered"),
    ],
}


def _local(host):
    require(os.environ.get("HEARTH_ISOLATED_FIXTURE") == "1", "isolation required")
    addresses = socket.getaddrinfo(host, 443, type=socket.SOCK_STREAM)
    require(addresses, "missing provider alias")
    for family, kind, proto, _, address in addresses:
        require(family == socket.AF_INET and address[0] != "0.0.0.0", "local IPv4 required")
        with socket.socket(family, kind, proto) as probe:
            probe.bind((address[0], 0))


class _Script:
    def __init__(self, kind):
        self.host = {"discord": DISCORD, "whatsapp": WHATSAPP}[kind]
        self.steps = SCRIPTS[kind]
        self.gates = {name: Gate() for name, _, _ in self.steps}
        self.failed = Event()
        self.lock = Lock()
        self.connections = []

    def claim(self, connection):
        with self.lock:
            index = len(self.connections)
            require(index < len(self.steps), "extra submission")
            if self.host == WHATSAPP:
                require(connection not in self.connections, "reused HTTPS connection")
            self.connections.append(connection)
            return self.steps[index]


class _Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    whatsapp_replied = False

    def handle_one_request(self):
        # WhatsApp may reset after a complete reply. Keep listening for forbidden
        # reuse: the base handler assigns raw_requestline before parsing anything.
        self.raw_requestline = None
        try:
            super().handle_one_request()
        except ConnectionResetError:
            if not self.whatsapp_replied or self.raw_requestline is not None:
                raise
            self.close_connection = True

    def log_message(self, *args):
        pass

    def send_error(self, *args, **kwargs):
        self.server.exchange.failed.set()
        self.close_connection = True

    def do_POST(self):
        script = self.server.exchange
        name, status, receipt = script.claim(self.connection)
        whatsapp = script.host == WHATSAPP
        target = "/agent/v1/messages" if whatsapp else WEBHOOK + "?wait=true"
        require(self.request_version == "HTTP/1.1" and self.path == target, "POST target")
        size = int(self.headers["Content-Length"])
        require(0 < size <= 8192, "POST length")
        headers = {"Host": script.host, "Content-Length": str(size),
                   "Content-Type": "application/json", "Accept": "application/json"}
        if whatsapp:
            headers["Authorization"] = "Bearer " + TOKEN
        require(len(self.headers) == len(headers) and all(
            self.headers.get_all(key) == [value] for key, value in headers.items()
        ), "unexpected provider headers")
        if whatsapp:
            payload = {"messaging_product": "whatsapp", "to": RECIPIENT, "type": "text",
                       "text": {"body": TITLE + "\n\n" + name}}
        else:
            payload = {"embeds": [{"title": TITLE, "description": name}],
                       "allowed_mentions": {"parse": []}}
        require(json.loads(self.rfile.read(size), object_pairs_hook=unique) == payload,
                "unexpected provider payload")
        gate = script.gates[name]
        gate.arrived.set()
        if name.startswith("held ") or name == "first":
            require(gate.release.wait(6), "blocked submission watchdog")
        if status is None:
            self.close_connection = True
            return
        body = {"messages": [{"id": receipt}]} if whatsapp else {"id": receipt}
        data = json.dumps(body if receipt else {}).encode()
        self.send_response(status)
        if status == 307:
            self.send_header("Location", f"https://{WHATSAPP}/unexpected")
        if status == 429:
            self.send_header("Retry-After", "0")
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)
        self.whatsapp_replied = whatsapp


@contextmanager
def peers(kind):
    script = _Script(kind)
    _local(script.host)
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(CASE / "server.pem", CASE / "server.key")
    with Server(("0.0.0.0", 443), _Handler) as server:
        server.context, server.exchange = context, script
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield script.gates
        finally:
            for gate in script.gates.values():
                gate.release.set()
            server.shutdown()
            thread.join()
    require(not script.failed.is_set() and all(g.arrived.is_set() for g in script.gates.values()),
            "failed, missing or repeated provider request")
