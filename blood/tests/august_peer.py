"""Synthetic v0.46 August and passive PubNub exchanges; isolated TLS only."""
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler
import json
import ssl
from threading import Event, Lock, Thread

from providers import CASE, Gate, Server, isolated, require

API = "api-production.august.com"
PUSH = "ps.pndsn.com"
INSTALL = "00000000-0000-4000-8000-000000000001"
OWNER = dict(email="synthetic@example.com", password=" password with spaces ")
LOCK = "1" * 32
TOKEN = "synthetic-session"
APP = "79fd0eb6-381d-4adf-95a0-47721289d1d9"
CHANNEL = "synthetic-front"
SUB = "/v2/subscribe/sub-c-1030e062-0ebe-11e5-a5c2-0619f8945a4f/" + CHANNEL + "/0"
DETAIL = "/locks/" + LOCK
MINE = "/users/locks/mine"
ACCESS = "X-August-Access-Token"
HEADERS = {
    "X-August-Api-Key": APP, "X-Kease-Api-Key": APP,
    "X-August-Branding": "august", "X-August-Country": "US",
    "Accept-Version": "0.0.1", "Content-Type": "application/json",
    "User-Agent": "August/Luna-22.17.0 (Android; SDK 31; gphone64_arm64)",
}
ROUTES = (
    (API, "POST", "/session"), (API, "GET", MINE), (API, "GET", DETAIL),
    (API, "GET", DETAIL + "/status"),
    (PUSH, "GET", SUB + "?tt=0&uuid=hearth-august"),
    (PUSH, "GET", SUB + "?tr=1&tt=123&uuid=hearth-august"),
)
RECONNECT = ROUTES + ((API, "GET", MINE), (API, "GET", DETAIL))
BATCH = ROUTES + (
    (API, "GET", DETAIL),
    (PUSH, "GET", SUB + "?tr=1&tt=124&uuid=hearth-august"),
)


def _validate(index, request):
    host, method, target = request.server.routes[index]
    headers = request.headers
    require(headers.get_all("Host") == [host] and request.command == method
            and request.path == target and request.requestline.split()[1] == target,
            "unexpected August route")
    require(not any(k in headers for k in ("Authorization", "Cookie", "Transfer-Encoding")),
            "unexpected framing or credentials")
    if method == "GET":
        require(headers.get_all("Content-Length", []) in ([], ["0"]), "unexpected GET body")
    if host == PUSH:
        require(not any(k.lower().startswith(("x-august-", "x-kease-")) for k in headers),
                "August headers on subscription")
        return
    for key, value in HEADERS.items():
        require(headers.get_all(key) == [value], "August client identity")
    if method == "GET":
        require(headers.get_all(ACCESS) == [TOKEN], "August session")
        return
    require(headers.get_all(ACCESS, []) in ([], [""]), "unexpected login token")
    size, = headers.get_all("Content-Length")
    require(size.isdecimal() and 0 < int(size) <= 1024, "login size")
    expected = dict(installId=INSTALL, identifier="email:" + OWNER["email"],
                    password=OWNER["password"])
    require(json.loads(request.rfile.read(int(size))) == expected, "login identity")


def _reply(index, batch):
    status = dict(status="locked", doorState="closed", dateTime="2020-01-01T00:00:00Z")
    cached = dict(status="unlocked", doorState="open", dateTime="2020-01-02T00:00:00Z")
    if index == 0:
        return 200, dict(vPassword=True, vInstallId=True, expiresAt="2099-01-01T00:00:00Z")
    if index == 1 or (not batch and index == 6):
        return 200, {key: dict(LockName="Front", UserType="superuser")
                     for key in (LOCK, "2" * 32)}
    if index == 3:
        return 200, status
    if index in (4, 5):
        if not batch and index == 5:
            return 503, {}  # Subscription loss forces inventory and detail resync.
        offline = dict(cached, LockID=LOCK, error=dict(restCode=98, name="ERRNO_BRIDGE_OFFLINE"))
        if index == 4:
            messages = [] if batch else [offline]
            cursor = "123"
        else:
            # Offline must invalidate the lock before the status hint requests recovery.
            messages = [offline, dict(cached, LockID=LOCK)]
            cursor = "124"
        return 200, dict(t=dict(t=cursor, r=1),
                         m=[dict(c=CHANNEL, e=0, d=data) for data in messages])
    online = index == 2
    bridge = dict(operative=True)
    if online:
        bridge["status"] = dict(current="online")
    return 200, dict(LockID=LOCK, LockName="Front", skuNumber="AUG-SL05-M01-G01",
                     currentFirmwareVersion="synthetic", pubsubChannel=CHANNEL,
                     battery=0.7157 if online else 0.25, Bridge=bridge,
                     LockStatus=status if online else cached)


class _Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send_error(self, *args, **kwargs):
        self.server.failed.set()

    def do_GET(self):
        peer = self.server
        with peer.lock:
            # The live subscription and the one coalesced detail request race.
            if peer.batch and peer.index >= 6 and self.headers.get("Host") == PUSH:
                index = 7
                require(not peer.next_cursor, "duplicate subscription")
                peer.next_cursor = True
            else:
                index = peer.index
                require(index < peer.limit, "extra August request")
                peer.index += 1
            _validate(index, self)
        if index in peer.gates:
            gate = peer.gates[index]
            gate.arrived.set()
            require(gate.release.wait(60 if peer.batch and index == 7 else 8), "August barrier")
        if peer.batch and index == 7:
            return  # Held until STOP.
        code, body = _reply(index, peer.batch)
        data = json.dumps(body).encode()
        self.send_response(code)
        if index == 0:
            self.send_header(ACCESS, TOKEN)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    do_POST = do_GET


@contextmanager
def provider(*, batch):
    isolated([API, PUSH])
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(CASE / "server.pem", CASE / "server.key")
    with Server(("0.0.0.0", 443), _Handler) as peer:
        peer.context, peer.exchange = context, peer
        peer.failed, peer.lock, peer.index = Event(), Lock(), 0
        peer.batch = batch
        peer.routes = BATCH if batch else RECONNECT
        peer.limit = len(peer.routes) - int(batch)
        peer.next_cursor = False
        peer.gates = {index: Gate() for index in ((4, 5, 6, 7) if batch else (4, 5, 7))}
        thread = Thread(target=peer.serve_forever)
        thread.start()
        try:
            yield peer
        finally:
            for gate in peer.gates.values():
                gate.release.set()
            peer.shutdown()
            thread.join()
    require(peer.index == peer.limit and peer.next_cursor == batch
            and not peer.failed.is_set(), "August sequence")
