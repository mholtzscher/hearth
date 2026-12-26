"""Synthetic zwave-js-server 3.10.1, schema 29 (v0.46 scene-session fixture)."""
from contextlib import contextmanager
import json

from websocket_peer import require, send, upgrade


HOME = 439041101
DIMMER = 23
CURRENT = {"commandClass": 37, "property": "currentValue"}
TARGET = {"commandClass": 37, "property": "targetValue"}
DIMMER_CURRENT = {"commandClass": 38, "property": "currentValue"}
DIMMER_TARGET = {"commandClass": 38, "property": "targetValue"}
SCENE = {"commandClass": 91, "property": "scene", "propertyKey": "001"}


def _dimmer(level):
    return {
        "nodeId": DIMMER, "index": 0, "ready": True, "status": 4,
        "interviewStage": "Complete", "isControllerNode": False, "isListening": True,
        "name": "Hallway Dimmer", "label": "Dimmer", "endpoints": [{"index": 0}],
        "values": [
            dict(DIMMER_CURRENT, value=level, metadata=dict(
                type="number", readable=True, writeable=False, min=0, max=99)),
            dict(DIMMER_TARGET, value=level, metadata=dict(
                type="number", readable=False, writeable=True)),
        ],
    }


def _snapshot(dimmer_level=None):
    switch = {
        "nodeId": 12, "index": 0, "ready": True, "status": 4,
        "interviewStage": "Complete", "isControllerNode": False, "isListening": True,
        "name": "Hallway Switch", "label": "Scene Switch", "endpoints": [{"index": 0}],
        "values": [
            dict(CURRENT, value=False, metadata=dict(type="boolean", readable=True, writeable=False)),
            dict(TARGET, value=False, metadata=dict(type="boolean", readable=False, writeable=True)),
            dict(SCENE, value=0, metadata=dict(type="number", readable=True, writeable=False,
                 label="Scene 001", states={"0": "KeyPressed", "3": "KeyPressed2x"})),
        ],
    }
    sleeping = dict(switch, nodeId=9, isListening=False, status=1, name="Sleeping Switch")
    nodes = [switch, sleeping]
    if dimmer_level is not None:
        nodes.append(_dimmer(dimmer_level))
    return {"state": {"controller": {"homeId": HOME}, "driver": {"ready": True},
                      "nodes": nodes}}


def _frame(reader):
    # websocket_peer.expect requires known bytes. Read the client's chosen
    # messageId and JSON key order, accepting only small, masked final frames.
    header = reader.read(2)
    if not header:
        return None, b""
    flags, length = header
    require(flags in (0x81, 0x88, 0x89) and length & 128, "unexpected WebSocket frame")
    size = length & 127
    if size >= 126:
        require(flags == 0x81 and size == 126, "invalid request length")
        size = int.from_bytes(reader.read(2), "big")
        require(126 <= size <= 4096, "oversize or noncanonical request")
    mask = reader.read(4)
    payload = reader.read(size)
    require(len(mask) == 4 and len(payload) == size, "truncated frame")
    return flags, bytes(value ^ mask[i % 4] for i, value in enumerate(payload))


class Peer:
    def __init__(self, conn, reader, dimmer_level=None):
        self.conn = conn
        self.reader = reader
        self.dimmer_level = dimmer_level
        self.last = -1

    def _send(self, **message):
        send(self.conn, 0x81, json.dumps(message, separators=(",", ":")).encode())

    def _next(self):
        while True:
            flags, data = _frame(self.reader)
            if flags != 0x89:
                return flags, data
            send(self.conn, 0x8A, data)

    def _expect(self, command, **params):
        flags, data = self._next()
        require(flags == 0x81, "missing Z-Wave request")
        body = json.loads(data)
        key = body.pop("messageId")
        require(isinstance(key, str) and key.isascii() and key.isdecimal()
                and int(key) > self.last, "invalid request correlation")
        self.last = int(key)
        require(body == dict(command=command, **params), "unexpected Z-Wave request")
        if "value" in params:
            require(type(body["value"]) is type(params["value"])
                    and body["value"] == params["value"], "expected typed write")
        return key

    def reply(self, key, **result):
        self._send(type="result", messageId=key, success=True, result=result)

    def listen(self):
        self._send(type="version", homeId=HOME, driverVersion="15.0.0",
                   serverVersion="3.10.1", minSchemaVersion=0, maxSchemaVersion=50)
        self.reply(self._expect("initialize", schemaVersion=29,
                                additionalUserAgentComponents={"hearth": "0.1.0"}))
        self.reply(self._expect("start_listening"), **_snapshot(self.dimmer_level))

    def update(self, value):
        self._send(type="event", event=dict(source="node", nodeId=12, event="value updated",
                                            args=dict(CURRENT, newValue=value, prevValue=not value)))

    def tap(self):
        self._send(type="event", event=dict(source="node", nodeId=12, event="value notification",
                                            args=dict(SCENE, value=3)))

    def write(self, value):
        return self._expect("node.set_value", nodeId=12, valueId=TARGET, value=value)

    def poll(self):
        return self._expect("node.poll_value", nodeId=12, valueId=CURRENT)

    def dimmer_write(self, value):
        return self._expect("node.set_value", nodeId=DIMMER, valueId=DIMMER_TARGET, value=value)

    def dimmer_poll(self):
        return self._expect("node.poll_value", nodeId=DIMMER, valueId=DIMMER_CURRENT)

    def closed(self):
        flags, _ = self._next()
        if flags == 0x88:
            require(self.reader.read(1) == b"", "traffic after close")
        else:
            require(flags is None, "unexpected request or replay")


@contextmanager
def generation(listener, dimmer_level=None):
    conn, _ = listener.accept()
    with conn, conn.makefile("rb") as reader:
        conn.settimeout(16)
        upgrade(conn, reader, "zwave")
        peer = Peer(conn, reader, dimmer_level)
        peer.listen()
        yield peer
        peer.closed()
