"""Synthetic VeSync peer based on v0.46 adapters/levoit/provider."""
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler
import json
import re
import ssl
from threading import Event, Lock, Thread
from time import monotonic
from uuid import NAMESPACE_DNS, uuid5

from providers import CASE, Gate, Server, isolated, require, unique


HOST = "smartapi.vesync.com"
CREDENTIALS = dict(email="synthetic@example.com", password="password")
TERMINAL = "2" + uuid5(NAMESPACE_DNS, "hearth-adapter-levoit/" + CREDENTIALS["email"]).hex
AUTH = "/globalPlatform/api/accountAuth/v1/authByPWDOrOTM"
LOGIN = "/user/api/accountManage/v1/loginByAuthorizeCode4Vesync"
LIST = "/cloud/v1/deviceManaged/devices"
BYPASS = "/cloud/v2/deviceManaged/bypassV2"
PATHS = (AUTH, LOGIN, LIST, BYPASS, BYPASS, BYPASS, LIST, BYPASS)
SESSION = dict(accountID="final-account", token="final-token")


def _exchange(index, trace):
    body = dict(acceptLanguage="en", timeZone="UTC")
    if index < 2:
        prefix = "APP" + TERMINAL[28:32]
        require(re.fullmatch(prefix + r"[0-9]{10}-0000" + str(index + 1), trace), "auth trace")
        body.update(method=PATHS[index].split("/")[-1], accountID="", token="",
                    clientInfo="pyvesync", clientType="vesyncApp", clientVersion="VeSync 5.6.60",
                    debugMode=False, osInfo="Android", terminalId=TERMINAL, userCountryCode="US")
        if index == 0:
            # Fixed password vector from client_test.go.
            body.update(email=CREDENTIALS["email"], password="5f4dcc3b5aa765d61d8327deb882cf99",
                        authProtocolType="generic", appID="eldodkfj", sourceAppID="eldodkfj")
            return body, dict(accountID="stage-one", authorizeCode="synthetic-authorization")
        body.update(authorizeCode="synthetic-authorization", emailSubscriptions=False)
        return body, dict(**SESSION, countryCode="US", currentRegion="US")

    require(re.fullmatch(r"[0-9]{10}", trace), "cloud trace")
    body.update(**SESSION, appVersion="5.6.60", phoneBrand="pyvesync", phoneOS="Android")
    if PATHS[index] == LIST:
        body.update(method="devices", pageNo=1, pageSize=100)
        device = dict(cid="purifier", deviceName="Study", deviceType="Core400S",
                      configModule="module", connectionStatus="online", deviceRegion="US")
        return body, dict(pageNo=1, total=1, list=[device])

    body.update(method="bypassV2", cid="purifier", deviceId="purifier", configModule="module",
                configModel="module", debugMode=False, userCountryCode="US")
    if index in (4, 5):
        body["payload"] = dict(method="setSwitch", source="APP", data=dict(enabled=True, id=0))
        return body, dict(code=11 if index == 4 else 0)
    body["payload"] = dict(method="getPurifierStatus", source="APP", data={})
    return body, dict(code=0, result=dict(enabled=False, mode="manual", level=2,
                      configuration=dict(display=True), child_lock=False,
                      air_quality_value=4 if index == 3 else 9, filter_life=80))


class _Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send_error(self, *args, **kwargs):
        self.server.exchange.failed.set()
        self.close_connection = True

    def do_POST(self):
        peer = self.server.exchange
        require(self.headers.get_all("Host") == [HOST] and "Authorization" not in self.headers
                and self.headers.get_all("Content-Type") == ["application/json; charset=UTF-8"],
                "provider headers")
        length, = self.headers.get_all("Content-Length")
        require("Transfer-Encoding" not in self.headers and 0 < int(length) <= 4096, "framing")
        body = json.loads(self.rfile.read(int(length)), object_pairs_hook=unique)
        with peer.lock:
            index = peer.count
            require(index < len(PATHS) and self.path == PATHS[index], "provider sequence")
            if index >= 2:
                require(self.headers.get_all("User-Agent") == ["okhttp/3.12.1"], "cloud agent")
            expected, result = _exchange(index, body.pop("traceId"))
            require(json.dumps(expected, sort_keys=True) == json.dumps(body, sort_keys=True),
                    "provider packet")
            if index == 3:
                peer.initial = monotonic()
            if index == 6:
                require(monotonic() - peer.initial >= 30, "premature poll")
            peer.count += 1
        if index in peer.gates:
            gate = peer.gates[index]
            gate.arrived.set()
            require(gate.release.wait(4), "missing response release")
        data = json.dumps(dict(code=0, result=result)).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)


@contextmanager
def provider():
    isolated([HOST])
    context = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
    context.load_cert_chain(CASE / "server.pem", CASE / "server.key")
    with Server(("0.0.0.0", 443), _Handler) as peer:
        peer.context = context
        peer.exchange = peer
        peer.failed, peer.lock, peer.count = Event(), Lock(), 0
        peer.gates = {step: Gate() for step in (4, 5, 7)}
        thread = Thread(target=peer.serve_forever)
        thread.start()
        try:
            yield peer
        finally:
            for gate in peer.gates.values():
                gate.release.set()
            peer.shutdown()
            thread.join()
    require(peer.count == len(PATHS) and not peer.failed.is_set(), "VeSync sequence")
