"""Synthetic RFC 6455 peer for the disposable WebSocketLive executable."""

from base64 import b64encode
import hashlib
from http.client import parse_headers
import select
import socket
import struct
import subprocess
import sys
import time


GUID = b"258EAFA5-E914-47DA-95CA-C5AB0DC85B11"
LIMIT = 16 * 1024 * 1024


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def upgrade(conn, reader, scenario):
    require(reader.readline(1024) == b"GET / HTTP/1.1\r\n", "unexpected request")
    headers = parse_headers(reader)
    require(headers.get("Upgrade", "").lower() == "websocket", "missing upgrade")
    require(headers.get("Sec-WebSocket-Version") == "13", "wrong version")
    key = headers["Sec-WebSocket-Key"].encode("ascii")
    if scenario == "deadline":
        started = time.monotonic()
        require(reader.read(1) == b"", "expected upgrade cancellation")
        require(time.monotonic() - started >= 0.5, "premature timeout")
        return
    accept = b64encode(hashlib.sha1(key + GUID).digest())
    conn.sendall(b"HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\n"
                 b"Connection: Upgrade\r\nSec-WebSocket-Accept: " + accept + b"\r\n\r\n")


def send(conn, flags, data):
    size = len(data)
    if size < 126:
        header = bytes([flags, size])
    elif size <= 65535:
        header = struct.pack("!BBH", flags, 126, size)
    else:
        header = struct.pack("!BBQ", flags, 127, size)
    conn.sendall(header)
    conn.sendall(data)


def expect(reader, flags, data):
    opcode, length = reader.read(2)
    require(opcode == flags and length & 128, "unexpected or unmasked client frame")
    size = length & 127
    if size >= 126:
        size = int.from_bytes(reader.read(2 if size == 126 else 8), "big")
    require(size == len(data), "wrong frame length")
    mask = reader.read(4)
    require(len(mask) == 4, "truncated mask")
    # Compare complete blocks, retaining the mask phase at each 64 KiB boundary.
    for offset in range(0, size, 65536):
        block = data[offset:offset + 65536]
        wire = reader.read(len(block))
        key = (mask * ((len(block) + 3) // 4))[:len(block)]
        require(len(wire) == len(block) and
                int.from_bytes(wire, "big") ^ int.from_bytes(key, "big") ==
                int.from_bytes(block, "big"), f"payload mismatch at block {offset}")


def serve(conn, reader, child, scenario):
    upgrade(conn, reader, scenario)
    if scenario == "deadline":
        return
    if scenario == "binary":
        send(conn, 0x82, b"valid UTF-8")
        expect(reader, 0x88, b"")
        return
    if scenario == "fragment":
        send(conn, 0x01, b"a\xe2")
        send(conn, 0x89, b"ping")
        expect(reader, 0x8A, b"ping")
        send(conn, 0x80, b"\x82\xacz")
    else:
        payload = b"".join(f"{i:08x}".encode() + b"." * 4088 for i in range(LIMIT // 4096))
        send(conn, 0x01, payload[:LIMIT // 2])
        if scenario == "overflow":
            send(conn, 0x00, payload[LIMIT // 2:])
            send(conn, 0x80, b"!")
            expect(reader, 0x88, b"")
            return
        send(conn, 0x80, payload[LIMIT // 2:])
        # Hold back reads until the first write encounters backpressure.
        require(select.select([child.stdout], [], [], 15)[0] and child.stdout.read(1) == b"P",
                "client did not report a partial send")
        expect(reader, 0x81, payload)
    close = struct.pack("!H", 1000) + b"done"
    send(conn, 0x88, close)
    expect(reader, 0x88, close)
    require(reader.read(1) == b"", "unexpected replay after close")


def run(binary, scenario):
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        listener.listen(1)
        listener.settimeout(5)
        url = f"ws://127.0.0.1:{listener.getsockname()[1]}/"
        with subprocess.Popen([binary, url, scenario], stdout=subprocess.PIPE,
                              env={"NO_PROXY": "*", "no_proxy": "*"}) as child:
            try:
                conn, _ = listener.accept()
                with conn, conn.makefile("rb") as reader:
                    conn.settimeout(15)
                    serve(conn, reader, child, scenario)
                require(child.wait(timeout=5) == 0, f"{scenario}: child exited {child.returncode}")
                require(not select.select([listener], [], [], 0)[0], "unexpected reconnect")
            finally:
                if child.poll() is None:
                    child.kill()
    print(f"WebSocketLive {scenario}: passed", flush=True)


if __name__ == "__main__":
    for case in ("fragment", "limit", "overflow", "binary", "deadline"):
        run(sys.argv[1], case)
