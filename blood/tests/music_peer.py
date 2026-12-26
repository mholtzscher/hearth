"""Strict Music Assistant HTTP transcript for the isolated packaged fixture."""
from collections import deque
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, HTTPServer
import json
from threading import Thread

from providers import isolated, require


HOST = "music-assistant"
TOKEN = "synthetic-music-token"
LIMIT = 256 * 1024


def encoded(value):
    return json.dumps(value, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def unique(pairs):
    obj = dict(pairs)
    require(len(obj) == len(pairs), "duplicate RPC key")
    return obj


class Transcript:
    def __init__(self, player):
        self.player = player
        self.pending = deque()
        self.seen = set()
        self.current = None
        self.failed = False

    def expect(self, method, args, result, *, status=200, size=None, before=None):
        data = encoded(result)
        if size is not None:
            require(len(data) <= size <= LIMIT + 1, "response fixture bound")
            data = data.ljust(size)
        self.pending.append((method, args, status, data, before))

    def answer(self, rpc):
        require(set(rpc) == {"message_id", "command", "args"}, "RPC shape")
        key = rpc["message_id"]
        require(isinstance(key, str) and key, "missing message ID")
        if rpc["command"] == "players/all":
            require(encoded(rpc["args"]) == encoded({"return_unavailable": True}), "inventory")
            return 200, encoded([self.player])
        require(self.pending, "unplanned RPC or replay")
        if self.current is None:
            require(key not in self.seen, "reused ID")
            self.current = key
            self.seen.add(key)
        method, args, status, data, before = self.pending.popleft()
        require(key == self.current and rpc["command"] == method, "RPC order or ID")
        require(encoded(rpc["args"]) == encoded(args), "RPC arguments")
        if before:
            before(key)
        return status, data

    def complete(self, key):
        require(not self.failed and not self.pending and key == self.current, "RPC transcript")
        self.current = None


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send_error(self, *args, **kwargs):
        self.server.script.failed = True

    def do_POST(self):
        require(self.path == "/api" and self.headers.get_all("Host") == [HOST + ":8095"],
                "Music Assistant origin")
        require(self.headers.get_all("Authorization") == ["Bearer " + TOKEN], "bearer")
        require(self.headers.get_all("Content-Type") == ["application/json"], "RPC type")
        require("Transfer-Encoding" not in self.headers, "RPC framing")
        length, = self.headers.get_all("Content-Length")
        require(length.isdecimal() and 0 < int(length) <= 4096, "RPC size")
        data = self.rfile.read(int(length))
        require(len(data) == int(length), "short RPC")
        status, body = self.server.script.answer(json.loads(data, object_pairs_hook=unique))
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)


class Server(HTTPServer):
    def get_request(self):
        conn, address = super().get_request()
        conn.settimeout(5)
        return conn, address

    def handle_error(self, request, client_address):
        self.script.failed = True


@contextmanager
def provider(player):
    isolated([HOST])
    with Server((HOST, 8095), Handler) as server:
        server.script = Transcript(player)
        thread = Thread(target=server.serve_forever)
        thread.start()
        try:
            yield server.script
        finally:
            server.shutdown()
            thread.join()
    script = server.script
    require(not script.failed and not script.pending and script.current is None, "unfinished RPCs")
