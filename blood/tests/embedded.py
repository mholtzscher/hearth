"""Check backend-only embedded assets over loopback with an empty temporary household."""

import argparse
from contextlib import closing
from http.client import HTTPConnection
import json
from pathlib import Path
import signal
import socket
import tempfile

import lifecycle
from public_contracts import check_spec_routes, client


OPENAPI = Path(__file__).resolve().parents[1] / "hearthd/assets/openapi.json"
JSON_TYPES = ("application/json", "application/problem+json")
BACKEND_ONLY = ("/", "/index.html", "/devices/abc", "/assets/test.bin")
PRIVATE = ("/mcp.json", "/agent/system_prompt.md", "/agent/compose_view.schema.json")


def verify(port, deadline):
    def fetch(path, method="GET"):
        with closing(HTTPConnection("127.0.0.1", port, timeout=lifecycle.remaining(deadline))) as conn:
            conn.request(method, path)
            with conn.getresponse() as response:
                # http.client masks illegal HEAD payloads. hearthd closes each reply.
                body = response.fp.read(1) if method == "HEAD" else response.read()
                return response.status, response.getheader("Content-Type"), body

    def representation(path, media, data):
        for method, expected in (("GET", data), ("HEAD", b"")):
            status, mime, body = fetch(path, method)
            if (status, mime, body) != (200, media, expected):
                raise AssertionError(f"{method} {path}: {status}, {mime}, {len(body)} bytes; "
                                     f"expected 200, {media}, {len(expected)} matching bytes")

    def missing(path):
        status, mime, body = fetch(path)
        if status != 404 or mime not in JSON_TYPES:
            raise AssertionError(f"{path}: expected a JSON 404, got {status} {mime}")
        try:
            value = json.loads(body)
        except ValueError:
            raise AssertionError(f"{path}: expected JSON in 404 body") from None
        if not isinstance(value, dict):
            raise AssertionError(f"{path}: expected a JSON object in 404 body")

    for path in (*BACKEND_ONLY, *PRIVATE):
        missing(path)

    contract = OPENAPI.read_bytes()
    representation("/openapi.json", "application/openapi+json", contract)
    schema = json.dumps(json.loads(contract))
    for field in ("last_heartbeat_at", "lease_expires_at"):
        if field in schema:
            raise AssertionError(f"OpenAPI still exposes {field}")

    # All 83 Huma schemas, docs and OpenAPI documents are exhaustive on host.
    check_spec_routes(client(port, deadline), exhaustive=True)

    lifecycle.missing_route(port, "/v1/missing", deadline)
    for prefix in ("api", "agent", "mcp", "healthz", "readyz", "docs",
                   "openapi", "assets"):
        missing(f"/{prefix}/missing")
    for path, expected in (("/healthz", "ok"), ("/readyz", "ready")):
        if lifecycle.document(port, path, deadline) != {"status": expected}:
            raise AssertionError(f"{path}: expected status {expected}")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="hearth-embedded-") as directory:
        root = Path(directory).resolve()
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = sock.getsockname()[1]
        config = root / "hearthd.yaml"
        config.write_text(
            f"http_addr: 127.0.0.1:{port}\n"
            f"sqlite_path: {root / 'hearthd.db'}\n"
            "household_timezone: UTC\n"
            "adapters: []\n"
            "agent:\n"
            "  base_url: https://127.0.0.1:1\n"
            "  starter_questions: {enabled: false}\n"
        )
        lifecycle.run("embedded", args.binary.resolve(strict=True), config, "--create", port=port,
                      stop=signal.SIGTERM, simulator=verify)


if __name__ == "__main__":
    main()
