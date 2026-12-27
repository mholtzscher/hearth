"""Synthetic ESPHome Native API 1.19 device for the isolated provider runner."""
from contextlib import contextmanager
import secrets
import struct

import api_options_pb2
import api_pb2 as api
from cryptography.exceptions import InvalidTag
from noise.connection import NoiseConnection
from noise.exceptions import NoiseInvalidMessage

from providers import require


NAME = "esphome-device"
MAC = "02:00:00:00:00:ab"
COMPACT = MAC.replace(":", "")
RELAY = 0x12345678
PROBE = 0x87654321


def _read(conn, length):
    data = bytearray()
    while len(data) < length:
        chunk = conn.recv(length - len(data))
        require(chunk, "unexpected Native API EOF")
        data.extend(chunk)
    return bytes(data)


def _frame(conn):
    marker, size = struct.unpack(">BH", _read(conn, 3))
    require(marker == 1, "expected encrypted Native API")
    return _read(conn, size)


def _send(conn, payload):
    conn.sendall(struct.pack(">BH", 1, len(payload)) + payload)


def _handshake(conn, key, reject=False):
    conn.settimeout(16)
    require(_frame(conn) == b"", "expected empty client hello")
    _send(conn, f"\x01{NAME}\0{COMPACT}\0".encode())
    message = _frame(conn)
    require(message[:1] == b"\0", "invalid handshake status")
    noise = NoiseConnection.from_name(b"Noise_NNpsk0_25519_ChaChaPoly_SHA256")
    noise.set_as_responder()
    noise.set_psks(key)
    noise.set_prologue(b"NoiseAPIInit\0\0")
    noise.start_handshake()
    try:
        payload = noise.read_message(message[1:])
    except (InvalidTag, NoiseInvalidMessage):
        if not reject:
            raise
        _send(conn, b"\x01Handshake MAC failure")
        require(conn.recv(1) == b"", "traffic after authentication failure")
        return
    require(not reject and not payload, "unexpected handshake acceptance or data")
    _send(conn, b"\0" + noise.write_message())
    require(noise.handshake_finished, "incomplete handshake")
    return noise


def reject_authentication(listener):
    conn, _ = listener.accept()
    with conn:
        _handshake(conn, secrets.token_bytes(32), reject=True)


def _id(message):
    number = message.DESCRIPTOR.GetOptions().Extensions[api_options_pb2.id]
    require(number > 0, "missing Native API message ID")
    return number


class _Device:
    def __init__(self, conn, noise):
        self.conn = conn
        self.noise = noise

    def send(self, message):
        data = message.SerializeToString()
        packet = struct.pack(">HH", _id(message), len(data)) + data
        _send(self.conn, self.noise.encrypt(packet))

    def expect(self, kind):
        while True:
            packet = self.noise.decrypt(_frame(self.conn))
            number, size = struct.unpack_from(">HH", packet)
            require(size == len(packet) - 4, "Native API payload length")
            if number == _id(api.PingRequest):
                self.send(api.PingResponse())
                continue
            require(number == _id(kind), "unexpected Native API request")
            return kind.FromString(packet[4:])

    def register(self):
        hello = self.expect(api.HelloRequest)
        require(hello.api_version_major == 1, "Native API version")
        self.send(api.HelloResponse(api_version_major=1, api_version_minor=19,
                                    name=NAME, server_info="2026.10.2"))
        self.expect(api.DeviceInfoRequest)
        self.send(api.DeviceInfoResponse(name=NAME, mac_address=MAC.upper(),
                                         esphome_version="2026.10.2", model="ESP32"))
        self.expect(api.ListEntitiesRequest)
        self.send(api.ListEntitiesSwitchResponse(key=RELAY, name="Relay", object_id="relay"))
        self.send(api.ListEntitiesSensorResponse(
            key=PROBE, name="Probe", object_id="probe", device_class="temperature",
            unit_of_measurement="°C", accuracy_decimals=1))
        self.send(api.ListEntitiesDoneResponse())
        self.expect(api.SubscribeStatesRequest)

    def command(self, value):
        command = self.expect(api.SwitchCommandRequest)
        require(command.key == RELAY and command.device_id == 0 and command.state is value,
                "incorrect switch dispatch")

    def report(self, value, temperature=None):
        self.send(api.SwitchStateResponse(key=RELAY, state=value))
        if temperature is not None:
            self.send(api.SensorStateResponse(key=PROBE, state=temperature))


@contextmanager
def generation(listener, key):
    conn, _ = listener.accept()
    with conn:
        peer = _Device(conn, _handshake(conn, key))
        peer.register()
        yield peer
